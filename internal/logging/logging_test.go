package logging_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/shod/memortex/internal/logging"
)

// @created-by T011
// @spec FR-023
func TestParseLevel(t *testing.T) {
	cases := map[string]slog.Level{
		"debug": slog.LevelDebug, "INFO": slog.LevelInfo,
		"Warn": slog.LevelWarn, "error": slog.LevelError,
	}
	for in, want := range cases {
		got, err := logging.ParseLevel(in)
		if err != nil || got != want {
			t.Errorf("ParseLevel(%q) = %v, %v; want %v", in, got, err, want)
		}
	}
}

// @created-by T011
// @spec FR-023
func TestParseLevelRejectsUnknown(t *testing.T) {
	for _, in := range []string{"", "trace", "warning", "42"} {
		if _, err := logging.ParseLevel(in); err == nil {
			t.Errorf("ParseLevel(%q) returned no error", in)
		}
	}
}

// @created-by T011
// @spec FR-023
func TestTeeWritesToAllHandlers(t *testing.T) {
	var a, b bytes.Buffer
	l := slog.New(logging.Tee(
		slog.NewJSONHandler(&a, logging.HandlerOptions(slog.LevelDebug)),
		slog.NewTextHandler(&b, logging.HandlerOptions(slog.LevelDebug)),
	))
	l.With("path", "/p").WithGroup("g").Info("hello", "token", "fake-value", "count", 1)
	for name, out := range map[string]string{"json": a.String(), "text": b.String()} {
		if !strings.Contains(out, "hello") || !strings.Contains(out, "/p") {
			t.Errorf("%s output misses the record: %s", name, out)
		}
		if strings.Contains(out, "fake-value") || !strings.Contains(out, "[REDACTED]") {
			t.Errorf("%s output not guarded: %s", name, out)
		}
	}
}

// @created-by T011
// @spec FR-023
func TestTeeRespectsChildLevels(t *testing.T) {
	var low, high bytes.Buffer
	h := logging.Tee(
		slog.NewJSONHandler(&low, &slog.HandlerOptions{Level: slog.LevelDebug}),
		slog.NewJSONHandler(&high, &slog.HandlerOptions{Level: slog.LevelError}),
	)
	if !h.Enabled(context.Background(), slog.LevelDebug) {
		t.Fatal("Tee must be enabled when any child is enabled")
	}
	slog.New(h).Info("only-low")
	if !strings.Contains(low.String(), "only-low") || high.Len() != 0 {
		t.Fatalf("level routing wrong: low=%q high=%q", low.String(), high.String())
	}
	off := logging.Tee(slog.NewJSONHandler(&high, &slog.HandlerOptions{Level: slog.LevelError}))
	if off.Enabled(context.Background(), slog.LevelInfo) {
		t.Fatal("Tee must be disabled when no child is enabled")
	}
}

// failHandler is a handler whose Handle always fails.
//
// @created-by T011
type failHandler struct{ err error }

func (failHandler) Enabled(context.Context, slog.Level) bool    { return true }
func (f failHandler) Handle(context.Context, slog.Record) error { return f.err }
func (f failHandler) WithAttrs([]slog.Attr) slog.Handler        { return f }
func (f failHandler) WithGroup(string) slog.Handler             { return f }

// @created-by T011
// @spec FR-023
func TestTeeJoinsErrorsAndKeepsGoing(t *testing.T) {
	var buf bytes.Buffer
	e1, e2 := errors.New("first"), errors.New("second")
	h := logging.Tee(failHandler{e1}, slog.NewJSONHandler(&buf, nil), failHandler{e2})
	rec := slog.NewRecord(time.Now(), slog.LevelInfo, "msg", 0)
	err := h.Handle(context.Background(), rec)
	if !errors.Is(err, e1) || !errors.Is(err, e2) {
		t.Fatalf("want both errors joined, got %v", err)
	}
	if !strings.Contains(buf.String(), "msg") {
		t.Fatal("healthy handler must still receive the record")
	}
}
