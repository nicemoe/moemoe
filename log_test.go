package moemoe

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"
	"time"
)

func TestLogHandlerColorAndPlain(t *testing.T) {
	ts := time.Date(2026, 11, 27, 1, 20, 30, 100_000_000, time.UTC)

	t.Run("colored with component and levels", func(t *testing.T) {
		var buf bytes.Buffer
		h := newLogHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}, true)
		for _, tc := range []struct {
			level slog.Level
			msg   string
			want  string
		}{
			{
				slog.LevelDebug,
				"[Bot 1] raw frame",
				logGreen + "[2026-11-27 01:20:30.100]" + logReset + " " +
					logYellow + "[moemoe]" + logReset + " " +
					logCyan + "[DEBUG]" + logReset + " " +
					logGreen + "[Bot 1]" + logReset + " raw frame\n",
			},
			{
				slog.LevelInfo,
				"[MongoDB] MongoDB client connected to test (authenticated)",
				logGreen + "[2026-11-27 01:20:30.100]" + logReset + " " +
					logYellow + "[moemoe]" + logReset + " " +
					logBold + "[INFO]" + logReset + " " +
					logGreen + "[MongoDB]" + logReset + " MongoDB client connected to test (authenticated)\n",
			},
			{
				slog.LevelWarn,
				"[Bot 1] Lost QQ gateway: reset",
				logGreen + "[2026-11-27 01:20:30.100]" + logReset + " " +
					logYellow + "[moemoe]" + logReset + " " +
					logYellow + logBold + "[WARN]" + logReset + " " +
					logGreen + "[Bot 1]" + logReset + " Lost QQ gateway: reset\n",
			},
			{
				slog.LevelError,
				"[Bot 1] Message 12345678 handler failed: boom",
				logGreen + "[2026-11-27 01:20:30.100]" + logReset + " " +
					logYellow + "[moemoe]" + logReset + " " +
					logRed + logBold + "[ERROR]" + logReset + " " +
					logGreen + "[Bot 1]" + logReset + " Message 12345678 handler failed: boom\n",
			},
		} {
			buf.Reset()
			r := slog.NewRecord(ts, tc.level, tc.msg, 0)
			if err := h.Handle(context.Background(), r); err != nil {
				t.Fatal(err)
			}
			if got := buf.String(); got != tc.want {
				t.Fatalf("level=%s\ngot:  %q\nwant: %q", tc.level, got, tc.want)
			}
		}
	})

	t.Run("plain buffer has no ansi escape codes", func(t *testing.T) {
		var buf bytes.Buffer
		h := NewLogHandler(&buf, nil)
		r := slog.NewRecord(ts, slog.LevelInfo, "[Seasun] Seasun server listening on http://127.0.0.1:8000/ws", 0)
		if err := h.Handle(context.Background(), r); err != nil {
			t.Fatal(err)
		}
		got := buf.String()
		if strings.Contains(got, "\x1b[") {
			t.Fatalf("非终端输出不应含 ANSI 转义码: %q", got)
		}
		want := "[2026-11-27 01:20:30.100] [moemoe] [INFO] [Seasun] Seasun server listening on http://127.0.0.1:8000/ws\n"
		if got != want {
			t.Fatalf("got %q; want %q", got, want)
		}
	})
}
