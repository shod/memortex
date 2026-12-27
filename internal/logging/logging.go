package logging

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
)

// redacted replaces the value of an attribute whose key is on the deny list.
//
// @created-by T011
// @spec FR-025
// @spec FR-026
const redacted = "[REDACTED]"

// denyKeys lists the attribute keys (lower case) whose values never reach a log.
//
// @created-by T011
// @spec FR-025
// @spec FR-026
var denyKeys = map[string]struct{}{
	"text":          {},
	"content":       {},
	"prompt":        {},
	"query":         {},
	"summary":       {},
	"token":         {},
	"api_key":       {},
	"password":      {},
	"secret":        {},
	"authorization": {},
}

// ReplaceAttr is the deny-list guard for slog.HandlerOptions.ReplaceAttr. It
// replaces the value of an attribute when its key or any enclosing group name
// is on the deny list, ignoring case. slog calls it for every leaf attribute,
// also inside groups, so nested groups and WithGroup are covered.
//
// @created-by T011
// @spec FR-025
// @spec FR-026
func ReplaceAttr(groups []string, a slog.Attr) slog.Attr {
	if denied(a.Key) {
		return slog.String(a.Key, redacted)
	}
	for _, g := range groups {
		if denied(g) {
			return slog.String(a.Key, redacted)
		}
	}
	return a
}

// denied reports whether name is on the deny list, ignoring case.
//
// @spec FR-025
// @spec FR-026
func denied(name string) bool {
	_, ok := denyKeys[strings.ToLower(name)]
	return ok
}

// HandlerOptions returns handler options with the guard and the given level.
// Use it for every handler of the daemon, for example the JSON file handler
// and the text console handler.
//
// @created-by T011
// @spec FR-025
// @spec FR-026
func HandlerOptions(level slog.Level) *slog.HandlerOptions {
	return &slog.HandlerOptions{Level: level, ReplaceAttr: ReplaceAttr}
}

// New returns a JSON logger that writes to w, drops records below level and
// applies the deny-list guard.
//
// @created-by T010
// @modified-by T011
// @spec FR-025
// @spec FR-026
func New(w io.Writer, level slog.Level) *slog.Logger {
	return slog.New(slog.NewJSONHandler(w, HandlerOptions(level)))
}

// ParseLevel converts debug, info, warn or error (any case) to a slog.Level.
//
// @created-by T011
// @spec FR-023
func ParseLevel(s string) (slog.Level, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "debug":
		return slog.LevelDebug, nil
	case "info":
		return slog.LevelInfo, nil
	case "warn":
		return slog.LevelWarn, nil
	case "error":
		return slog.LevelError, nil
	default:
		return slog.LevelInfo, fmt.Errorf("unknown log level %q: want debug, info, warn or error", s)
	}
}

// tee sends each record to several handlers.
//
// @created-by T011
// @spec FR-023
type tee struct {
	handlers []slog.Handler
}

// Tee returns a handler that fans out every record to all handlers, for
// example the file handler and the console handler.
//
// @created-by T011
// @spec FR-023
func Tee(handlers ...slog.Handler) slog.Handler {
	return &tee{handlers: handlers}
}

// Enabled reports whether any child handler is enabled for level.
//
// @created-by T011
// @spec FR-023
func (t *tee) Enabled(ctx context.Context, level slog.Level) bool {
	for _, h := range t.handlers {
		if h.Enabled(ctx, level) {
			return true
		}
	}
	return false
}

// Handle passes a clone of the record to each enabled child and joins errors.
//
// @created-by T011
// @spec FR-023
func (t *tee) Handle(ctx context.Context, r slog.Record) error {
	var errs []error
	for _, h := range t.handlers {
		if !h.Enabled(ctx, r.Level) {
			continue
		}
		if err := h.Handle(ctx, r.Clone()); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// WithAttrs applies the attributes to every child handler.
//
// @created-by T011
// @spec FR-023
func (t *tee) WithAttrs(attrs []slog.Attr) slog.Handler {
	next := make([]slog.Handler, len(t.handlers))
	for i, h := range t.handlers {
		next[i] = h.WithAttrs(attrs)
	}
	return &tee{handlers: next}
}

// WithGroup opens the group in every child handler.
//
// @created-by T011
// @spec FR-023
func (t *tee) WithGroup(name string) slog.Handler {
	next := make([]slog.Handler, len(t.handlers))
	for i, h := range t.handlers {
		next[i] = h.WithGroup(name)
	}
	return &tee{handlers: next}
}
