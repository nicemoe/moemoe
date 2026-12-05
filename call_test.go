package moemoe_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"github.com/nicemoe/moemoe"
)

type observedCall struct {
	Type    string          `json:"type"`
	Echo    string          `json:"echo"`
	Method  string          `json:"method"`
	Path    string          `json:"path"`
	Body    json.RawMessage `json:"body"`
	Passive json.RawMessage `json:"passive"`
}

type callPeer struct {
	ws    *websocket.Conn
	calls <-chan observedCall
}

type callResult struct {
	result moemoe.Result
	err    error
}

func TestServerCallsMatchConnectionAndEcho(t *testing.T) {
	backend, url, ctx := newCallServer(t)
	firstRobot := dialCallPeer(t, ctx, url, "test-a")
	secondRobot := dialCallPeer(t, ctx, url, "test-b")

	first := startCall(ctx, backend, "test-a", moemoe.Call{Method: http.MethodGet, Path: "/v2/users/test-user/info"})
	firstFrame := firstRobot.nextCall(t, ctx)
	if firstFrame.Type != "call" || firstFrame.Method != http.MethodGet ||
		firstFrame.Path != "/v2/users/test-user/info" || firstFrame.Body != nil || firstFrame.Passive != nil {
		t.Fatalf("GET 调用帧不符: %+v", firstFrame)
	}

	other := startCall(ctx, backend, "test-b", moemoe.Call{Method: http.MethodGet, Path: "/robot/groups"})
	otherFrame := secondRobot.nextCall(t, ctx)
	if firstFrame.Echo == "" || firstFrame.Echo != otherFrame.Echo {
		t.Fatalf("两个连接的首个 echo 应相同且非空: %q, %q", firstFrame.Echo, otherFrame.Echo)
	}

	query := json.RawMessage(`{"scene":"test-group"}`)
	second := startCall(ctx, backend, "test-a", moemoe.Call{Method: http.MethodPost, Path: "/robot/passive", Body: query})
	secondFrame := firstRobot.nextCall(t, ctx)
	if secondFrame.Method != http.MethodPost || secondFrame.Path != "/robot/passive" ||
		string(secondFrame.Body) != string(query) || secondFrame.Echo == firstFrame.Echo {
		t.Fatalf("同连接第二个调用帧不符: %+v", secondFrame)
	}

	secondRobot.reply(t, ctx, otherFrame.Echo, 200, `{"groups":[]}`, "")
	firstRobot.reply(t, ctx, secondFrame.Echo, 200, `{"scene":"test-group","left":0}`, "")
	firstRobot.reply(t, ctx, firstFrame.Echo, 200, `{"username":"测试用户"}`, "")

	for _, want := range []struct {
		done <-chan callResult
		body string
	}{
		{other, `{"groups":[]}`},
		{second, `{"scene":"test-group","left":0}`},
		{first, `{"username":"测试用户"}`},
	} {
		got := awaitCall(t, ctx, want.done)
		if got.err != nil || string(got.result.Body) != want.body {
			t.Fatalf("调用收到错误的回执: %+v，期望 %s", got, want.body)
		}
	}
}

func TestServerCallPreservesResult(t *testing.T) {
	backend, url, ctx := newCallServer(t)
	peer := dialCallPeer(t, ctx, url, "test-bot")
	for _, tc := range []struct {
		name      string
		status    int
		body      string
		trace     string
		errorText string
	}{
		{"http error", 403, `{"err_code":123,"message":"forbidden"}`, "test-trace", "err_code=123"},
		{"non-string error keeps err_code", 500, `{"err_code":456,"error":{"detail":"nested"}}`, "nested-trace", "err_code=456"},
		{"robot error", 0, `{"error":"unknown robot endpoint"}`, "", "unknown robot endpoint"},
		{"absent body", 204, "", "", ""},
		{"null body", 200, "null", "", ""},
		{"array body", 200, "[1,2]", "", ""},
		{"zero body", 200, "0", "", ""},
		{"empty string body", 200, `""`, "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			done := startCall(ctx, backend, "test-bot", moemoe.Call{Method: http.MethodGet, Path: "/robot/status"})
			frame := peer.nextCall(t, ctx)
			peer.reply(t, ctx, frame.Echo, tc.status, tc.body, tc.trace)
			got := awaitCall(t, ctx, done)
			if got.result.Status != tc.status || string(got.result.Body) != tc.body || got.result.Trace != tc.trace {
				t.Fatalf("回执被改变: %+v", got.result)
			}
			if tc.body == "" && got.result.Body != nil {
				t.Fatalf("缺失的 body 应保持为 nil: %q", got.result.Body)
			}
			if tc.errorText == "" {
				if got.err != nil {
					t.Fatal(got.err)
				}
				return
			}
			var callErr *moemoe.CallError
			if !errors.As(got.err, &callErr) || !strings.Contains(got.err.Error(), tc.errorText) {
				t.Fatalf("错误未保留状态与原因: %v", got.err)
			}
			if callErr.Status != tc.status || string(callErr.Body) != tc.body || callErr.Trace != tc.trace {
				t.Fatalf("CallError 中的回执被改变: %+v", callErr.Result)
			}
		})
	}
}

func TestServerCallWaitCancellationKeepsConnection(t *testing.T) {
	backend, url, ctx := newCallServer(t)
	peer := dialCallPeer(t, ctx, url, "test-bot")
	request := moemoe.Call{Method: http.MethodGet, Path: "/robot/status"}

	deadline, cancelDeadline := context.WithTimeout(ctx, 250*time.Millisecond)
	defer cancelDeadline()
	expired := startCall(deadline, backend, "test-bot", request)
	expiredFrame := peer.nextCall(t, ctx)
	if got := awaitCall(t, ctx, expired); !errors.Is(got.err, context.DeadlineExceeded) {
		t.Fatalf("等待超时: %v", got.err)
	}

	canceledCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	canceled := startCall(canceledCtx, backend, "test-bot", request)
	canceledFrame := peer.nextCall(t, ctx)
	if err := peer.ws.Ping(ctx); err != nil {
		t.Fatal(err)
	}
	cancel()
	if got := awaitCall(t, ctx, canceled); !errors.Is(got.err, context.Canceled) {
		t.Fatalf("等待取消: %v", got.err)
	}

	next := startCall(ctx, backend, "test-bot", request)
	nextFrame := peer.nextCall(t, ctx)
	peer.reply(t, ctx, expiredFrame.Echo, 200, `{"version":"late"}`, "")
	peer.reply(t, ctx, canceledFrame.Echo, 200, `{"version":"canceled"}`, "")
	peer.reply(t, ctx, nextFrame.Echo, 200, `{"version":"test"}`, "")
	if got := awaitCall(t, ctx, next); got.err != nil || string(got.result.Body) != `{"version":"test"}` {
		t.Fatalf("后续调用应使用自己的回执: %+v", got)
	}
}

func TestServerCallEndsWithConnection(t *testing.T) {
	backend, url, ctx := newCallServer(t)
	original := dialCallPeer(t, ctx, url, "test-bot")
	request := moemoe.Call{Method: http.MethodGet, Path: "/robot/status"}

	old := startCall(ctx, backend, "test-bot", request)
	oldFrame := original.nextCall(t, ctx)
	replacement := dialCallPeer(t, ctx, url, "test-bot")
	if got := awaitCall(t, ctx, old); !errors.Is(got.err, moemoe.ErrDisconnected) {
		t.Fatalf("替换时旧连接的调用应结束: %v", got.err)
	}

	current := startCall(ctx, backend, "test-bot", request)
	currentFrame := replacement.nextCall(t, ctx)
	if currentFrame.Echo != oldFrame.Echo {
		t.Fatalf("新连接应独立分配 echo: %q, %q", currentFrame.Echo, oldFrame.Echo)
	}
	replacement.reply(t, ctx, currentFrame.Echo, 200, `{"version":"test"}`, "")
	if got := awaitCall(t, ctx, current); got.err != nil || got.result.Status != 200 {
		t.Fatalf("替换后的连接未收到回执: %+v", got)
	}

	disconnected := startCall(ctx, backend, "test-bot", request)
	replacement.nextCall(t, ctx)
	if err := replacement.ws.Close(websocket.StatusNormalClosure, ""); err != nil {
		t.Fatal(err)
	}
	if got := awaitCall(t, ctx, disconnected); !errors.Is(got.err, moemoe.ErrDisconnected) {
		t.Fatalf("断线时等待中的调用应结束: %v", got.err)
	}

	another := dialCallPeer(t, ctx, url, "test-bot")
	shutdown := startCall(ctx, backend, "test-bot", request)
	another.nextCall(t, ctx)
	if err := backend.Close(); err != nil {
		t.Fatal(err)
	}
	if got := awaitCall(t, ctx, shutdown); !errors.Is(got.err, moemoe.ErrDisconnected) {
		t.Fatalf("服务关闭时等待中的调用应结束: %v", got.err)
	}
}

func TestServerCallRejectsResultWithoutStatus(t *testing.T) {
	backend, url, ctx := newCallServer(t)
	peer := dialCallPeer(t, ctx, url, "test-bot")
	done := startCall(ctx, backend, "test-bot", moemoe.Call{Method: http.MethodGet, Path: "/robot/status"})
	frame := peer.nextCall(t, ctx)
	if err := wsjson.Write(ctx, peer.ws, map[string]string{"type": "result", "echo": frame.Echo}); err != nil {
		t.Fatal(err)
	}
	got := awaitCall(t, ctx, done)
	if !errors.Is(got.err, moemoe.ErrDisconnected) || !strings.Contains(got.err.Error(), "status") {
		t.Fatalf("缺失 status 时应返回解码原因: %v", got.err)
	}
}

func TestCallbackCallReturnsDisconnectedOnConnectionEnd(t *testing.T) {
	for _, action := range []string{"disconnect", "replace", "shutdown"} {
		t.Run(action, func(t *testing.T) {
			backend, url, ctx := newCallServer(t)
			done := make(chan error, 1)
			if err := backend.OnGroupAtMessage(func(callbackCtx context.Context, event *moemoe.MessageEvent) error {
				_, err := event.Call(callbackCtx, moemoe.Call{Method: http.MethodGet, Path: "/robot/status"})
				done <- err
				return err
			}); err != nil {
				t.Fatal(err)
			}
			peer := dialCallPeer(t, ctx, url, "test-bot")
			writeEventFrame(t, ctx, peer, groupAtFrame)
			peer.nextCall(t, ctx)

			switch action {
			case "disconnect":
				if err := peer.ws.Close(websocket.StatusNormalClosure, ""); err != nil {
					t.Fatal(err)
				}
			case "replace":
				dialCallPeer(t, ctx, url, "test-bot")
			case "shutdown":
				if err := backend.Close(); err != nil {
					t.Fatal(err)
				}
			}
			select {
			case err := <-done:
				if !errors.Is(err, moemoe.ErrDisconnected) {
					t.Fatalf("回调内调用遇 %s 丢失 ErrDisconnected: %v", action, err)
				}
			case <-ctx.Done():
				t.Fatal("回调内调用未结束")
			}
		})
	}
}

func TestOtherFrameFieldTypesDoNotBreakResultDecoding(t *testing.T) {
	backend, url, ctx := newCallServer(t)
	peer := dialCallPeer(t, ctx, url, "test-bot")
	// 非 result 帧顶层出现同名异类型字段不应影响连接读取。
	writeEventFrame(t, ctx, peer, `{"type":"robot","event":"gateway","status":"connected","echo":123}`)
	done := startCall(ctx, backend, "test-bot", moemoe.Call{Method: http.MethodGet, Path: "/robot/status"})
	frame := peer.nextCall(t, ctx)
	peer.reply(t, ctx, frame.Echo, 200, `{"version":"ok"}`, "")
	if got := awaitCall(t, ctx, done); got.err != nil || string(got.result.Body) != `{"version":"ok"}` {
		t.Fatalf("非 result 帧字段影响了后续调用: %+v", got)
	}
}

func newCallServer(t *testing.T) (*moemoe.Server, string, context.Context) {
	t.Helper()
	backend := moemoe.NewServer("")
	server := httptest.NewServer(backend)
	t.Cleanup(server.Close)
	t.Cleanup(func() {
		if err := backend.Close(); err != nil {
			t.Error(err)
		}
	})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	t.Cleanup(cancel)
	return backend, "ws" + strings.TrimPrefix(server.URL, "http"), ctx
}

func dialCallPeer(t *testing.T, ctx context.Context, url, botID string) callPeer {
	t.Helper()
	headers := http.Header{"X-Bot-Id": {botID}, "X-Protocol": {"robot/1"}}
	ws, _, err := websocket.Dial(ctx, url, &websocket.DialOptions{HTTPHeader: headers})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ws.Close(websocket.StatusNormalClosure, "") })
	calls := make(chan observedCall)
	go func() {
		defer close(calls)
		for {
			var frame observedCall
			if err := wsjson.Read(ctx, ws, &frame); err != nil {
				return
			}
			select {
			case calls <- frame:
			case <-ctx.Done():
				return
			}
		}
	}()
	// pong 确认服务端已完成连接登记并开始读帧。
	if err := ws.Ping(ctx); err != nil {
		t.Fatal(err)
	}
	return callPeer{ws: ws, calls: calls}
}

func (p callPeer) nextCall(t *testing.T, ctx context.Context) observedCall {
	t.Helper()
	select {
	case frame, ok := <-p.calls:
		if ok {
			return frame
		}
		t.Fatal("收到调用前连接已结束")
	case <-ctx.Done():
		t.Fatal("未收到调用帧")
	}
	return observedCall{}
}

func (p callPeer) reply(t *testing.T, ctx context.Context, echo string, status int, body, trace string) {
	t.Helper()
	frame := struct {
		Type   string          `json:"type"`
		Echo   string          `json:"echo"`
		Status int             `json:"status"`
		Body   json.RawMessage `json:"body,omitempty"`
		Trace  string          `json:"trace,omitempty"`
	}{"result", echo, status, json.RawMessage(body), trace}
	if err := wsjson.Write(ctx, p.ws, frame); err != nil {
		t.Fatal(err)
	}
}

func startCall(ctx context.Context, backend *moemoe.Server, botID string, request moemoe.Call) <-chan callResult {
	done := make(chan callResult, 1)
	go func() {
		result, err := backend.Call(ctx, botID, request)
		done <- callResult{result: result, err: err}
	}()
	return done
}

func awaitCall(t *testing.T, ctx context.Context, done <-chan callResult) callResult {
	t.Helper()
	select {
	case got := <-done:
		return got
	case <-ctx.Done():
		t.Fatal("调用未按预期结束")
		return callResult{}
	}
}
