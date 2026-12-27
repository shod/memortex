package logging_test

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"strings"
	"testing"

	"github.com/shod/memortex/internal/logging"
)

// decode parses every JSON line the logger wrote.
func decode(t *testing.T, buf *bytes.Buffer) []map[string]any {
	t.Helper()
	var records []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(buf.String()), "\n") {
		if line == "" {
			continue
		}
		var rec map[string]any
		if err := json.Unmarshal([]byte(line), &rec); err != nil {
			t.Fatalf("log line is not JSON: %q: %v", line, err)
		}
		records = append(records, rec)
	}
	return records
}

// one logs through fn and returns the single record.
func one(t *testing.T, fn func(l *slog.Logger)) map[string]any {
	t.Helper()
	var buf bytes.Buffer
	fn(logging.New(&buf, slog.LevelDebug))
	records := decode(t, &buf)
	if len(records) != 1 {
		t.Fatalf("want 1 record, got %d: %s", len(records), buf.String())
	}
	return records[0]
}

func group(t *testing.T, rec map[string]any, name string) map[string]any {
	t.Helper()
	g, ok := rec[name].(map[string]any)
	if !ok {
		t.Fatalf("group %q missing or not an object in %v", name, rec)
	}
	return g
}

func TestNewWritesJSON(t *testing.T) {
	rec := one(t, func(l *slog.Logger) { l.Info("hello", "count", 3) })
	if rec["msg"] != "hello" || rec["level"] != "INFO" || rec["count"] != float64(3) {
		t.Fatalf("unexpected record: %v", rec)
	}
}

func TestSensitiveKeysAreRedacted(t *testing.T) {
	keys := []string{
		"text", "content", "prompt", "query", "summary", "token",
		"api_key", "password", "secret", "authorization",
	}
	for _, key := range keys {
		t.Run(key, func(t *testing.T) {
			rec := one(t, func(l *slog.Logger) { l.Info("m", key, "fake-value") })
			if rec[key] != "[REDACTED]" {
				t.Fatalf("%s = %v, want [REDACTED]", key, rec[key])
			}
		})
	}
}

func TestSensitiveKeysAreCaseInsensitive(t *testing.T) {
	for _, key := range []string{"Token", "API_KEY", "Authorization", "PassWord", "TEXT"} {
		t.Run(key, func(t *testing.T) {
			rec := one(t, func(l *slog.Logger) { l.Info("m", key, "fake-value") })
			if rec[key] != "[REDACTED]" {
				t.Fatalf("%s = %v, want [REDACTED]", key, rec[key])
			}
		})
	}
}

func TestNonSensitiveKeysAreKept(t *testing.T) {
	rec := one(t, func(l *slog.Logger) { l.Info("m", "count", 7, "path", "/tmp/brain") })
	if rec["count"] != float64(7) || rec["path"] != "/tmp/brain" {
		t.Fatalf("non-sensitive attributes changed: %v", rec)
	}
}

func TestSensitiveKeyInsideGroupAttr(t *testing.T) {
	rec := one(t, func(l *slog.Logger) {
		l.Info("m", slog.Group("req", slog.String("Prompt", "fake-value"), slog.Int("count", 2)))
	})
	g := group(t, rec, "req")
	if g["Prompt"] != "[REDACTED]" || g["count"] != float64(2) {
		t.Fatalf("group not redacted correctly: %v", g)
	}
}

func TestSensitiveKeyInWithAttrs(t *testing.T) {
	rec := one(t, func(l *slog.Logger) {
		l.With("token", "fake-value", "path", "/p").Info("m")
	})
	if rec["token"] != "[REDACTED]" || rec["path"] != "/p" {
		t.Fatalf("With attributes not redacted correctly: %v", rec)
	}
}

func TestSensitiveKeyInWithGroup(t *testing.T) {
	rec := one(t, func(l *slog.Logger) {
		l.WithGroup("g").Info("m", "summary", "fake-value", "count", 1)
	})
	g := group(t, rec, "g")
	if g["summary"] != "[REDACTED]" || g["count"] != float64(1) {
		t.Fatalf("WithGroup attributes not redacted correctly: %v", g)
	}
}

// A group whose name is on the deny list hides every leaf inside it.
func TestDeniedGroupNameIsRedacted(t *testing.T) {
	tests := []struct {
		name  string
		group string
		log   func(l *slog.Logger)
	}{
		{"slog.Group", "secret", func(l *slog.Logger) {
			l.Info("m", slog.Group("secret", "value", "x"))
		}},
		{"WithGroup", "token", func(l *slog.Logger) {
			l.WithGroup("token").Info("m", "v", "x")
		}},
		{"upper case group", "Token", func(l *slog.Logger) {
			l.WithGroup("Token").Info("m", "v", "x")
		}},
		{"denied outer group", "secret", func(l *slog.Logger) {
			l.WithGroup("secret").Info("m", slog.Group("inner", "v", "x"))
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var buf bytes.Buffer
			tt.log(logging.New(&buf, slog.LevelDebug))
			if strings.Contains(buf.String(), `"x"`) {
				t.Fatalf("value of a denied group leaked: %s", buf.String())
			}
			rec := decode(t, &buf)
			if len(rec) != 1 {
				t.Fatalf("want 1 record, got %d", len(rec))
			}
			if _, ok := rec[0][tt.group]; !ok {
				t.Fatalf("group %q missing in %v", tt.group, rec[0])
			}
		})
	}
}

func TestSensitiveKeyInNestedGroups(t *testing.T) {
	rec := one(t, func(l *slog.Logger) {
		l.WithGroup("a").With(slog.Group("b", slog.String("content", "fake-value"))).Info("m")
	})
	b := group(t, group(t, rec, "a"), "b")
	if b["content"] != "[REDACTED]" {
		t.Fatalf("nested group not redacted: %v", b)
	}
}

func TestSecretIsMasked(t *testing.T) {
	rec := one(t, func(l *slog.Logger) { l.Info("m", "name", logging.Secret("abc")) })
	if rec["name"] != "***" {
		t.Fatalf("Secret under non-sensitive key = %v, want ***", rec["name"])
	}
}

func TestSecretInsideGroup(t *testing.T) {
	rec := one(t, func(l *slog.Logger) {
		l.Info("m", slog.Group("cfg", slog.Any("llm", logging.Secret("abc"))))
	})
	if g := group(t, rec, "cfg"); g["llm"] != "***" {
		t.Fatalf("Secret inside group = %v, want ***", g["llm"])
	}
}

func TestSecretNeverLeaksRawValue(t *testing.T) {
	var buf bytes.Buffer
	l := logging.New(&buf, slog.LevelDebug)
	l.Info("m", "name", logging.Secret("abc"))
	if strings.Contains(buf.String(), `"abc"`) {
		t.Fatalf("raw secret in output: %s", buf.String())
	}
}

func TestLevelDropsLowerRecords(t *testing.T) {
	var buf bytes.Buffer
	l := logging.New(&buf, slog.LevelWarn)
	l.Debug("d")
	l.Info("i")
	l.Warn("w")
	l.Error("e")
	records := decode(t, &buf)
	if len(records) != 2 || records[0]["msg"] != "w" || records[1]["msg"] != "e" {
		t.Fatalf("want only warn and error records, got %v", records)
	}
}
