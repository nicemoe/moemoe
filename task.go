package moemoe

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"runtime/debug"
	"sync"
)

// Task 表示由 Server 或机器人连接托管的后台任务句柄。
// 任务独立于单次命令回调存活，并在所属连接断开、替换或 Server.Close 时取消并等待退出。
type Task struct {
	cancel context.CancelFunc
	done   chan struct{}
}

// Cancel 取消该后台任务的 context；重复调用安全。
func (t *Task) Cancel() {
	if t != nil {
		t.cancel()
	}
}

var closedTaskDone = func() chan struct{} {
	ch := make(chan struct{})
	close(ch)
	return ch
}()

// Done 在该后台任务退出（完成、取消、失败或 panic 恢复）后关闭；t 为 nil 时返回已关闭通道。
func (t *Task) Done() <-chan struct{} {
	if t == nil {
		return closedTaskDone
	}
	return t.done
}

// StartTask 启动应用级后台任务，随 Server.Close 取消并等待退出。
// fn 返回的非取消错误及 panic 在框架边界记录一次；Server 开始关闭后返回 net.ErrClosed。
func (s *Server) StartTask(fn func(context.Context) error) (*Task, error) {
	if fn == nil {
		return nil, errors.New("后台任务函数不能为空")
	}
	s.mu.RLock()
	if s.connections == nil {
		s.mu.RUnlock()
		return nil, net.ErrClosed
	}
	s.handlers.Add(1)
	s.mu.RUnlock()

	return runManagedTask(s.closeCtx, &s.handlers, "", fn), nil
}

// StartBotTask 启动归属于指定在线机器人连接的后台任务。
// 机器人不在线时返回 ErrDisconnected；任务随该连接断开、同 ID 新连接替换或 Server.Close 取消并等待退出。
func (s *Server) StartBotTask(botID string, fn func(context.Context) error) (*Task, error) {
	if fn == nil {
		return nil, errors.New("后台任务函数不能为空")
	}
	s.mu.RLock()
	if s.connections == nil {
		s.mu.RUnlock()
		return nil, net.ErrClosed
	}
	conn := s.connections[botID]
	s.mu.RUnlock()
	if conn == nil {
		return nil, fmt.Errorf("机器人 %q 启动连接任务: %w", botID, ErrDisconnected)
	}
	return conn.startTask(fn)
}

// StartTask 启动归属于收到本事件的机器人连接的后台任务。
// 任务在命令回调返回后继续存活，在该连接断开、被同 ID 新连接替换或 Server.Close 时取消并等待退出。
func (e *MessageEvent) StartTask(fn func(context.Context) error) (*Task, error) {
	if fn == nil {
		return nil, errors.New("后台任务函数不能为空")
	}
	if e == nil || e.conn == nil {
		return nil, ErrDisconnected
	}
	return e.conn.startTask(fn)
}

func (c *connection) startTask(fn func(context.Context) error) (*Task, error) {
	c.mu.Lock()
	if c.endErr != nil {
		err := c.endErr
		c.mu.Unlock()
		return nil, err
	}
	c.tasks.Add(1)
	c.mu.Unlock()

	return runManagedTask(c.ctx, &c.tasks, c.id, fn), nil
}

func runManagedTask(parent context.Context, wg *sync.WaitGroup, botID string, fn func(context.Context) error) *Task {
	ctx, cancel := context.WithCancel(parent)
	task := &Task{
		cancel: cancel,
		done:   make(chan struct{}),
	}
	label := "[Task] Background task"
	if botID != "" {
		label = fmt.Sprintf("[Bot %s] Background task", botID)
	}
	go func() {
		defer wg.Done()
		defer close(task.done)
		defer cancel()
		runProtected(ctx, label, fn)
	}()
	return task
}

func runProtected(ctx context.Context, label string, fn func(context.Context) error) {
	defer func() {
		if value := recover(); value != nil {
			slog.Error(fmt.Sprintf("%s panicked: %v\n%s", label, value, debug.Stack()))
		}
	}()
	if ctx.Err() != nil {
		return
	}
	if err := fn(ctx); err != nil {
		if ctx.Err() != nil && isCancelOnlyError(err) {
			return
		}
		slog.Error(fmt.Sprintf("%s failed: %v", label, err))
	}
}

type disconnectError struct {
	cause error
}

func wrapDisconnect(cause error) error {
	if cause == nil {
		return ErrDisconnected
	}
	return disconnectError{cause: cause}
}

func (e disconnectError) Error() string {
	return fmt.Sprintf("%s: %v", ErrDisconnected.Error(), e.cause)
}

func (e disconnectError) Is(target error) bool {
	return target == ErrDisconnected
}

func (e disconnectError) Unwrap() error {
	return e.cause
}

// isCancelOnlyError 仅在错误（或 errors.Join 的每一分支）均属于取消或断连时返回 true，
// 避免 errors.Join(context.Canceled, rollbackErr)（含单层 %w 包装）中的回滚错误被静默吞掉。
func isCancelOnlyError(err error) bool {
	if err == nil {
		return true
	}
	if err == context.Canceled || err == ErrDisconnected {
		return true
	}
	if is, ok := err.(interface{ Is(error) bool }); ok {
		if is.Is(context.Canceled) || is.Is(ErrDisconnected) {
			return true
		}
	}
	if multi, ok := err.(interface{ Unwrap() []error }); ok {
		errs := multi.Unwrap()
		if len(errs) == 0 {
			return false
		}
		for _, sub := range errs {
			if !isCancelOnlyError(sub) {
				return false
			}
		}
		return true
	}
	if inner := errors.Unwrap(err); inner != nil {
		return isCancelOnlyError(inner)
	}
	return false
}
