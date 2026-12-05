package moemoe_test

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/nicemoe/moemoe"
)

func TestServerHandshake(t *testing.T) {
	backend := moemoe.NewServer("test-token")
	server := httptest.NewServer(backend)
	defer server.Close()
	defer backend.Close()

	url := "ws" + strings.TrimPrefix(server.URL, "http")
	for _, tc := range []struct {
		name          string
		botID         string
		authorization string
		wantStatus    int
	}{
		{"accepted", "test-bot", "Bearer test-token", http.StatusSwitchingProtocols},
		{"wrong token", "test-bot", "Bearer wrong-token", http.StatusForbidden},
		{"missing token", "test-bot", "", http.StatusForbidden},
		{"missing bot ID", "", "Bearer test-token", http.StatusForbidden},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()

			headers := http.Header{"X-Protocol": {"robot/1"}}
			if tc.botID != "" {
				headers.Set("X-Bot-Id", tc.botID)
			}
			if tc.authorization != "" {
				headers.Set("Authorization", tc.authorization)
			}
			conn, response, err := websocket.Dial(ctx, url, &websocket.DialOptions{HTTPHeader: headers})
			if conn != nil {
				defer conn.Close(websocket.StatusNormalClosure, "")
			}
			if response == nil {
				t.Fatalf("握手未返回 HTTP 响应: %v", err)
			}
			if response.Body != nil {
				defer response.Body.Close()
			}
			if response.StatusCode != tc.wantStatus {
				t.Fatalf("握手状态为 %d，期望 %d: %v", response.StatusCode, tc.wantStatus, err)
			}
			if (err == nil) != (tc.wantStatus == http.StatusSwitchingProtocols) {
				t.Fatalf("握手结果与状态 %d 不符: %v", tc.wantStatus, err)
			}
		})
	}
}

func TestServerConnectionLifecycle(t *testing.T) {
	backend := moemoe.NewServer("")
	finished := make(chan struct{}, 4)
	mux := http.NewServeMux()
	mux.HandleFunc("/robot", func(w http.ResponseWriter, r *http.Request) {
		backend.ServeHTTP(w, r)
		finished <- struct{}{}
	})
	server := httptest.NewServer(mux)
	defer server.Close()
	defer backend.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	url := "ws" + strings.TrimPrefix(server.URL, "http") + "/robot"
	dial := func(botID string) *websocket.Conn {
		t.Helper()
		headers := http.Header{"X-Bot-Id": {botID}, "X-Protocol": {"robot/1"}}
		conn, _, err := websocket.Dial(ctx, url, &websocket.DialOptions{HTTPHeader: headers})
		if err != nil {
			t.Fatalf("连接 %q: %v", botID, err)
		}
		t.Cleanup(func() { conn.CloseNow() })
		return conn
	}

	first := dial("test-a")
	firstClosed := make(chan error, 1)
	go func() {
		_, _, err := first.Read(ctx)
		firstClosed <- err
	}()
	// 带空白的 ready 帧超过 Coder 的默认上限，仍应按旧服务的上限读取。
	ready := `{"type":"robot","event":"ready","data":{"bot":"test-a","app_id":"test-app","name":"test","openid":"test-openid","version":"v0.0.0"}}`
	if err := first.Write(ctx, websocket.MessageText, []byte(strings.Repeat(" ", 33<<10)+ready)); err != nil {
		t.Fatalf("写入 robot ready 帧: %v", err)
	}
	if err := first.Ping(ctx); err != nil {
		t.Fatalf("读取 ready 帧后未响应 ping: %v", err)
	}

	other := dial("test-b")
	otherClosed := other.CloseRead(ctx)
	replacement := dial("test-a")
	replacementClosed := replacement.CloseRead(ctx)
	select {
	case err := <-firstClosed:
		if got := websocket.CloseStatus(err); got != websocket.StatusNormalClosure {
			t.Fatalf("旧连接未正常关闭: %v", err)
		}
	case <-ctx.Done():
		t.Fatal("同 ID 重连后旧连接仍未关闭")
	}
	select {
	case <-finished:
	case <-ctx.Done():
		t.Fatal("旧连接的处理器未退出")
	}
	if err := replacement.Ping(ctx); err != nil {
		t.Fatalf("新连接未保持可用: %v", err)
	}
	if err := other.Ping(ctx); err != nil {
		t.Fatalf("替换连接影响了其他机器人: %v", err)
	}

	if err := backend.Close(); err != nil {
		t.Fatal(err)
	}
	for _, closed := range []context.Context{replacementClosed, otherClosed} {
		select {
		case <-closed.Done():
		case <-ctx.Done():
			t.Fatal("调用 Close 后连接仍未退出")
		}
	}
	if ctx.Err() != nil {
		t.Fatal("连接应由 Close 结束，而非测试超时")
	}

	headers := http.Header{"X-Bot-Id": {"test-c"}, "X-Protocol": {"robot/1"}}
	conn, response, err := websocket.Dial(ctx, url, &websocket.DialOptions{HTTPHeader: headers})
	if conn != nil {
		defer conn.CloseNow()
	}
	if response != nil && response.Body != nil {
		defer response.Body.Close()
	}
	if err == nil || response == nil || response.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("关闭后的握手应返回 503: %v", err)
	}
}

func TestServerReplacementDoesNotBlockOnStaleOldConnection(t *testing.T) {
	var logs lockedBuffer
	previousLogger := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, nil)))
	defer slog.SetDefault(previousLogger)

	backend, url, ctx := newCallServer(t)
	headers := http.Header{"X-Bot-Id": {"test-bot"}, "X-Protocol": {"robot/1"}}
	// 模拟半开旧连接：完成握手后不再读取，也不回复 close 帧。
	stale, _, err := websocket.Dial(ctx, url, &websocket.DialOptions{HTTPHeader: headers})
	if err != nil {
		t.Fatal(err)
	}
	defer stale.CloseNow()
	if err := stale.Write(ctx, websocket.MessageText, []byte(readyFrame)); err != nil {
		t.Fatal(err)
	}

	start := time.Now()
	replacement := dialCallPeer(t, ctx, url, "test-bot")
	done := startCall(ctx, backend, "test-bot", moemoe.Call{Method: http.MethodGet, Path: "/robot/status"})
	frame := replacement.nextCall(t, ctx)
	replacement.reply(t, ctx, frame.Echo, 200, `{"version":"ok"}`, "")
	if got := awaitCall(t, ctx, done); got.err != nil {
		t.Fatalf("新连接调用失败: %v", got.err)
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("同 ID 重连被半开旧连接阻塞: %v", elapsed)
	}

	closeStart := time.Now()
	if err := backend.Close(); err != nil {
		t.Fatal(err)
	}
	if elapsed := time.Since(closeStart); elapsed > 2*time.Second {
		t.Fatalf("服务关闭被半开旧连接阻塞: %v", elapsed)
	}
	if strings.Contains(logs.String(), "Read WebSocket failed:") {
		t.Fatalf("预期替换或关闭退出不应记录读取失败警告: %s", logs.String())
	}
}

type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func TestServerLifecycleAndMessageLogs(t *testing.T) {
	var logs lockedBuffer
	previousLogger := slog.Default()
	slog.SetDefault(slog.New(moemoe.NewLogHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug})))
	defer slog.SetDefault(previousLogger)

	backend, url, ctx := newCallServer(t)
	done := make(chan error, 1)
	if err := backend.OnCommand("ping", func(cmdCtx context.Context, event *moemoe.MessageEvent, _ moemoe.CommandInput) error {
		_, err := event.SendText(cmdCtx, "pong")
		done <- err
		return err
	}); err != nil {
		t.Fatal(err)
	}

	peer := dialCallPeer(t, ctx, url, "test-bot")
	writeEventFrame(t, ctx, peer, readyFrame)
	writeEventFrame(t, ctx, peer, `{"type":"robot","event":"gateway","data":{"up":false,"reason":"network reset"}}`)
	writeEventFrame(t, ctx, peer, `{"type":"robot","event":"gateway","data":{"up":true}}`)
	writeEventFrame(t, ctx, peer, groupAtFrame)
	call := peer.nextCall(t, ctx)
	peer.reply(t, ctx, call.Echo, 200, `{"id":"reply-id"}`, "")
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("命令发送回复失败: %v", err)
		}
	case <-ctx.Done():
		t.Fatal("命令回调未执行")
	}
	namedGroupFrame := `{"type":"event","app_id":"event-app","payload":{"id":"event-named","op":0,"s":43,"t":"GROUP_MESSAGE_CREATE","d":{"id":"message-named","group_openid":"group-test","group_name":"测试群","content":"你好","author":{"id":"sender-test","nickname":"小明"}}}}`
	writeEventFrame(t, ctx, peer, namedGroupFrame)
	if err := peer.ws.Ping(ctx); err != nil {
		t.Fatal(err)
	}
	// 模拟 robot 退出时直接关闭 TCP（不发 Close 帧，服务端读到 EOF）。
	peer.ws.CloseNow()
	deadline := time.Now().Add(2 * time.Second)
	for !strings.Contains(logs.String(), "[Bot test-bot] Robot client disconnected") {
		if time.Now().After(deadline) {
			t.Fatalf("对端直接关闭 TCP 后未记录正常断开日志: %s", logs.String())
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := backend.Close(); err != nil {
		t.Fatal(err)
	}

	output := logs.String()
	for _, want := range []string{
		"] [moemoe] [INFO] [Bot test-bot] Robot client connected (1 online)",
		"] [moemoe] [INFO] [Bot test-bot] Ready 测试机器人[bot-openid]",
		"] [moemoe] [DEBUG] [Bot test-bot] Lost QQ gateway: network reset",
		"] [moemoe] [DEBUG] [Bot test-bot] QQ gateway restored",
		"] [moemoe] [INFO] [Bot test-bot] Message 24553599 群名片[sender-test]@[group-test]:  <@bot-openid> /ping ",
		"] [moemoe] [INFO] [Bot test-bot] Message 24553599 matched command ping",
		"] [moemoe] [INFO] [Bot test-bot] Message 24553599 completed",
		"小明[sender-test]@测试群[group-test]: 你好",
		"] [moemoe] [INFO] [Bot test-bot] Robot client disconnected",
	} {
		if !strings.Contains(output, want) {
			t.Fatalf("缺少预期日志 %q:\n%s", want, output)
		}
	}
	if strings.Contains(output, "Read WebSocket failed:") {
		t.Fatalf("对端 EOF 断开不应记录为读取失败警告:\n%s", output)
	}
}
