package moemoe

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"strconv"

	"github.com/coder/websocket"
)

// ErrDisconnected 表示调用指定的机器人连接不存在或已经结束。
var ErrDisconnected = errors.New("机器人连接已断开")

// Call 是发给 robot 的接口请求。Body 为 nil 时省略请求体。
type Call struct {
	Method string          `json:"method"`
	Path   string          `json:"path"`
	Body   json.RawMessage `json:"body,omitempty"`
	// Passive 为 auto 时由 robot 管理消息的被动凭据和回复序号，空字符串时省略。
	Passive string `json:"passive,omitempty"`
}

// Result 保留 robot 回执。Body 为 nil 表示回执省略了该字段。
type Result struct {
	Status int
	Body   json.RawMessage
	Trace  string
	// Passive 保留回执中 passive 的 JSON 原文，nil 表示省略该字段。
	Passive json.RawMessage
}

// CallError 表示 robot 返回了非 2xx 状态，包含原始回执。
type CallError struct {
	Result
}

// Error 返回回执状态、错误体中的原因和链路号。
func (e *CallError) Error() string {
	detail := fmt.Sprintf("robot status=%d", e.Status)
	var body struct {
		ErrCode json.RawMessage `json:"err_code"`
		Code    json.RawMessage `json:"code"`
		Message json.RawMessage `json:"message"`
		Error   json.RawMessage `json:"error"`
	}
	if json.Unmarshal(e.Body, &body) == nil {
		for _, raw := range [2]json.RawMessage{body.ErrCode, body.Code} {
			if code := string(raw); code != "" && code != "null" {
				detail += " err_code=" + code
				break
			}
		}
		for _, raw := range [2]json.RawMessage{body.Message, body.Error} {
			var message string
			if json.Unmarshal(raw, &message) == nil && message != "" {
				detail += " " + message
				break
			}
		}
	}
	if e.Trace != "" {
		detail += " trace=" + e.Trace
	}
	return detail
}

type callOutcome struct {
	result Result
	err    error
}

// Call 向 botID 的当前连接发送请求并等待对应回执。非 2xx 回执同时返回 Result 和 CallError。
// 发送前检查 ctx；底层 WebSocket 写入使用连接上下文以免单次超时断开共享连接，发送后的取消或超时只结束本次回执等待。
func (s *Server) Call(ctx context.Context, botID string, request Call) (Result, error) {
	s.mu.RLock()
	conn := s.connections[botID]
	s.mu.RUnlock()

	if conn == nil {
		return Result{}, fmt.Errorf("机器人 %q %s %s: %w", botID, request.Method, request.Path, ErrDisconnected)
	}
	return conn.call(ctx, request)
}

func (c *connection) call(ctx context.Context, request Call) (result Result, err error) {
	defer func() {
		if err != nil {
			err = fmt.Errorf("机器人 %q %s %s: %w", c.id, request.Method, request.Path, err)
		}
	}()

	wait := make(chan callOutcome, 1)
	c.mu.Lock()
	if err := c.endErr; err != nil {
		c.mu.Unlock()
		return Result{}, err
	}
	if err := ctx.Err(); err != nil {
		c.mu.Unlock()
		return Result{}, err
	}
	c.echo++
	echo := strconv.FormatUint(c.echo, 10)
	c.waiting[echo] = wait
	c.mu.Unlock()

	defer func() {
		c.mu.Lock()
		delete(c.waiting, echo)
		c.mu.Unlock()
	}()

	frame := struct {
		Type string `json:"type"`
		Echo string `json:"echo"`
		Call
	}{Type: "call", Echo: echo, Call: request}
	payload, err := json.Marshal(frame)
	if err != nil {
		return Result{}, fmt.Errorf("编码 call: %w", err)
	}
	if err := c.ws.Write(c.ctx, websocket.MessageText, payload); err != nil {
		if endErr := c.closedErr(); endErr != nil {
			return Result{}, endErr
		}
		if c.ctx.Err() != nil {
			return Result{}, fmt.Errorf("%w: %w", ErrDisconnected, context.Cause(c.ctx))
		}
		if errors.Is(err, net.ErrClosed) {
			err = fmt.Errorf("%w: %w", ErrDisconnected, err)
		}
		return Result{}, fmt.Errorf("发送 call: %w", err)
	}

	select {
	case outcome := <-wait:
		if outcome.err != nil {
			return Result{}, outcome.err
		}
		result := outcome.result
		if result.Status < 200 || result.Status >= 300 {
			return result, &CallError{Result: result}
		}
		return result, nil
	case <-ctx.Done():
		if endErr := c.closedErr(); endErr != nil {
			return Result{}, endErr
		}
		if c.ctx.Err() != nil {
			return Result{}, fmt.Errorf("%w: %w", ErrDisconnected, context.Cause(c.ctx))
		}
		return Result{}, ctx.Err()
	}
}
