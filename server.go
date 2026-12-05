package moemoe

import (
	"bufio"
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/coder/websocket"
)

// Server 接收 robot 的 WebSocket 连接。调用方负责 HTTP 路由和服务生命周期。
type Server struct {
	accessToken string
	closeCtx    context.Context
	closeCancel context.CancelFunc

	mu                     sync.RWMutex
	connections            map[string]*connection // Close 开始后为 nil。
	handlers               sync.WaitGroup
	closeOnce              sync.Once
	closeErr               error
	messageHandlers        []messageHandler
	fallbackHandlers       []func(context.Context, *MessageEvent) error
	eventHandlers          []eventHandler
	commands               map[string]*command
	patternCommands        []*command
	commandPrefixes        []string
	commandNicknames       []string
	commandToMe            bool
	hasNonToMeCommand      bool
	commandDispatcherAdded bool
	allowBotMessages       bool
	superusers             []string
	sessionCount           atomic.Int64
}

// NewServer 创建 robot 的 HTTP 处理器。accessToken 为空时不校验令牌。
func NewServer(accessToken string) *Server {
	closeCtx, closeCancel := context.WithCancel(context.Background())
	return &Server{
		accessToken:      accessToken,
		closeCtx:         closeCtx,
		closeCancel:      closeCancel,
		connections:      make(map[string]*connection),
		commandPrefixes:  []string{"/"},
		commandToMe:      true,
		allowBotMessages: true,
	}
}

// ServeHTTP 校验握手，并在 WebSocket 退出前持续读取该连接。
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	botID := r.Header.Get("X-Bot-Id")
	if botID == "" {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	if s.accessToken != "" {
		token := strings.TrimSpace(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
		if subtle.ConstantTimeCompare([]byte(token), []byte(s.accessToken)) == 0 {
			w.WriteHeader(http.StatusForbidden)
			return
		}
	}

	s.mu.RLock()
	if s.connections == nil {
		s.mu.RUnlock()
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	s.handlers.Add(1)
	s.mu.RUnlock()
	defer s.handlers.Done()

	capturer := &hijackCapturer{ResponseWriter: w}
	ws, err := websocket.Accept(capturer, r, nil)
	if err != nil {
		return // Accept 已写入握手错误响应。
	}
	ctx := r.Context()
	readCtx, cancelRead := context.WithCancel(ctx)
	defer cancelRead()
	stopClose := context.AfterFunc(s.closeCtx, func() {
		cancelRead()
		// 强制打断已进入 coder/websocket 5 秒关闭握手的半开旧连接。
		if capturer.conn != nil {
			_ = capturer.conn.Close()
		}
	})
	defer stopClose()

	callbackCtx, cancel := context.WithCancelCause(ctx)
	conn := &connection{
		id: botID, ws: ws, server: s, ctx: callbackCtx, cancel: cancel,
		waiting: make(map[string]chan callOutcome), info: BotInfo{ID: botID},
	}
	defer func() {
		conn.end(ErrDisconnected)
		if err := closeConnection(ws); err != nil {
			slog.Warn(fmt.Sprintf("[Bot %s] Close WebSocket failed: %v", botID, err))
		}
		conn.tasks.Wait()
	}()
	// 沿用 Python moemoe 所用 Uvicorn 的默认 WebSocket 单条消息上限。
	ws.SetReadLimit(16 << 20)

	s.mu.Lock()
	if s.connections == nil {
		s.mu.Unlock()
		return
	}
	previous := s.connections[botID]
	s.connections[botID] = conn
	online := len(s.connections)
	if previous != nil {
		s.handlers.Add(1)
	}
	s.mu.Unlock()
	slog.Info(fmt.Sprintf("[Bot %s] Robot client connected (%d online)", botID, online))

	defer func() {
		s.mu.Lock()
		if s.connections[botID] == conn {
			delete(s.connections, botID)
		}
		s.mu.Unlock()
	}()
	if previous != nil {
		previous.end(fmt.Errorf("%w: 同 ID 新连接已接入", ErrDisconnected))
		// 旧连接可能已半开，后台发送关闭帧以避免 5s 握手阻塞新连接读取。
		go func() {
			defer s.handlers.Done()
			if err := previous.ws.Close(websocket.StatusNormalClosure, ""); err != nil &&
				!errors.Is(err, net.ErrClosed) && s.closeCtx.Err() == nil {
				slog.Warn(fmt.Sprintf("[Bot %s] Close previous connection failed: %v", botID, err))
			}
		}()
	}

	err = conn.read(readCtx)
	if !conn.end(wrapDisconnect(err)) || ctx.Err() != nil || errors.Is(err, net.ErrClosed) {
		return
	}
	if isNormalDisconnect(err) {
		slog.Info(fmt.Sprintf("[Bot %s] Robot client disconnected", botID))
		return
	}
	slog.Warn(fmt.Sprintf("[Bot %s] Read WebSocket failed: %v", botID, err))
}

func isNormalDisconnect(err error) bool {
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return true
	}
	switch websocket.CloseStatus(err) {
	case websocket.StatusNormalClosure, websocket.StatusGoingAway, websocket.StatusNoStatusRcvd:
		return true
	}
	return false
}

// Close 停止接入，关闭 WebSocket，并等待连接处理器和事件回调退出。
func (s *Server) Close() error {
	s.closeOnce.Do(func() {
		s.mu.Lock()
		connections := s.connections
		s.connections = nil
		s.mu.Unlock()

		for botID, conn := range connections {
			conn.end(fmt.Errorf("%w: 服务已关闭", ErrDisconnected))
			if err := closeConnection(conn.ws); err != nil {
				s.closeErr = errors.Join(s.closeErr, fmt.Errorf("关闭机器人 %q 的 WebSocket: %w", botID, err))
			}
		}
		// 打断已被替换但仍在后台执行关闭握手的旧连接读取循环。
		s.closeCancel()
		s.handlers.Wait()
	})
	return s.closeErr
}

func closeConnection(conn *websocket.Conn) error {
	if err := conn.CloseNow(); !errors.Is(err, net.ErrClosed) {
		return err
	}
	return nil
}

// Bots 返回当前所有在线机器人的身份快照，按机器人 ID 升序排列。
func (s *Server) Bots() []BotInfo {
	s.mu.RLock()
	conns := make([]*connection, 0, len(s.connections))
	for _, conn := range s.connections {
		conns = append(conns, conn)
	}
	s.mu.RUnlock()

	bots := make([]BotInfo, len(conns))
	for i, conn := range conns {
		bots[i] = conn.botInfo()
	}
	slices.SortFunc(bots, func(a, b BotInfo) int { return strings.Compare(a.ID, b.ID) })
	return bots
}

// Bot 返回指定在线机器人的身份快照；不在线时返回 false。
func (s *Server) Bot(botID string) (BotInfo, bool) {
	s.mu.RLock()
	conn := s.connections[botID]
	s.mu.RUnlock()
	if conn == nil {
		return BotInfo{}, false
	}
	return conn.botInfo(), true
}

type hijackCapturer struct {
	http.ResponseWriter
	conn net.Conn
}

func (h *hijackCapturer) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	conn, brw, err := http.NewResponseController(h.ResponseWriter).Hijack()
	if err == nil {
		h.conn = conn
	}
	return conn, brw, err
}

func (h *hijackCapturer) Unwrap() http.ResponseWriter {
	return h.ResponseWriter
}
