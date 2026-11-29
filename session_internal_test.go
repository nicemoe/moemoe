package moemoe

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"
)

func newSessionEvent(t *testing.T, server *Server) (*MessageEvent, context.Context) {
	t.Helper()
	ctx, cancel := context.WithCancelCause(context.Background())
	conn := &connection{server: server, ctx: ctx, cancel: cancel}
	t.Cleanup(func() { conn.end(ErrDisconnected) })
	return &MessageEvent{conn: conn, Data: MessageData{
		GroupOpenID: "group-test", Author: MessageAuthor{ID: "sender-test", MemberOpenID: "member-test"},
	}}, ctx
}

func TestSessionCloseDrainsQueuedMessages(t *testing.T) {
	event, ctx := newSessionEvent(t, NewServer(""))
	session, err := event.Capture(ctx, "user", 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"first", "second"} {
		reply := event.clone()
		reply.Data.ID = id
		if consumed := event.conn.deliverSession(reply); !consumed {
			t.Fatal("等待前的消息未进入会话")
		}
	}
	session.Close()
	session.Close()
	for _, id := range []string{"first", "second"} {
		reply, err := session.Wait(ctx)
		if err != nil || reply.Data.ID != id {
			t.Fatalf("关闭后排队消息顺序不符: reply=%+v err=%v", reply, err)
		}
	}
	if _, err := session.Wait(ctx); !errors.Is(err, ErrSessionClosed) {
		t.Fatalf("队列读完后应返回关闭错误: %v", err)
	}
	if consumed := event.conn.deliverSession(event); consumed {
		t.Fatal("关闭后仍消费消息")
	}
	if count := event.conn.server.sessionCount.Load(); count != 0 {
		t.Fatalf("重复关闭后会话计数错误: %d", count)
	}
}

func TestSessionTimeoutStartsAtEachWait(t *testing.T) {
	event, ctx := newSessionEvent(t, NewServer(""))
	session, err := event.Capture(ctx, "user", 15*time.Millisecond, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	for _, id := range []string{"first", "second"} {
		// 两次 Wait 之间的处理时间不计入下一次等待上限。
		<-time.After(35 * time.Millisecond)
		reply := event.clone()
		reply.Data.ID = id
		if consumed := event.conn.deliverSession(reply); !consumed {
			t.Fatal("会话在 Wait 以外提前超时")
		}
		if got, err := session.Wait(ctx); err != nil || got.Data.ID != id {
			t.Fatalf("重新等待未收到消息: %+v, %v", got, err)
		}
	}
	if _, err := session.Wait(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("等待超时应返回可判定的 deadline 错误: %v", err)
	}
	if event.conn.server.sessionCount.Load() != 0 {
		t.Fatal("超时未注销会话")
	}
	if consumed := event.conn.deliverSession(event); consumed {
		t.Fatal("超时后的会话仍消费消息")
	}
}

func TestSessionWaitCancellationAndClose(t *testing.T) {
	for _, action := range []string{"wait cancel", "wait deadline", "owner cancel", "close", "disconnect"} {
		t.Run(action, func(t *testing.T) {
			event, ctx := newSessionEvent(t, NewServer(""))
			owner, cancelOwner := context.WithCancel(ctx)
			defer cancelOwner()
			session, err := event.Capture(owner, "user", time.Minute, nil)
			if err != nil {
				t.Fatal(err)
			}
			waitCtx, cancelWait := context.WithCancel(ctx)
			defer cancelWait()
			if action == "wait deadline" {
				var cancel context.CancelFunc
				waitCtx, cancel = context.WithTimeout(ctx, 10*time.Millisecond)
				defer cancel()
			}
			done := make(chan error, 1)
			go func() {
				_, err := session.Wait(waitCtx)
				done <- err
			}()
			want := context.Canceled
			switch action {
			case "wait cancel":
				cancelWait()
			case "wait deadline":
				want = context.DeadlineExceeded
			case "owner cancel":
				cancelOwner()
			case "close":
				session.Close()
				want = ErrSessionClosed
			case "disconnect":
				event.conn.end(fmt.Errorf("%w: test-disconnect", ErrDisconnected))
				want = ErrDisconnected
			}
			select {
			case err := <-done:
				if !errors.Is(err, want) {
					t.Fatalf("等待未返回结束原因: got=%v want=%v", err, want)
				}
			case <-time.After(time.Second):
				t.Fatal("等待者未被唤醒")
			}
			if event.conn.server.sessionCount.Load() != 0 {
				t.Fatal("结束后会话未注销")
			}
		})
	}
}

func TestSessionConnectionContextKeepsDisconnectCause(t *testing.T) {
	event, owner := newSessionEvent(t, NewServer(""))
	session, err := event.Capture(owner, "user", time.Minute, nil)
	if err != nil {
		t.Fatal(err)
	}
	cause := errors.New("test connection context ended")
	// 请求 context 可先于读取循环退出，此时 end 尚未写入连接结束原因。
	event.conn.cancel(cause)
	if _, err := session.Wait(context.Background()); !errors.Is(err, ErrDisconnected) || !errors.Is(err, cause) {
		t.Fatalf("连接 context 的结束原因丢失: %v", err)
	}
}

func TestSessionLimitAndRegistration(t *testing.T) {
	server := NewServer("")
	event, ctx := newSessionEvent(t, server)
	other, otherCtx := newSessionEvent(t, server)
	if _, err := event.Capture(ctx, "group", time.Minute, nil); err == nil {
		t.Fatal("未知 scope 应被拒绝")
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := event.Capture(canceled, "user", time.Minute, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("已取消的 context 不应创建会话: %v", err)
	}
	if _, err := (&MessageEvent{}).Capture(ctx, "user", time.Minute, nil); !errors.Is(err, ErrDisconnected) {
		t.Fatalf("未绑定连接的事件不应创建会话: %v", err)
	}
	var first *Session
	for range 1000 {
		session, err := event.Capture(ctx, "user", time.Minute, nil)
		if err != nil {
			t.Fatal(err)
		}
		if first == nil {
			first = session
		}
	}
	if _, err := other.Capture(ctx, "scene", time.Minute, nil); !errors.Is(err, ErrTooManySessions) {
		t.Fatalf("上限应跨连接计算: %v", err)
	}
	first.Close()
	if _, err := other.Capture(ctx, "scene", time.Minute, nil); err != nil {
		t.Fatalf("关闭未释放容量: %v", err)
	}
	event.conn.end(ErrDisconnected)
	if count := server.sessionCount.Load(); count != 1 {
		t.Fatalf("断线清理影响了其他连接: %d", count)
	}
	if _, err := event.Capture(ctx, "user", time.Minute, nil); !errors.Is(err, ErrDisconnected) {
		t.Fatalf("断线后使用连接 context 创建会话丢失断线原因: %v", err)
	}
	if _, err := event.Capture(otherCtx, "user", time.Minute, nil); !errors.Is(err, ErrDisconnected) {
		t.Fatalf("断开的旧事件仍可创建会话: %v", err)
	}
	other.conn.end(ErrDisconnected)
	if count := server.sessionCount.Load(); count != 0 {
		t.Fatalf("连接结束后遗留会话: %d", count)
	}
}

func TestSessionConcurrentWaitersReceiveEachMessageOnce(t *testing.T) {
	event, ctx := newSessionEvent(t, NewServer(""))
	session, err := event.Capture(ctx, "user", time.Second, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	type outcome struct {
		event *MessageEvent
		err   error
	}
	const count = 24
	done := make(chan outcome, count)
	for range count {
		go func() {
			reply, err := session.Wait(ctx)
			done <- outcome{reply, err}
		}()
	}
	for i := range count {
		reply := event.clone()
		reply.Data.ID = fmt.Sprint(i)
		if consumed := event.conn.deliverSession(reply); !consumed {
			t.Fatal("会话未接收消息")
		}
	}
	seen := make(map[string]bool)
	for range count {
		select {
		case got := <-done:
			if got.err != nil || got.event == nil || seen[got.event.Data.ID] {
				t.Fatalf("消息丢失或重复: %+v", got)
			}
			seen[got.event.Data.ID] = true
		case <-time.After(2 * time.Second):
			t.Fatal("并发等待未结束")
		}
	}
}

func TestIsCancelOnlyError(t *testing.T) {
	rbErr := errors.New("rollback failed")
	cause := errors.New("eof")
	if !isCancelOnlyError(context.Canceled) {
		t.Fatal("context.Canceled 应识别为仅取消错误")
	}
	if !isCancelOnlyError(wrapDisconnect(cause)) {
		t.Fatal("wrapDisconnect(cause) 应识别为仅取消错误")
	}
	if !isCancelOnlyError(fmt.Errorf("发送失败: %w", wrapDisconnect(cause))) {
		t.Fatal("包装后的 wrapDisconnect 应识别为仅取消错误")
	}
	if isCancelOnlyError(errors.Join(context.Canceled, rbErr)) {
		t.Fatal("含回滚失败的 errors.Join 不应视为仅取消错误")
	}
	if isCancelOnlyError(fmt.Errorf("清理失败: %w", errors.Join(context.Canceled, rbErr))) {
		t.Fatal("单层 %w 包装的含回滚失败 multi-error 不应视为仅取消错误")
	}
}
