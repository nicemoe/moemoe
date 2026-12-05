package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/nicemoe/moemoe"
)

func main() {
	moemoe.SetupLogging(os.Stderr, slog.LevelInfo)

	bot := moemoe.NewServer(os.Getenv("ROBOT_TOKEN"))
	if err := bot.SetCommandMatching([]string{"/", ""}, []string{"萌萌"}); err != nil {
		slog.Error("configure command matching failed", "err", err)
		os.Exit(1)
	}
	if err := bot.SetCommandToMe(false); err != nil {
		slog.Error("configure command to_me failed", "err", err)
		os.Exit(1)
	}

	if err := bot.RegisterCommand(moemoe.Command{
		Name:       "ping",
		Aliases:    []string{"测活"},
		Permission: moemoe.Group,
		Denied:     "仅支持群聊使用",
		Handler: func(ctx context.Context, event *moemoe.MessageEvent, input moemoe.CommandInput) error {
			args, err := moemoe.ParseArgs(input.Raw)
			if err != nil {
				_, sendErr := event.SendText(ctx, "参数格式错误："+err.Error())
				return sendErr
			}
			reply := "pong"
			if rest := args.Rest(0); rest != "" {
				reply = fmt.Sprintf("pong: %s", rest)
			}
			_, err = event.SendText(ctx, reply)
			return err
		},
	}); err != nil {
		slog.Error("register ping command failed", "err", err)
		os.Exit(1)
	}

	if err := bot.OnCommand("ask", func(ctx context.Context, event *moemoe.MessageEvent, _ moemoe.CommandInput) error {
		reply, err := event.PromptText(ctx, "请输入你的名字（30秒内有效）：", "user", 30*time.Second, nil)
		if err != nil {
			if errors.Is(err, context.DeadlineExceeded) {
				_, sendErr := event.SendText(ctx, "已超时取消")
				return sendErr
			}
			return err
		}
		_, err = reply.SendText(ctx, "你好，"+reply.Text())
		return err
	}); err != nil {
		slog.Error("register ask command failed", "err", err)
		os.Exit(1)
	}

	if err := bot.OnUnmatchedMessage(func(ctx context.Context, event *moemoe.MessageEvent) error {
		if !event.ToMe() {
			return nil
		}
		_, err := event.SendText(ctx, "收到："+event.Text())
		return err
	}); err != nil {
		slog.Error("register fallback handler failed", "err", err)
		os.Exit(1)
	}

	addr := os.Getenv("LISTEN_ADDR")
	if addr == "" {
		addr = ":8080"
	}
	mux := http.NewServeMux()
	mux.Handle("/ws", bot)

	srv := &http.Server{
		Addr:              addr,
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	go func() {
		slog.Info("moemoe echo server listening", "addr", srv.Addr)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			slog.Error("http server failed", "err", err)
			stop()
		}
	}()

	<-ctx.Done()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		slog.Error("http server shutdown failed", "err", err)
	}
	if err := bot.Close(); err != nil {
		slog.Error("bot server close failed", "err", err)
	}
}
