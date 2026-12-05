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

	t.Run("replace attr and add source", func(t *testing.T) {
		var buf bytes.Buffer
		h := NewLogHandler(&buf, &slog.HandlerOptions{
			AddSource: true,
			ReplaceAttr: func(groups []string, a slog.Attr) slog.Attr {
				if a.Key == "token" {
					return slog.String("token", "***")
				}
				return a
			},
		})
		logger := slog.New(h).WithGroup("auth")
		logger.Info("connect", "token", "secret-value", "bot", "b1")
		got := buf.String()
		if strings.Contains(got, "secret-value") || !strings.Contains(got, "auth.token=***") {
			t.Fatalf("ReplaceAttr 未生效: %q", got)
		}
		if !strings.Contains(got, "source=") {
			t.Fatalf("AddSource 未生效: %q", got)
		}
		if !strings.Contains(got, "auth.bot=b1") {
			t.Fatalf("分组属性缺失: %q", got)
		}
	})

	t.Run("nil writer falls back to stderr", func(t *testing.T) {
		h := NewLogHandler(nil, nil).(*logHandler)
		if h.w == nil {
			t.Fatal("w 不应为 nil")
		}
	})
}

func TestFormatMessageLog(t *testing.T) {
	id := messageLogID("msg-1")
	cases := []struct {
		name  string
		event *MessageEvent
		want  string
	}{
		{
			name: "group with member nickname and group name",
			event: &MessageEvent{
				Bot: BotInfo{ID: "10203040"},
				Data: MessageData{
					ID:          "msg-1",
					GroupOpenID: "GROUP_1",
					GroupName:   "测试群",
					Content:     "/今天日常",
					Author: MessageAuthor{
						ID:             "USER_A",
						Nickname:       "QQ昵称",
						MemberNickname: "小明",
					},
				},
			},
			want: "[Bot 10203040] Message " + id + " 小明[USER_A]@测试群[GROUP_1]: /今天日常",
		},
		{
			name: "group without group name",
			event: &MessageEvent{
				Bot: BotInfo{ID: "10203040"},
				Data: MessageData{
					ID:          "msg-1",
					GroupOpenID: "GROUP_1",
					Content:     "/今天日常",
					Author: MessageAuthor{
						ID:       "USER_A",
						Nickname: "小明",
					},
				},
			},
			want: "[Bot 10203040] Message " + id + " 小明[USER_A]@[GROUP_1]: /今天日常",
		},
		{
			name: "group without user nickname",
			event: &MessageEvent{
				Bot: BotInfo{ID: "10203040"},
				Data: MessageData{
					ID:          "msg-1",
					GroupOpenID: "GROUP_1",
					GroupName:   "测试群",
					Content:     "你好",
					Author:      MessageAuthor{MemberOpenID: "USER_B"},
				},
			},
			want: "[Bot 10203040] Message " + id + " [USER_B]@测试群[GROUP_1]: 你好",
		},
		{
			name: "group without user nickname or group name",
			event: &MessageEvent{
				Bot: BotInfo{ID: "10203040"},
				Data: MessageData{
					ID:          "msg-1",
					GroupOpenID: "GROUP_1",
					Content:     "你好",
					Author:      MessageAuthor{MemberOpenID: "USER_B"},
				},
			},
			want: "[Bot 10203040] Message " + id + " [USER_B]@[GROUP_1]: 你好",
		},
		{
			name: "group sanitizes newlines in nicknames and group name",
			event: &MessageEvent{
				Bot: BotInfo{ID: "10203040"},
				Data: MessageData{
					ID:          "msg-1",
					GroupOpenID: "GROUP_1",
					GroupName:   "第一行\r\n第二行",
					Content:     "hi",
					Author: MessageAuthor{
						ID:             "USER_A",
						MemberNickname: "名\n称",
					},
				},
			},
			want: "[Bot 10203040] Message " + id + " 名 称[USER_A]@第一行 第二行[GROUP_1]: hi",
		},
		{
			name: "private with nickname",
			event: &MessageEvent{
				Bot: BotInfo{ID: "10203040"},
				Data: MessageData{
					ID:      "msg-1",
					Content: "私聊",
					Author: MessageAuthor{
						UserOpenID:     "USER_C",
						Nickname:       "团长",
						MemberNickname: "群名片",
					},
				},
			},
			want: "[Bot 10203040] Message " + id + " 团长[USER_C]: 私聊",
		},
		{
			name: "private without nickname",
			event: &MessageEvent{
				Bot: BotInfo{ID: "10203040"},
				Data: MessageData{
					ID:      "msg-1",
					Content: "私聊",
					Author:  MessageAuthor{UserOpenID: "USER_D"},
				},
			},
			want: "[Bot 10203040] Message " + id + " [USER_D]: 私聊",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := formatMessageLog(tc.event); got != tc.want {
				t.Fatalf("got  %q\nwant %q", got, tc.want)
			}
		})
	}
}
