package moemoe_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"moemoe"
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
