package moemoe_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/nicemoe/moemoe"
)

func dialTaskRobot(t *testing.T, srv *httptest.Server, botID, token string) *websocket.Conn {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	url := "ws" + strings.TrimPrefix(srv.URL, "http")
	headers := http.Header{
		"X-Protocol": {"robot/1"},
		"X-Bot-Id":   {botID},
	}
	if token != "" {
		headers.Set("Authorization", "Bearer "+token)
	}
	ws, _, err := websocket.Dial(ctx, url, &websocket.DialOptions{HTTPHeader: headers})
	if err != nil {
		t.Fatalf("dial robot %s failed: %v", botID, err)
	}
	t.Cleanup(func() { _ = ws.Close(websocket.StatusNormalClosure, "") })
	return ws
}

func writeTaskJSON(t *testing.T, ctx context.Context, ws *websocket.Conn, value any) {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("marshal json: %v", err)
	}
	if err := ws.Write(ctx, websocket.MessageText, raw); err != nil {
		t.Fatalf("ws write: %v", err)
	}
}

func readTaskJSON(t *testing.T, ctx context.Context, ws *websocket.Conn) map[string]any {
	t.Helper()
	_, raw, err := ws.Read(ctx)
	if err != nil {
		t.Fatalf("ws read: %v", err)
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("unmarshal json: %v", err)
	}
	return out
}

func TestConnectionTaskSurvivesHandlerAndCanSend(t *testing.T) {
	server := moemoe.NewServer("secret")
	httpServer := httptest.NewServer(server)
	defer httpServer.Close()
	defer server.Close()

	handlerDone := make(chan struct{})
	taskFinished := make(chan error, 1)
	var task *moemoe.Task

	if err := server.OnMessage(func(ctx context.Context, event *moemoe.MessageEvent) error {
		defer close(handlerDone)
		var err error
		task, err = event.StartTask(func(taskCtx context.Context) error {
			<-handlerDone
			// 命令回调的 ctx 已结束，但连接级任务仍可使用 taskCtx 发送消息。
			deadline := time.Now().Add(time.Second)
			for ctx.Err() == nil && time.Now().Before(deadline) {
				time.Sleep(time.Millisecond)
			}
			if ctx.Err() == nil {
				return errors.New("命令回调 ctx 尚未结束")
			}
			if taskCtx.Err() != nil {
				return taskCtx.Err()
			}
			_, err := event.SendText(taskCtx, "delayed hello")
			taskFinished <- err
			return err
		})
		return err
	}); err != nil {
		t.Fatalf("OnMessage failed: %v", err)
	}

	ws := dialTaskRobot(t, httpServer, "bot-task-1", "secret")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	writeTaskJSON(t, ctx, ws, map[string]any{
		"type":   "event",
		"app_id": "1001",
		"payload": map[string]any{
			"id": "ev-1",
			"t":  "GROUP_AT_MESSAGE_CREATE",
			"d": map[string]any{
				"id":           "msg-1",
				"group_openid": "group-1",
				"content":      "hi",
				"author":       map[string]any{"member_openid": "user-1"},
			},
		},
	})

	callFrame := readTaskJSON(t, ctx, ws)
	if callFrame["type"] != "call" || callFrame["path"] != "/v2/groups/group-1/messages" {
		t.Fatalf("unexpected call frame: %#v", callFrame)
	}
	writeTaskJSON(t, ctx, ws, map[string]any{
		"type":   "result",
		"echo":   callFrame["echo"],
		"status": 200,
		"body":   map[string]any{"id": "reply-1"},
	})

	select {
	case err := <-taskFinished:
		if err != nil {
			t.Fatalf("background task SendText failed: %v", err)
		}
	case <-ctx.Done():
		t.Fatal("timed out waiting for background task")
	}

	select {
	case <-task.Done():
	case <-ctx.Done():
		t.Fatal("task.Done() was not closed")
	}
}

func TestConnectionTaskCanceledOnReconnectWhileServerTaskSurvives(t *testing.T) {
	server := moemoe.NewServer("secret")
	httpServer := httptest.NewServer(server)
	defer httpServer.Close()
	defer server.Close()

	serverTaskStarted := make(chan struct{})
	serverTaskCanceled := make(chan struct{})
	serverTask, err := server.StartTask(func(ctx context.Context) error {
		close(serverTaskStarted)
		<-ctx.Done()
		close(serverTaskCanceled)
		return ctx.Err()
	})
	if err != nil {
		t.Fatalf("Server.StartTask failed: %v", err)
	}
	<-serverTaskStarted

	connTaskStarted := make(chan struct{})
	connTaskCanceled := make(chan struct{})
	connTaskCh := make(chan *moemoe.Task, 1)
	var connEvent *moemoe.MessageEvent
	var mu sync.Mutex

	if err := server.OnMessage(func(_ context.Context, event *moemoe.MessageEvent) error {
		mu.Lock()
		connEvent = event
		mu.Unlock()
		task, startErr := event.StartTask(func(taskCtx context.Context) error {
			close(connTaskStarted)
			<-taskCtx.Done()
			close(connTaskCanceled)
			return taskCtx.Err()
		})
		if startErr == nil {
			connTaskCh <- task
		}
		return startErr
	}); err != nil {
		t.Fatalf("OnMessage failed: %v", err)
	}

	ws1 := dialTaskRobot(t, httpServer, "bot-task-2", "secret")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	writeTaskJSON(t, ctx, ws1, map[string]any{
		"type":   "event",
		"app_id": "1001",
		"payload": map[string]any{
			"id": "ev-2",
			"t":  "GROUP_AT_MESSAGE_CREATE",
			"d": map[string]any{
				"id":           "msg-2",
				"group_openid": "group-1",
				"content":      "start",
				"author":       map[string]any{"member_openid": "user-1"},
			},
		},
	})
	<-connTaskStarted

	// 同 ID 重连：旧连接级任务必须立即取消并退出，应用级任务保持存活。
	_ = dialTaskRobot(t, httpServer, "bot-task-2", "secret")

	select {
	case <-connTaskCanceled:
	case <-ctx.Done():
		t.Fatal("connection task was not canceled on reconnect")
	}
	var connTask *moemoe.Task
	select {
	case connTask = <-connTaskCh:
	case <-ctx.Done():
		t.Fatal("connection task handle was not received")
	}
	select {
	case <-connTask.Done():
	case <-ctx.Done():
		t.Fatal("connection task Done() was not closed on reconnect")
	}

	// 旧事件上再启动任务必须返回 ErrDisconnected。
	mu.Lock()
	oldEvent := connEvent
	mu.Unlock()
	if _, err := oldEvent.StartTask(func(context.Context) error { return nil }); !errors.Is(err, moemoe.ErrDisconnected) {
		t.Fatalf("oldEvent.StartTask error = %v, want ErrDisconnected", err)
	}

	// 应用级任务不受重连影响。
	select {
	case <-serverTaskCanceled:
		t.Fatal("server task should not be canceled by bot reconnect")
	default:
	}

	// Server.Close 取消并等待应用级任务退出，之后拒绝新任务。
	if err := server.Close(); err != nil {
		t.Fatalf("server.Close failed: %v", err)
	}
	select {
	case <-serverTaskCanceled:
	default:
		t.Fatal("server task was not canceled before Close returned")
	}
	select {
	case <-serverTask.Done():
	default:
		t.Fatal("serverTask.Done() was not closed before Close returned")
	}
	if _, err := server.StartTask(func(context.Context) error { return nil }); !errors.Is(err, net.ErrClosed) {
		t.Fatalf("StartTask after Close error = %v, want net.ErrClosed", err)
	}
}

func TestManagedTaskCancelErrorAndPanic(t *testing.T) {
	var logBuf bytes.Buffer
	oldLogger := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logBuf, nil)))
	defer slog.SetDefault(oldLogger)

	server := moemoe.NewServer("")
	defer server.Close()

	if _, err := server.StartTask(nil); err == nil {
		t.Fatal("expected error for nil task fn")
	}
	var nilEvent *moemoe.MessageEvent
	if _, err := nilEvent.StartTask(func(context.Context) error { return nil }); !errors.Is(err, moemoe.ErrDisconnected) {
		t.Fatalf("nilEvent.StartTask error = %v, want ErrDisconnected", err)
	}

	// 手动 Cancel 返回 context.Canceled 不应打印错误日志。
	canceledTask, err := server.StartTask(func(ctx context.Context) error {
		<-ctx.Done()
		return ctx.Err()
	})
	if err != nil {
		t.Fatalf("StartTask(cancel) failed: %v", err)
	}
	canceledTask.Cancel()
	canceledTask.Cancel() // 幂等
	<-canceledTask.Done()
	if logBuf.Len() != 0 {
		t.Fatalf("canceled task logged unexpectedly: %s", logBuf.String())
	}

	// 普通错误记录一次日志。
	errTask, err := server.StartTask(func(context.Context) error {
		return errors.New("boom-task-error")
	})
	if err != nil {
		t.Fatalf("StartTask(error) failed: %v", err)
	}
	<-errTask.Done()
	if !strings.Contains(logBuf.String(), "boom-task-error") {
		t.Fatalf("expected error in log, got: %s", logBuf.String())
	}

	// panic 恢复并记录堆栈。
	panicTask, err := server.StartTask(func(context.Context) error {
		panic("boom-task-panic")
	})
	if err != nil {
		t.Fatalf("StartTask(panic) failed: %v", err)
	}
	<-panicTask.Done()
	if !strings.Contains(logBuf.String(), "boom-task-panic") || !strings.Contains(logBuf.String(), "goroutine ") {
		t.Fatalf("expected panic and stack in log, got: %s", logBuf.String())
	}
}
