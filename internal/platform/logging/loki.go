package logging

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"go.uber.org/zap/zapcore"

	"golang-hexagonal-base/internal/shared/configs"
)

const (
	pushAttempts   = 3
	retryBaseDelay = 250 * time.Millisecond
	maxErrorBody   = 512
)

// lokiCore encodes entries as JSON lines and hands them to the sink. Writes
// never block on the network: a full queue drops the entry and counts it.
type lokiCore struct {
	zapcore.LevelEnabler
	enc  zapcore.Encoder
	sink *lokiSink
}

func (c *lokiCore) With(fields []zapcore.Field) zapcore.Core {
	enc := c.enc.Clone()
	for i := range fields {
		fields[i].AddTo(enc)
	}
	return &lokiCore{LevelEnabler: c.LevelEnabler, enc: enc, sink: c.sink}
}

func (c *lokiCore) Check(entry zapcore.Entry, checked *zapcore.CheckedEntry) *zapcore.CheckedEntry {
	if c.Enabled(entry.Level) {
		return checked.AddCore(entry, c)
	}
	return checked
}

func (c *lokiCore) Write(entry zapcore.Entry, fields []zapcore.Field) error {
	buf, err := c.enc.EncodeEntry(entry, fields)
	if err != nil {
		return err
	}
	line := strings.TrimSuffix(buf.String(), "\n")
	buf.Free()
	c.sink.enqueue(lokiEntry{at: entry.Time, level: entry.Level.String(), line: line})
	return nil
}

// Sync is a no-op; Logger.Close flushes the sink.
func (c *lokiCore) Sync() error { return nil }

type lokiEntry struct {
	at    time.Time
	level string
	line  string
}

// lokiSink batches entries on one worker goroutine and pushes them to the
// Loki push API. The worker is owned by the sink and stopped by close.
type lokiSink struct {
	client   *http.Client
	url      string
	tenantID string
	username string
	password string
	labels   map[string]string
	batch    int
	interval time.Duration
	timeout  time.Duration
	errOut   zapcore.WriteSyncer

	queue   chan lokiEntry
	stop    chan struct{}
	done    chan struct{}
	cancel  context.CancelFunc
	closed  atomic.Bool
	once    sync.Once
	dropped atomic.Uint64
}

func newLokiSink(ctx context.Context, cfg configs.Loki, client *http.Client, errOut zapcore.WriteSyncer) *lokiSink {
	workerCtx, cancel := context.WithCancel(ctx)
	s := &lokiSink{
		client:   client,
		url:      strings.TrimSuffix(cfg.URL, "/") + "/loki/api/v1/push",
		tenantID: cfg.TenantID,
		username: cfg.Username,
		password: cfg.Password,
		labels:   maps.Clone(cfg.Labels),
		batch:    cfg.BatchSize,
		interval: cfg.FlushInterval,
		timeout:  cfg.Timeout,
		errOut:   errOut,
		queue:    make(chan lokiEntry, cfg.QueueSize),
		stop:     make(chan struct{}),
		done:     make(chan struct{}),
		cancel:   cancel,
	}
	go s.run(workerCtx)
	return s
}

func (s *lokiSink) enqueue(e lokiEntry) {
	if s.closed.Load() {
		s.dropped.Add(1)
		return
	}
	select {
	case s.queue <- e:
	default:
		s.dropped.Add(1)
	}
}

// close stops accepting entries, flushes what is queued, and waits for the
// worker. If ctx ends first, the in-flight push is canceled.
func (s *lokiSink) close(ctx context.Context) error {
	s.once.Do(func() {
		s.closed.Store(true)
		close(s.stop)
	})
	var err error
	select {
	case <-s.done:
	case <-ctx.Done():
		s.cancel()
		<-s.done
		err = fmt.Errorf("flush Loki logs: %w", ctx.Err())
	}
	s.cancel()
	if n := s.dropped.Load(); n > 0 {
		err = errors.Join(err, fmt.Errorf("dropped %d Loki log entries", n))
	}
	return err
}

func (s *lokiSink) run(ctx context.Context) {
	defer close(s.done)
	defer func() {
		if r := recover(); r != nil {
			s.reportf("loki log worker panicked: %v", r)
		}
	}()

	ticker := time.NewTicker(s.interval)
	defer ticker.Stop()
	pending := make([]lokiEntry, 0, s.batch)
	flush := func() {
		if len(pending) == 0 {
			return
		}
		if err := s.push(ctx, pending); err != nil {
			s.dropped.Add(uint64(len(pending)))
			s.reportf("loki push failed, %d entries dropped: %v", len(pending), err)
		}
		pending = pending[:0]
	}

	for {
		select {
		case e := <-s.queue:
			pending = append(pending, e)
			if len(pending) >= s.batch {
				flush()
			}
		case <-ticker.C:
			flush()
		case <-s.stop:
			for {
				select {
				case e := <-s.queue:
					pending = append(pending, e)
					if len(pending) >= s.batch {
						flush()
					}
				default:
					flush()
					return
				}
			}
		case <-ctx.Done():
			return
		}
	}
}

type pushRequest struct {
	Streams []pushStream `json:"streams"`
}

type pushStream struct {
	Stream map[string]string `json:"stream"`
	Values [][2]string       `json:"values"`
}

// encode groups entries into one stream per level, keeping their order.
func (s *lokiSink) encode(entries []lokiEntry) ([]byte, error) {
	var streams []pushStream
	index := map[string]int{}
	for _, e := range entries {
		i, ok := index[e.level]
		if !ok {
			labels := maps.Clone(s.labels)
			if labels == nil {
				labels = map[string]string{}
			}
			labels["level"] = e.level
			i = len(streams)
			index[e.level] = i
			streams = append(streams, pushStream{Stream: labels})
		}
		streams[i].Values = append(streams[i].Values, [2]string{strconv.FormatInt(e.at.UnixNano(), 10), e.line})
	}
	return json.Marshal(pushRequest{Streams: streams})
}

func (s *lokiSink) push(ctx context.Context, entries []lokiEntry) error {
	body, err := s.encode(entries)
	if err != nil {
		return fmt.Errorf("encode push request: %w", err)
	}
	var lastErr error
	for attempt := range pushAttempts {
		if attempt > 0 {
			timer := time.NewTimer(retryBaseDelay << (attempt - 1))
			select {
			case <-ctx.Done():
				timer.Stop()
				return errors.Join(lastErr, ctx.Err())
			case <-timer.C:
			}
		}
		retry, err := s.send(ctx, body)
		if err == nil {
			return nil
		}
		lastErr = err
		if !retry {
			return err
		}
	}
	return lastErr
}

// send posts one batch and reports whether a failure is worth retrying.
func (s *lokiSink) send(ctx context.Context, body []byte) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.url, bytes.NewReader(body))
	if err != nil {
		return false, err
	}
	req.Header.Set("Content-Type", "application/json")
	if s.tenantID != "" {
		req.Header.Set("X-Scope-OrgID", s.tenantID)
	}
	if s.username != "" {
		req.SetBasicAuth(s.username, s.password)
	}
	res, err := s.client.Do(req)
	if err != nil {
		return ctx.Err() == nil, err
	}
	defer res.Body.Close()
	snippet, _ := io.ReadAll(io.LimitReader(res.Body, maxErrorBody))
	_, _ = io.Copy(io.Discard, res.Body)
	if res.StatusCode >= 200 && res.StatusCode < 300 {
		return false, nil
	}
	retry := res.StatusCode == http.StatusTooManyRequests || res.StatusCode >= 500
	return retry, fmt.Errorf("loki responded %d: %s", res.StatusCode, strings.TrimSpace(string(snippet)))
}

// reportf writes sink failures to stderr directly so they never loop back
// into the logger.
func (s *lokiSink) reportf(format string, args ...any) {
	_, _ = fmt.Fprintf(s.errOut, time.Now().UTC().Format(time.RFC3339)+" "+format+"\n", args...)
}
