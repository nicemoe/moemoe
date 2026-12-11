package moemoe_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"github.com/nicemoe/moemoe"
)

func TestOnEventGroupNotificationsAndEventIDSend(t *testing.T) {
	backend, url, ctx := newCallServer(t)

	gotAdd := make(chan *moemoe.Event, 1)
	gotJoinReq := make(chan *moemoe.Event, 1)
	gotMember := make(chan *moemoe.Event, 1)
	gotAny := make(chan string, 4)

	if err := backend.OnEvent("GROUP_ADD_ROBOT", func(ctx context.Context, ev *moemoe.Event) error {
		gotAdd <- ev
		_, err := ev.Send(ctx, moemoe.Message{moemoe.Markdown{Content: "# 第 1 步"}})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := backend.OnEvent("GROUP_JOIN_REQUEST", func(ctx context.Context, ev *moemoe.Event) error {
		gotJoinReq <- ev
		_, err := ev.Call(ctx, moemoe.Call{
			Method: http.MethodPost,
			Path:   "/v2/groups/" + ev.GroupOpenID() + "/approval_join_request/" + ev.MemberOpenID(),
			Body:   json.RawMessage(`{"op":"approve","join_request_id":"` + ev.JoinRequestID() + `"}`),
		})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := backend.OnEvent("GROUP_MEMBER_ADD", func(_ context.Context, ev *moemoe.Event) error {
		gotMember <- ev
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := backend.OnEvent("", func(_ context.Context, ev *moemoe.Event) error {
		gotAny <- ev.Type
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	peer := dialCallPeer(t, ctx, url, "test-bot")

	// 1. GROUP_ADD_ROBOT 携带 event_id 回复群消息，省略 msg_id。
	addFrame := `{"type":"event","app_id":"app-1","payload":{"id":"ev-add-1","s":10,"t":"GROUP_ADD_ROBOT","d":{"group_openid":"grp-1","op_member_openid":"op-1"}}}`
	if err := peer.ws.Write(ctx, websocket.MessageText, []byte(addFrame)); err != nil {
		t.Fatal(err)
	}
	call := peer.nextCall(t, ctx)
	if call.Method != http.MethodPost || call.Path != "/v2/groups/grp-1/messages" || string(call.Passive) != `"auto"` {
		t.Fatalf("GROUP_ADD_ROBOT 回复帧不符: %+v", call)
	}
	var body map[string]json.RawMessage
	if err := json.Unmarshal(call.Body, &body); err != nil {
		t.Fatal(err)
	}
	if _, hasMsgID := body["msg_id"]; hasMsgID || string(body["event_id"]) != `"ev-add-1"` {
		t.Fatalf("通知回复应携带 event_id 且省略 msg_id: %s", call.Body)
	}
	if err := wsjson.Write(ctx, peer.ws, map[string]any{"type": "result", "echo": call.Echo, "status": 200, "body": json.RawMessage(`{"id":"ok"}`)}); err != nil {
		t.Fatal(err)
	}
	evAdd := <-gotAdd
	if evAdd.GroupOpenID() != "grp-1" || evAdd.ID != "ev-add-1" {
		t.Fatalf("GROUP_ADD_ROBOT 字段不符: %+v", evAdd)
	}

	// 2. GROUP_JOIN_REQUEST 读取 member_openid 和 join_request_id 并调用审核接口。
	reqFrame := `{"type":"event","app_id":"app-1","payload":{"id":"ev-req-1","s":11,"t":"GROUP_JOIN_REQUEST","d":{"group_openid":"grp-1","member_openid":"mem-1","join_request_id":"jr-99"}}}`
	if err := peer.ws.Write(ctx, websocket.MessageText, []byte(reqFrame)); err != nil {
		t.Fatal(err)
	}
	approveCall := peer.nextCall(t, ctx)
	if approveCall.Path != "/v2/groups/grp-1/approval_join_request/mem-1" {
		t.Fatalf("审核接口路径不符: %+v", approveCall)
	}
	if err := wsjson.Write(ctx, peer.ws, map[string]any{"type": "result", "echo": approveCall.Echo, "status": 200, "body": json.RawMessage(`{}`)}); err != nil {
		t.Fatal(err)
	}
	evReq := <-gotJoinReq
	if evReq.MemberOpenID() != "mem-1" || evReq.JoinRequestID() != "jr-99" {
		t.Fatalf("GROUP_JOIN_REQUEST 字段不符: %+v", evReq)
	}

	// 3. GROUP_MEMBER_ADD 正常分发（含 union_group_openid / union_openid 解析），且不触发消息回调。
	memFrame := `{"type":"event","app_id":"app-1","payload":{"id":"ev-mem-1","s":12,"t":"GROUP_MEMBER_ADD","d":{"group_openid":"grp-1","union_group_openid":"ugrp-1","member_openid":"mem-2","union_openid":"umem-2"}}}`
	if err := peer.ws.Write(ctx, websocket.MessageText, []byte(memFrame)); err != nil {
		t.Fatal(err)
	}
	select {
	case evMem := <-gotMember:
		if evMem.MemberOpenID() != "mem-2" || evMem.GroupOpenID() != "grp-1" ||
			evMem.UnionGroupOpenID() != "ugrp-1" || evMem.UnionOpenID() != "umem-2" {
			t.Fatalf("GROUP_MEMBER_ADD 字段不符: group=%q ugroup=%q member=%q umember=%q",
				evMem.GroupOpenID(), evMem.UnionGroupOpenID(), evMem.MemberOpenID(), evMem.UnionOpenID())
		}
	case <-time.After(3 * time.Second):
		t.Fatal("未收到 GROUP_MEMBER_ADD 通知")
	}

	for range 3 {
		select {
		case <-gotAny:
		case <-time.After(3 * time.Second):
			t.Fatal("通配 OnEvent 漏收通知")
		}
	}
}
