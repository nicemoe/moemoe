package moemoe

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/coder/websocket"
)

// Server 接收 robot 的 WebSocket 连接。调用方负责 HTTP 路由和服务生命周期。
type Server struct {
	accessToken string

	mu               sync.Mutex
	connections      map[string]*connection // Close 开始后为 nil。
	handlers         sync.WaitGroup
	closeOnce        sync.Once
	closeErr         error
	groupAtHandlers  []func(context.Context, *GroupAtMessage) error
	commands         map[string]*command
	commandPrefixes  []string
	commandNicknames []string
	sessionCount     atomic.Int64
}

// NewServer 创建 robot 的 HTTP 处理器。accessToken 为空时不校验令牌。
func NewServer(accessToken string) *Server {
	return &Server{
		accessToken:     accessToken,
		connections:     make(map[string]*connection),
		commandPrefixes: []string{"/"},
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

	s.mu.Lock()
	if s.connections == nil {
		s.mu.Unlock()
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	s.handlers.Add(1)
	s.mu.Unlock()
	defer s.handlers.Done()

	ws, err := websocket.Accept(w, r, nil)
	if err != nil {
		return // Accept 已写入握手错误响应。
	}
	callbackCtx, cancel := context.WithCancelCause(r.Context())
	conn := &connection{
		id: botID, ws: ws, server: s, ctx: callbackCtx, cancel: cancel,
		waiting: make(map[string]chan callOutcome), info: BotInfo{ID: botID},
	}
	defer func() {
		conn.end(ErrDisconnected)
		if err := closeConnection(ws); err != nil {
			slog.Warn("关闭机器人 WebSocket 失败", "bot_id", botID, "error", err)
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
	if previous != nil {
		previous.end(fmt.Errorf("%w: 同 ID 新连接已接入", ErrDisconnected))
	}
	s.connections[botID] = conn
	s.mu.Unlock()

	defer func() {
		s.mu.Lock()
		if s.connections[botID] == conn {
			delete(s.connections, botID)
		}
		s.mu.Unlock()
	}()
	if previous != nil {
		if err := previous.ws.Close(websocket.StatusNormalClosure, ""); err != nil && !errors.Is(err, net.ErrClosed) {
			slog.Warn("关闭机器人旧连接失败", "bot_id", botID, "error", err)
		}
	}

	ctx := r.Context()
	err = conn.read(ctx)
	conn.end(fmt.Errorf("%w: %w", ErrDisconnected, err))
	switch websocket.CloseStatus(err) {
	case websocket.StatusNormalClosure, websocket.StatusGoingAway, websocket.StatusNoStatusRcvd:
		return
	}
	if ctx.Err() == nil && !errors.Is(err, net.ErrClosed) {
		slog.Warn("读取机器人 WebSocket 失败", "bot_id", botID, "error", err)
	}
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
		s.handlers.Wait()
	})
	return s.closeErr
}

func closeConnection(conn *websocket.Conn) error {
	err := conn.CloseNow()
	if errors.Is(err, net.ErrClosed) {
		return nil
	}
	return err
}
