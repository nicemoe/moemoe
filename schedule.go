package moemoe

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"time"
)

// Schedule 描述一个由 Server 托管的按周/时/分定期执行的计划任务。
// Weekdays 为空表示每天触发；Hours（0–23）和 Minutes（0–59）均必填；Location 为 nil 时使用 time.Local。
// MisfireGrace 大于 0 时，若错过计划时刻超过该宽限期则记录警告并跳过本次执行，不堆积补跑。
// 同一 Schedule 同时最多运行一个实例，随 Server.Close 取消并等待退出。
type Schedule struct {
	ID           string
	Location     *time.Location
	Weekdays     []time.Weekday
	Hours        []int
	Minutes      []int
	MisfireGrace time.Duration
	Run          func(context.Context) error
}

type compiledSchedule struct {
	id       string
	location *time.Location
	weekdays [7]bool
	hours    []int
	minutes  []int
	grace    time.Duration
	run      func(context.Context) error
}

func compileSchedule(spec Schedule) (compiledSchedule, error) {
	if spec.ID == "" {
		return compiledSchedule{}, errors.New("定时任务 ID 不能为空")
	}
	if spec.Run == nil {
		return compiledSchedule{}, fmt.Errorf("定时任务 %q 缺少执行函数", spec.ID)
	}
	if spec.MisfireGrace < 0 {
		return compiledSchedule{}, fmt.Errorf("定时任务 %q 的宽限期不能为负数", spec.ID)
	}
	if len(spec.Hours) == 0 {
		return compiledSchedule{}, fmt.Errorf("定时任务 %q 必须指定至少一个小时", spec.ID)
	}
	if len(spec.Minutes) == 0 {
		return compiledSchedule{}, fmt.Errorf("定时任务 %q 必须指定至少一个分钟", spec.ID)
	}

	hours, err := normalizeScheduleUnits(spec.ID, "小时", spec.Hours, 23)
	if err != nil {
		return compiledSchedule{}, err
	}
	minutes, err := normalizeScheduleUnits(spec.ID, "分钟", spec.Minutes, 59)
	if err != nil {
		return compiledSchedule{}, err
	}

	var weekdays [7]bool
	if len(spec.Weekdays) == 0 {
		for i := range weekdays {
			weekdays[i] = true
		}
	} else {
		for _, wd := range spec.Weekdays {
			if wd < time.Sunday || wd > time.Saturday {
				return compiledSchedule{}, fmt.Errorf("定时任务 %q 的星期 %d 无效", spec.ID, wd)
			}
			weekdays[wd] = true
		}
	}

	loc := spec.Location
	if loc == nil {
		loc = time.Local
	}
	return compiledSchedule{
		id:       spec.ID,
		location: loc,
		weekdays: weekdays,
		hours:    hours,
		minutes:  minutes,
		grace:    spec.MisfireGrace,
		run:      spec.Run,
	}, nil
}

// Next 计算指定时刻之后（严格晚于 after）的最近一次触发时刻。
func (s Schedule) Next(after time.Time) (time.Time, error) {
	compiled, err := compileSchedule(s)
	if err != nil {
		return time.Time{}, err
	}
	return compiled.next(after), nil
}

func (c compiledSchedule) next(after time.Time) time.Time {
	base := after.In(c.location)
	y, m, d := base.Date()
	for offset := 0; offset <= 8; offset++ {
		day := time.Date(y, m, d+offset, 0, 0, 0, 0, c.location)
		if !c.weekdays[day.Weekday()] {
			continue
		}
		cy, cm, cd := day.Date()
		for _, h := range c.hours {
			for _, min := range c.minutes {
				candidate := time.Date(cy, cm, cd, h, min, 0, 0, c.location)
				if candidate.After(after) {
					return candidate
				}
			}
		}
	}
	panic("moemoe: compiled schedule has no matching weekday")
}

// Schedule 在 Server 上启动一个定时计划任务，返回可用于单独取消或等待退出的 Task 句柄。
// 任务归属于应用生命周期，随 Server.Close 取消并等待退出；单次执行失败或 panic 不会终止后续调度。
func (s *Server) Schedule(spec Schedule) (*Task, error) {
	return s.scheduleWithClock(spec, time.Now, nil)
}

func (s *Server) scheduleWithClock(
	spec Schedule,
	now func() time.Time,
	wait func(context.Context, time.Time) bool,
) (*Task, error) {
	compiled, err := compileSchedule(spec)
	if err != nil {
		return nil, err
	}
	if wait == nil {
		wait = func(ctx context.Context, target time.Time) bool {
			for {
				delay := target.Sub(now())
				if delay <= 0 {
					return ctx.Err() == nil
				}
				timer := time.NewTimer(delay)
				select {
				case <-ctx.Done():
					timer.Stop()
					return false
				case <-timer.C:
				}
			}
		}
	}

	return s.StartTask(func(ctx context.Context) error {
		cursor := now()
		for {
			scheduled := compiled.next(cursor)
			if !wait(ctx, scheduled) || ctx.Err() != nil {
				return nil
			}
			actual := now()
			if compiled.grace > 0 && actual.Sub(scheduled) > compiled.grace {
				slog.Warn(fmt.Sprintf("[Schedule] Job %s missed grace window (%v > %v), skipped",
					compiled.id, actual.Sub(scheduled).Round(time.Second), compiled.grace))
				cursor = actual
				continue
			}
			runProtected(ctx, fmt.Sprintf("[Schedule] Job %s", compiled.id), compiled.run)
			if ctx.Err() != nil {
				return nil
			}
			cursor = now()
			if cursor.Before(scheduled) {
				cursor = scheduled
			}
		}
	})
}

func normalizeScheduleUnits(id, unit string, values []int, maxVal int) ([]int, error) {
	out := slices.Clone(values)
	for _, v := range out {
		if v < 0 || v > maxVal {
			return nil, fmt.Errorf("定时任务 %q 的%s %d 超出 0–%d 范围", id, unit, v, maxVal)
		}
	}
	slices.Sort(out)
	return slices.Compact(out), nil
}
