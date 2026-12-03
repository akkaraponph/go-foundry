// Package logging builds the application's zap logger, writes to standard
// output, and optionally pushes entries to Grafana Loki. Slog returns a
// log/slog front end over the same cores, so code that logs through slog
// reaches every sink without importing zap.
package logging

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"os"

	"go.uber.org/zap"
	"go.uber.org/zap/exp/zapslog"
	"go.uber.org/zap/zapcore"

	"golang-hexagonal-base/internal/shared/configs"
)

// Logger owns the zap logger and the Loki sink's background worker.
type Logger struct {
	zap  *zap.Logger
	core zapcore.Core
	loki *lokiSink
}

// Options overrides the process defaults; the zero value uses stdout,
// stderr, and http.DefaultClient's transport.
type Options struct {
	Stdout     zapcore.WriteSyncer
	Stderr     zapcore.WriteSyncer
	HTTPClient *http.Client
}

// New builds the logger. ctx bounds the Loki worker's lifetime: canceling it
// stops pushes immediately. Call Close to flush pending entries on shutdown.
func New(ctx context.Context, cfg configs.Log, opts Options) (*Logger, error) {
	level, err := zapcore.ParseLevel(cfg.Level)
	if err != nil {
		return nil, fmt.Errorf("parse log level: %w", err)
	}
	if opts.Stdout == nil {
		opts.Stdout = zapcore.Lock(os.Stdout)
	}
	if opts.Stderr == nil {
		opts.Stderr = zapcore.Lock(os.Stderr)
	}

	encoderConfig := zap.NewProductionEncoderConfig()
	encoderConfig.EncodeTime = zapcore.RFC3339NanoTimeEncoder
	var stdoutEncoder zapcore.Encoder
	if cfg.Format == "console" {
		consoleConfig := encoderConfig
		consoleConfig.EncodeLevel = zapcore.CapitalLevelEncoder
		stdoutEncoder = zapcore.NewConsoleEncoder(consoleConfig)
	} else {
		stdoutEncoder = zapcore.NewJSONEncoder(encoderConfig)
	}
	cores := []zapcore.Core{zapcore.NewCore(stdoutEncoder, opts.Stdout, level)}

	l := &Logger{}
	if cfg.Loki.Enabled {
		client := opts.HTTPClient
		if client == nil {
			client = &http.Client{}
		}
		l.loki = newLokiSink(ctx, cfg.Loki, client, opts.Stderr)
		cores = append(cores, &lokiCore{
			LevelEnabler: level,
			enc:          zapcore.NewJSONEncoder(encoderConfig),
			sink:         l.loki,
		})
	}
	l.core = zapcore.NewTee(cores...)
	l.core = l.core.With(serviceFields(cfg))
	l.zap = zap.New(l.core, zap.AddCaller(), zap.ErrorOutput(opts.Stderr))
	return l, nil
}

func serviceFields(cfg configs.Log) []zapcore.Field {
	var fields []zapcore.Field
	if cfg.Service != "" {
		fields = append(fields, zap.String("service", cfg.Service))
	}
	if cfg.Environment != "" {
		fields = append(fields, zap.String("environment", cfg.Environment))
	}
	return fields
}

// Zap returns the structured zap logger.
func (l *Logger) Zap() *zap.Logger { return l.zap }

// Slog returns a log/slog logger that writes through the same zap cores.
func (l *Logger) Slog() *slog.Logger {
	return slog.New(zapslog.NewHandler(l.core, zapslog.WithCaller(true)))
}

// Close flushes buffered output and stops the Loki worker, waiting until the
// pending batch is pushed or ctx is done.
func (l *Logger) Close(ctx context.Context) error {
	// Syncing a terminal or pipe can fail harmlessly (EINVAL/ENOTTY), so the
	// stdout sync error is ignored.
	_ = l.zap.Sync()
	if l.loki == nil {
		return nil
	}
	return l.loki.close(ctx)
}
