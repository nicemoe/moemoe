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

		var header struct {
			Type string `json:"type"`
		}
		if err := json.Unmarshal(payload, &header); err != nil {
			return fmt.Errorf("解码 robot 帧: %w", err)
		}
		switch header.Type {
		case "":
			return errors.New("robot 帧缺少 type")
		case "result":
			var frame struct {
				Echo    string          `json:"echo"`
				Status  *int            `json:"status"`
				Body    json.RawMessage `json:"body"`
				Trace   string          `json:"trace"`
				Passive json.RawMessage `json:"passive"`
			}
			if err := json.Unmarshal(payload, &frame); err != nil {
				return fmt.Errorf("解码 result 帧: %w", err)
			}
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
			var frame struct {
				Event string          `json:"event"`
				Data  json.RawMessage `json:"data"`
			}
			if err := json.Unmarshal(payload, &frame); err != nil {
				return fmt.Errorf("解码 robot 状态帧: %w", err)
			}
			switch frame.Event {
			case "ready":
				if err := c.ready(frame.Data); err != nil {
					return err
				}
			case "gateway":
				var data struct {
					Up     bool   `json:"up"`
					Reason string `json:"reason"`
				}
				if json.Unmarshal(frame.Data, &data) == nil {
					if data.Up {
						slog.Info(fmt.Sprintf("[Bot %s] QQ gateway restored", c.id))
					} else {
						slog.Warn(fmt.Sprintf("[Bot %s] Lost QQ gateway: %s", c.id, data.Reason))
					}
				}
			}
		case "event":
			var frame struct {
				AppID   string          `json:"app_id"`
				Payload json.RawMessage `json:"payload"`
			}
			if err := json.Unmarshal(payload, &frame); err != nil {
				return fmt.Errorf("解码 event 帧: %w", err)
			}
			if err := c.event(frame.AppID, frame.Payload); err != nil {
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
