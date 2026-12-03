package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"golang-hexagonal-base/internal/adapters/bootstrap"
	"golang-hexagonal-base/internal/platform/logging"
	"golang-hexagonal-base/internal/shared/configs"
)

func main() {
	os.Exit(run())
}

// run returns the exit code so deferred cleanup, including the final Loki
// flush, runs before the process exits.
func run() int {
	cfg, err := configs.Load()
	if err != nil {
		slog.Error("configuration failed", "error", err)
		return 1
	}

	logger, err := logging.New(context.Background(), cfg.Log, logging.Options{})
	if err != nil {
		slog.Error("logger setup failed", "error", err)
		return 1
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := logger.Close(ctx); err != nil {
			fmt.Fprintln(os.Stderr, "logger close:", err)
		}
	}()
	// Remaining package-level slog calls also write through zap.
	appLogger := logger.Slog()
	slog.SetDefault(appLogger)

	app, err := bootstrap.BuildAPI(context.Background(), cfg, appLogger)
	if err != nil {
		slog.Error("API bootstrap failed", "error", err)
		return 1
	}
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	defer signal.Stop(stop)
	go func() {
		<-stop
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := app.ShutdownWithContext(ctx); err != nil {
			slog.Error("HTTP shutdown failed", "error", err)
		}
	}()
	if err := app.Listen(cfg.HTTP.Addr); err != nil && !errors.Is(err, context.Canceled) {
		slog.Error("HTTP server stopped", "error", err)
		return 1
	}
	return 0
}
