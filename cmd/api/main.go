package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/gofiber/fiber/v3"

	"go-foundry/internal/adapters/bootstrap"
	"go-foundry/internal/platform/logging"
	"go-foundry/internal/shared/configs"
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
	app.Hooks().OnListen(func(data fiber.ListenData) error {
		appLogger.Info("HTTP server listening", "address", net.JoinHostPort(data.Host, data.Port))
		return nil
	})
	app.Hooks().OnPostShutdown(func(err error) error {
		if err != nil {
			appLogger.Error("HTTP shutdown failed", "error", err)
		} else {
			appLogger.Info("HTTP server shut down")
		}
		return nil
	})

	stop, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer cancel()
	if err := listenAPI(app, cfg.HTTP.Addr, stop); err != nil && !errors.Is(err, context.Canceled) {
		slog.Error("HTTP server stopped", "error", err)
		return 1
	}
	return 0
}

func listenAPI(app *fiber.App, addr string, stop context.Context) error {
	listenErr := app.Listen(addr, fiber.ListenConfig{
		DisableStartupMessage: true,
		GracefulContext:       stop,
		ShutdownTimeout:       10 * time.Second,
	})
	if listenErr == nil || errors.Is(listenErr, context.Canceled) {
		return listenErr
	}

	// Fiber does not run shutdown hooks when binding the listener fails. Shut
	// down explicitly so the API runtime releases its event bus and DB pool.
	shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(stop), 10*time.Second)
	defer cancel()
	return errors.Join(listenErr, app.ShutdownWithContext(shutdownCtx))
}
