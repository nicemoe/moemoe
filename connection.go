package moemoe

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sync"

	"github.com/coder/websocket"
)

type connection struct {
	id     string
	ws     *websocket.Conn
	server *Server

	ctx    context.Context
	cancel context.CancelCauseFunc
	tasks  sync.WaitGroup

	mu       sync.Mutex
	echo     uint64
	waiting  map[string]chan callOutcome
	endErr   error
	sessions map[sessionKey][]*Session

	// 身份由唯一的读取循环更新，事件回调取得值副本。
	info BotInfo
}

type incomingFrame struct {
	Type    string          `json:"type"`
	Echo    string          `json:"echo"`
	Status  *int            `json:"status"`
	Body    json.RawMessage `json:"body"`
	Trace   string          `json:"trace"`
	Passive json.RawMessage `json:"passive"`
	Event   string          `json:"event"`
	Data    json.RawMessage `json:"data"`
	AppID   string          `json:"app_id"`
	Payload json.RawMessage `json:"payload"`
}

// read 保持连接上唯一的读取循环，按帧类型分发回执、状态和事件。
func (c *connection) read(ctx context.Context) error {
	for {
		kind, payload, err := c.ws.Read(ctx)
		if err != nil {
			return err
		}
		if kind != websocket.MessageText {
			return errors.New("robot 协议帧必须是文本消息")
		}

		var frame incomingFrame
		if err := json.Unmarshal(payload, &frame); err != nil {
			return fmt.Errorf("解码 robot 帧: %w", err)
		}
		switch frame.Type {
		case "":
			return errors.New("robot 帧缺少 type")
		case "result":
			if frame.Echo == "" {
				return errors.New("result 回执缺少 echo")
			}
			if frame.Status == nil {
				return errors.New("result 回执缺少有效的 status")
			}

			c.mu.Lock()
			if wait := c.waiting[frame.Echo]; wait != nil {
				delete(c.waiting, frame.Echo)
				wait <- callOutcome{result: Result{
					Status: *frame.Status, Body: frame.Body, Trace: frame.Trace, Passive: frame.Passive,
				}}
			}
			c.mu.Unlock()
		case "robot":
			if frame.Event == "ready" {
				if err := c.ready(frame.Data); err != nil {
					return err
				}
			}
		case "event":
			if err := c.event(frame.AppID, frame.Payload); err != nil {
				return err
			}
		}
	}
}

// end 结束该连接的调用和回调，禁止后续事件启动新任务。
func (c *connection) end(err error) {
	c.mu.Lock()
	if c.endErr != nil {
		c.mu.Unlock()
		return
	}
	c.endErr = err
	waiting := c.waiting
	c.waiting = nil
	for _, sessions := range c.sessions {
		for _, session := range slices.Clone(sessions) {
			session.closeLocked()
		}
	}
	c.mu.Unlock()

	c.cancel(err)
	for _, wait := range waiting {
		wait <- callOutcome{err: err}
	}
}
