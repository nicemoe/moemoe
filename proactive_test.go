package moemoe_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"github.com/nicemoe/moemoe"
)

func TestServerBotsAndBot(t *testing.T) {
	backend, url, ctx := newCallServer(t)

	if bots := backend.Bots(); len(bots) != 0 {
		t.Fatalf("初始在线机器人应为空，实际 %+v", bots)
	}
	if _, ok := backend.Bot("bot-a"); ok {
		t.Fatal("未连接机器人不应查到")
	}

	peerB := dialCallPeer(t, ctx, url, "bot-b")
	peerA := dialCallPeer(t, ctx, url, "bot-a")
	readyA := `{"type":"robot","event":"ready","data":{"app_id":"1001","openid":"op-a","name":"萌萌A"}}`
	if err := peerA.ws.Write(ctx, websocket.MessageText, []byte(readyA)); err != nil {
		t.Fatal(err)
	}

	deadline := time.Now().Add(3 * time.Second)
	for {
		info, ok := backend.Bot("bot-a")
		if ok && info.AppID == "1001" && info.OpenID == "op-a" && info.Name == "萌萌A" {
			// 修改返回的 Ready 切片不应影响内部状态。
			info.Ready[0] = 'X'
			again, ok := backend.Bot("bot-a")
			if !ok || again.Ready[0] != '{' {
				t.Fatalf("Bot 快照应隔离 Ready 切片: %s", again.Ready)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("等待 ready 同步超时，当前: %+v ok=%v", info, ok)
		}
		time.Sleep(10 * time.Millisecond)
	}

	bots := backend.Bots()
	if len(bots) != 2 || bots[0].ID != "bot-a" || bots[1].ID != "bot-b" {
		t.Fatalf("Bots 应按 ID 升序返回全部在线机器人: %+v", bots)
	}

	_ = peerB.ws.Close(websocket.StatusNormalClosure, "")
	deadline = time.Now().Add(3 * time.Second)
	for {
		if _, ok := backend.Bot("bot-b"); !ok {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("断开后的机器人未从在线表移除")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if bots := backend.Bots(); len(bots) != 1 || bots[0].ID != "bot-a" {
		t.Fatalf("断开 bot-b 后应仅剩 bot-a: %+v", bots)
	}
}

func TestServerSendGroup(t *testing.T) {
	backend, url, ctx := newCallServer(t)

	if _, err := backend.SendGroup(ctx, "bot-a", "", moemoe.Message{moemoe.Text("hi")}); err == nil {
		t.Fatal("空 groupOpenID 应返回错误")
	}
	if _, err := backend.SendGroup(ctx, "offline", "grp-1", moemoe.Message{moemoe.Text("hi")}); !errors.Is(err, moemoe.ErrDisconnected) {
		t.Fatalf("离线机器人应返回 ErrDisconnected，实际 %v", err)
	}

	peer := dialCallPeer(t, ctx, url, "bot-a")

	t.Run("markdown with force verify omits msg_id", func(t *testing.T) {
		done := make(chan struct {
			res []moemoe.Result
			err error
		}, 1)
		go func() {
			res, err := backend.SendGroup(ctx, "bot-a", "grp-1", moemoe.Message{
				moemoe.Markdown{Content: "**开服**", ForceVerifyImageResource: true},
			})
			done <- struct {
				res []moemoe.Result
				err error
			}{res, err}
		}()

		frame := peer.nextCall(t, ctx)
		if frame.Method != http.MethodPost || frame.Path != "/v2/groups/grp-1/messages" || string(frame.Passive) != `"auto"` {
			t.Fatalf("主动群发调用帧不符: %+v", frame)
		}
		var body map[string]json.RawMessage
		if err := json.Unmarshal(frame.Body, &body); err != nil {
			t.Fatal(err)
		}
		if _, hasMsgID := body["msg_id"]; hasMsgID {
			t.Fatalf("主动发送不应携带 msg_id: %s", frame.Body)
		}
		if string(body["msg_type"]) != "2" {
			t.Fatalf("Markdown msg_type 应为 2: %s", frame.Body)
		}
		var md moemoe.Markdown
		if err := json.Unmarshal(body["markdown"], &md); err != nil {
			t.Fatal(err)
		}
		if md.Content != "**开服**" || !md.ForceVerifyImageResource {
			t.Fatalf("Markdown 内容不符: %+v", md)
		}

		if err := wsjson.Write(ctx, peer.ws, map[string]any{
			"type": "result", "echo": frame.Echo, "status": 200,
			"body": json.RawMessage(`{"id":"sent-1"}`), "trace": "t1",
			"passive": json.RawMessage(`{"used":false}`),
		}); err != nil {
			t.Fatal(err)
		}

		got := <-done
		if got.err != nil || len(got.res) != 1 || got.res[0].Status != 200 {
			t.Fatalf("发送回执不符: res=%+v err=%v", got.res, got.err)
		}
	})

	t.Run("text and image omit msg_id and return call error", func(t *testing.T) {
		done := make(chan struct {
			res []moemoe.Result
			err error
		}, 1)
		go func() {
			res, err := backend.SendGroup(ctx, "bot-a", "grp-2", moemoe.Message{
				moemoe.Text("你好"),
				moemoe.Image("https://example.com/a.jpg"),
			})
			done <- struct {
				res []moemoe.Result
				err error
			}{res, err}
		}()

		upload := peer.nextCall(t, ctx)
		if upload.Path != "/v2/groups/grp-2/files" {
			t.Fatalf("预期先转存图片，实际 %s", upload.Path)
		}
		if err := wsjson.Write(ctx, peer.ws, map[string]any{
			"type": "result", "echo": upload.Echo, "status": 200,
			"body": json.RawMessage(`{"file_info":"fi-1"}`),
		}); err != nil {
			t.Fatal(err)
		}

		send := peer.nextCall(t, ctx)
		if send.Path != "/v2/groups/grp-2/messages" || string(send.Passive) != `"auto"` {
			t.Fatalf("媒体消息调用帧不符: %+v", send)
		}
		var body map[string]json.RawMessage
		if err := json.Unmarshal(send.Body, &body); err != nil {
			t.Fatal(err)
		}
		if _, hasMsgID := body["msg_id"]; hasMsgID {
			t.Fatalf("媒体主动消息不应携带 msg_id: %s", send.Body)
		}
		if string(body["msg_type"]) != "7" || string(body["content"]) != `"你好"` {
			t.Fatalf("媒体消息体不符: %s", send.Body)
		}
		if err := wsjson.Write(ctx, peer.ws, map[string]any{
			"type": "result", "echo": send.Echo, "status": 403,
			"body": json.RawMessage(`{"err_code":40011026,"message":"blocked"}`),
		}); err != nil {
			t.Fatal(err)
		}

		got := <-done
		var callErr *moemoe.CallError
		if !errors.As(got.err, &callErr) || callErr.Status != 403 {
			t.Fatalf("应返回 403 CallError，实际 %v", got.err)
		}
	})
}

func TestServerStartBotTaskLifecycle(t *testing.T) {
	backend, url, ctx := newCallServer(t)

	if _, err := backend.StartBotTask("offline", func(context.Context) error { return nil }); !errors.Is(err, moemoe.ErrDisconnected) {
		t.Fatalf("离线机器人应返回 ErrDisconnected，实际 %v", err)
	}

	peerA := dialCallPeer(t, ctx, url, "bot-a")
	_ = dialCallPeer(t, ctx, url, "bot-b")

	canceledA := make(chan struct{})
	taskA, err := backend.StartBotTask("bot-a", func(taskCtx context.Context) error {
		<-taskCtx.Done()
		close(canceledA)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	taskB, err := backend.StartBotTask("bot-b", func(taskCtx context.Context) error {
		<-taskCtx.Done()
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	// 仅断开 bot-a，bot-a 任务取消退出，bot-b 任务保持存活。
	_ = peerA.ws.Close(websocket.StatusNormalClosure, "")
	select {
	case <-canceledA:
	case <-time.After(3 * time.Second):
		t.Fatal("bot-a 断开后其连接任务未取消")
	}
	select {
	case <-taskA.Done():
	case <-time.After(3 * time.Second):
		t.Fatal("bot-a 任务未完成退出")
	}
	select {
	case <-taskB.Done():
		t.Fatal("bot-a 断开不应影响 bot-b 的连接任务")
	default:
	}
	taskB.Cancel()
	<-taskB.Done()
}
