package moemoe

import (
	"context"
	"errors"
	"net"
	"sync/atomic"
	"testing"
	"time"
)

func TestScheduleNextCalculation(t *testing.T) {
	shanghai := time.FixedZone("Asia/Shanghai", 8*3600)

	t.Run("daily report 07:15", func(t *testing.T) {
		s := Schedule{
			ID: "daily-report", Location: shanghai,
			Hours: []int{7}, Minutes: []int{15},
			Run: func(context.Context) error { return nil },
		}
		// 同日早于 07:15
		got, err := s.Next(time.Date(2026, 9, 1, 7, 14, 59, 0, shanghai))
		want := time.Date(2026, 9, 1, 7, 15, 0, 0, shanghai)
		if err != nil || !got.Equal(want) {
			t.Fatalf("got %v err=%v; want %v", got, err, want)
		}
		// 恰好在 07:15 应推到次日 07:15
		got, err = s.Next(want)
		wantNext := time.Date(2026, 9, 2, 7, 15, 0, 0, shanghai)
		if err != nil || !got.Equal(wantNext) {
			t.Fatalf("got %v err=%v; want %v", got, err, wantNext)
		}
	})

	t.Run("multiple hours auth-check", func(t *testing.T) {
		s := Schedule{
			ID: "auth-check", Location: shanghai,
			Hours: []int{22, 12, 17, 12}, Minutes: []int{30},
			Run: func(context.Context) error { return nil },
		}
		got, err := s.Next(time.Date(2026, 9, 1, 12, 30, 0, 0, shanghai))
		want := time.Date(2026, 9, 1, 17, 30, 0, 0, shanghai)
		if err != nil || !got.Equal(want) {
			t.Fatalf("got %v err=%v; want %v", got, err, want)
		}
	})

	t.Run("weekdays wed and fri", func(t *testing.T) {
		s := Schedule{
			ID: "world-boss", Location: shanghai,
			Weekdays: []time.Weekday{time.Wednesday, time.Friday},
			Hours:    []int{19}, Minutes: []int{30},
			Run: func(context.Context) error { return nil },
		}
		// 2026-09-01 是星期二，下次应为 2026-09-02（周三）19:30。
		got, err := s.Next(time.Date(2026, 9, 1, 20, 0, 0, 0, shanghai))
		want := time.Date(2026, 9, 2, 19, 30, 0, 0, shanghai)
		if err != nil || !got.Equal(want) {
			t.Fatalf("got %v err=%v; want %v", got, err, want)
		}
		// 周三 19:30 后应跳到周五 19:30（2026-09-04）。
		got, err = s.Next(want)
		wantFri := time.Date(2026, 9, 4, 19, 30, 0, 0, shanghai)
		if err != nil || !got.Equal(wantFri) {
			t.Fatalf("got %v err=%v; want %v", got, err, wantFri)
		}
	})

	t.Run("validation errors", func(t *testing.T) {
		noop := func(context.Context) error { return nil }
		for _, bad := range []Schedule{
			{ID: "", Hours: []int{7}, Minutes: []int{0}, Run: noop},
			{ID: "no-fn", Hours: []int{7}, Minutes: []int{0}},
			{ID: "bad-h", Hours: []int{24}, Minutes: []int{0}, Run: noop},
			{ID: "bad-m", Hours: []int{7}, Minutes: []int{60}, Run: noop},
			{ID: "bad-wd", Weekdays: []time.Weekday{9}, Hours: []int{7}, Minutes: []int{0}, Run: noop},
			{ID: "neg-grace", Hours: []int{7}, Minutes: []int{0}, MisfireGrace: -time.Second, Run: noop},
		} {
			if _, err := bad.Next(time.Now()); err == nil {
				t.Errorf("非法配置应报错: %+v", bad)
			}
		}
	})
}

func TestScheduleMisfireErrorIsolationAndShutdown(t *testing.T) {
	shanghai := time.FixedZone("Asia/Shanghai", 8*3600)
	srv := NewServer("")
	defer func() { _ = srv.Close() }()

	// 模拟时间线：
	// 第 1 次触发 07:15，在 07:18（迟到 3 分钟 <= 5 分钟宽限期）-> 正常执行（返回业务错误，不应终止后续调度）。
	// 第 2 次触发次日 07:15，在 07:21（迟到 6 分钟 > 5 分钟宽限期）-> 跳过执行。
	// 第 3 次触发第三日 07:15，在 07:15 -> 正常执行（触发 panic，恢复后继续）。
	// 第 4 次触发第四日 07:15，在 07:15 -> 正常执行并取消任务。
	var clockMu atomic.Value
	setNow := func(tm time.Time) { clockMu.Store(tm) }
	getNow := func() time.Time { return clockMu.Load().(time.Time) }

	setNow(time.Date(2026, 9, 1, 7, 0, 0, 0, shanghai))

	step := 0
	var runs atomic.Int32
	done := make(chan struct{})

	var task *Task
	var err error
	task, err = srv.scheduleWithClock(Schedule{
		ID:           "misfire-test",
		Location:     shanghai,
		Hours:        []int{7},
		Minutes:      []int{15},
		MisfireGrace: 5 * time.Minute,
		Run: func(ctx context.Context) error {
			n := runs.Add(1)
			switch n {
			case 1:
				return errors.New("单次业务失败")
			case 2:
				panic("单次 panic 隔离")
			case 3:
				close(done)
				return nil
			}
			return nil
		},
	}, getNow, func(ctx context.Context, target time.Time) bool {
		if ctx.Err() != nil {
			return false
		}
		step++
		switch step {
		case 1:
			setNow(target.Add(3 * time.Minute)) // 宽限内，应执行 (runs=1)
			return true
		case 2:
			setNow(target.Add(6 * time.Minute)) // 超宽限，应跳过
			return true
		case 3:
			setNow(target) // 正常执行并 panic (runs=2)
			return true
		case 4:
			setNow(target) // 正常执行并通知完成 (runs=3)
			return true
		default:
			<-ctx.Done()
			return false
		}
	})
	if err != nil {
		t.Fatal(err)
	}

	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("等待定时任务运行超时")
	}
	task.Cancel()
	select {
	case <-task.Done():
	case <-time.After(3 * time.Second):
		t.Fatal("定时任务取消后未退出")
	}
	if runs.Load() != 3 {
		t.Fatalf("预期实际执行 3 次（含跳过 1 次超宽限），实际 %d", runs.Load())
	}

	// Server.Close 后不可再注册定时任务。
	if err := srv.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := srv.Schedule(Schedule{
		ID: "after-close", Hours: []int{7}, Minutes: []int{15},
		Run: func(context.Context) error { return nil },
	}); !errors.Is(err, net.ErrClosed) {
		t.Fatalf("Close 后注册定时任务应返回 net.ErrClosed，实际 %v", err)
	}
}

func TestScheduleDefaultWaitRechecksWallClock(t *testing.T) {
	srv := NewServer("")
	defer func() { _ = srv.Close() }()

	base := time.Date(2026, 4, 15, 7, 14, 59, 980_000_000, time.FixedZone("CST", 8*3600))
	var calls atomic.Int32
	now := func() time.Time {
		switch calls.Add(1) {
		case 1, 2:
			// 首次安排与进入 wait：距 07:15:00 差 20ms
			return base
		case 3:
			// 模拟定时唤醒瞬间墙钟回拨 15ms（仍在目标之前）
			return base.Add(5 * time.Millisecond)
		default:
			// 二次等待后越过目标时间
			return base.Add(30 * time.Millisecond)
		}
	}

	ran := make(chan int32, 1)
	task, err := srv.scheduleWithClock(Schedule{
		ID: "wall-clock-recheck", Hours: []int{7}, Minutes: []int{15},
		Location: base.Location(),
		Run: func(context.Context) error {
			select {
			case ran <- calls.Load():
			default:
			}
			return nil
		},
	}, now, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer task.Cancel()

	select {
	case gotCalls := <-ran:
		if gotCalls < 4 {
			t.Fatalf("墙钟回拨时未重新等待至目标时间，触发时 now 调用次数=%d", gotCalls)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("等待墙钟复核超时")
	}
}
