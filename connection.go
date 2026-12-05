package moemoe

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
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

	// 身份由读取循环更新，与外部只读快照共用 c.mu 保护。
	info BotInfo
}

func (c *connection) botInfo() BotInfo {
	c.mu.Lock()
	info := c.info
	c.mu.Unlock()
	info.Ready = slices.Clone(info.Ready)
	return info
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

		var frame struct {
			Type    string          `json:"type"`
			Echo    json.RawMessage `json:"echo"`
			Status  json.RawMessage `json:"status"`
			Body    json.RawMessage `json:"body"`
			Trace   json.RawMessage `json:"trace"`
			Passive json.RawMessage `json:"passive"`
			Event   json.RawMessage `json:"event"`
			Data    json.RawMessage `json:"data"`
			AppID   json.RawMessage `json:"app_id"`
			Payload json.RawMessage `json:"payload"`
		}
		if err := json.Unmarshal(payload, &frame); err != nil {
			return fmt.Errorf("解码 robot 帧: %w", err)
		}
		switch frame.Type {
		case "":
			return errors.New("robot 帧缺少 type")
		case "result":
			var echo, trace string
			var status *int
			if len(frame.Echo) > 0 {
				if err := json.Unmarshal(frame.Echo, &echo); err != nil {
					return fmt.Errorf("解码 result 帧: %w", err)
				}
			}
			if len(frame.Status) > 0 {
				if err := json.Unmarshal(frame.Status, &status); err != nil {
					return fmt.Errorf("解码 result 帧: %w", err)
				}
			}
			if len(frame.Trace) > 0 {
				if err := json.Unmarshal(frame.Trace, &trace); err != nil {
					return fmt.Errorf("解码 result 帧: %w", err)
				}
			}
			if echo == "" {
				return errors.New("result 回执缺少 echo")
			}
			if status == nil {
				return errors.New("result 回执缺少有效的 status")
			}

			c.mu.Lock()
			if wait := c.waiting[echo]; wait != nil {
				delete(c.waiting, echo)
				wait <- callOutcome{result: Result{
					Status: *status, Body: frame.Body, Trace: trace, Passive: frame.Passive,
				}}
			}
			c.mu.Unlock()
		case "robot":
			var eventName string
			if len(frame.Event) > 0 {
				if err := json.Unmarshal(frame.Event, &eventName); err != nil {
					return fmt.Errorf("解码 robot 状态帧: %w", err)
				}
			}
			switch eventName {
			case "ready":
				if err := c.ready(frame.Data); err != nil {
					return err
				}
			case "gateway":
				var data struct {
					Up     bool   `json:"up"`
					Reason string `json:"reason"`
				}
				if err := json.Unmarshal(frame.Data, &data); err != nil {
					slog.Warn(fmt.Sprintf("[Bot %s] Decode gateway frame failed: %v", c.id, err))
				} else if data.Up {
					slog.Debug(fmt.Sprintf("[Bot %s] QQ gateway restored", c.id))
				} else {
					slog.Debug(fmt.Sprintf("[Bot %s] Lost QQ gateway: %s", c.id, data.Reason))
				}
			}
		case "event":
			var appID string
			if len(frame.AppID) > 0 {
				if err := json.Unmarshal(frame.AppID, &appID); err != nil {
					return fmt.Errorf("解码 event 帧: %w", err)
				}
			}
			if err := c.event(appID, frame.Payload); err != nil {
				return err
			}
		}
	}
}

func (c *connection) closedErr() error {
	c.mu.Lock()
	err := c.endErr
	c.mu.Unlock()
	return err
}

// end 结束该连接的调用和回调，禁止后续事件启动新任务。返回本次是否首次结束。
func (c *connection) end(err error) bool {
	c.mu.Lock()
	if c.endErr != nil {
		c.mu.Unlock()
		return false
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

	for _, wait := range waiting {
		wait <- callOutcome{err: err}
	}
	c.cancel(err)
	return true
}
