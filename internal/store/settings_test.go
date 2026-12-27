package store

import (
	"bytes"
	"errors"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"
)

// openSettingsStore opens a fresh ReadWrite store whose warnings go to the returned buffer.
//
// @created-by T029
func openSettingsStore(t *testing.T) (*Store, *bytes.Buffer) {
	t.Helper()
	var buf bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
	s, err := Open(t.Context(), filepath.Join(t.TempDir(), "brain.sqlite"), ReadWrite, WithLogger(logger))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s, &buf
}

// TestGetSettingSeededAndMissing checks a seeded key is found and an unknown key is not.
//
// @created-by T029
// @spec FR-018, FR-019
func TestGetSettingSeededAndMissing(t *testing.T) {
	s, _ := openSettingsStore(t)

	v, ok, err := s.GetSetting(t.Context(), "search.top_k")
	if err != nil {
		t.Fatalf("GetSetting seeded: %v", err)
	}
	if !ok || v != "8" {
		t.Errorf("seeded search.top_k = %q, %v; want %q, true", v, ok, "8")
	}

	v, ok, err = s.GetSetting(t.Context(), "no.such.key")
	if err != nil {
		t.Fatalf("GetSetting missing: %v", err)
	}
	if ok || v != "" {
		t.Errorf("missing key = %q, %v; want empty, false", v, ok)
	}
}

// TestSetSettingInsertsAndReplaces checks SetSetting creates a key and overwrites it.
//
// @created-by T029
// @spec FR-018, FR-019
func TestSetSettingInsertsAndReplaces(t *testing.T) {
	ctx := t.Context()
	s, _ := openSettingsStore(t)

	if err := s.SetSetting(ctx, "custom.key", "one"); err != nil {
		t.Fatalf("SetSetting insert: %v", err)
	}
	if err := s.SetSetting(ctx, "custom.key", "two"); err != nil {
		t.Fatalf("SetSetting replace: %v", err)
	}
	v, ok, err := s.GetSetting(ctx, "custom.key")
	if err != nil {
		t.Fatalf("GetSetting: %v", err)
	}
	if !ok || v != "two" {
		t.Errorf("custom.key = %q, %v; want %q, true", v, ok, "two")
	}
}

// TestSettingIntValid checks an in-range value is returned without a warning.
//
// @created-by T029
// @spec FR-018, FR-019
func TestSettingIntValid(t *testing.T) {
	ctx := t.Context()
	s, buf := openSettingsStore(t)

	if err := s.SetSetting(ctx, "search.top_k", "20"); err != nil {
		t.Fatalf("SetSetting: %v", err)
	}
	if got := s.SettingInt(ctx, "search.top_k", 8, 1, 50); got != 20 {
		t.Errorf("SettingInt = %d, want 20", got)
	}
	if buf.Len() != 0 {
		t.Errorf("unexpected log output: %s", buf.String())
	}
}

// TestSettingIntFallsBack checks the default and a warning for bad values.
//
// @created-by T029
// @spec FR-018, FR-019
func TestSettingIntFallsBack(t *testing.T) {
	cases := []struct {
		name     string
		key      string
		value    string // empty with set=false means the key is missing
		set      bool
		def      int
		lo, hi   int
		wantWarn string
	}{
		{"missing", "search.unset", "", false, 8, 1, 50, "search.unset"},
		{"non-numeric", "search.top_k", "many", true, 8, 1, 50, "search.top_k"},
		{"empty", "search.top_k", "", true, 8, 1, 50, "search.top_k"},
		{"below half-life range", "search.half_life_days", "0", true, 120, 1, 3650, "search.half_life_days"},
		{"above half-life range", "search.half_life_days", "3651", true, 120, 1, 3650, "search.half_life_days"},
		{"below top_k range", "search.top_k", "0", true, 8, 1, 50, "search.top_k"},
		{"above top_k range", "search.top_k", "51", true, 8, 1, 50, "search.top_k"},
		{"below candidates range", "search.candidates", "-5", true, 50, 1, 500, "search.candidates"},
		{"above candidates range", "search.candidates", "501", true, 50, 1, 500, "search.candidates"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			s, buf := openSettingsStore(t)
			if tc.set {
				if err := s.SetSetting(ctx, tc.key, tc.value); err != nil {
					t.Fatalf("SetSetting: %v", err)
				}
			}
			if got := s.SettingInt(ctx, tc.key, tc.def, tc.lo, tc.hi); got != tc.def {
				t.Errorf("SettingInt = %d, want default %d", got, tc.def)
			}
			out := buf.String()
			if !strings.Contains(out, "level=WARN") || !strings.Contains(out, tc.wantWarn) {
				t.Errorf("want a WARN log naming %q, got: %q", tc.wantWarn, out)
			}
		})
	}
}

// TestSettingIntBounds checks that the range limits are inclusive.
//
// @created-by T029
// @spec FR-018, FR-019
func TestSettingIntBounds(t *testing.T) {
	ctx := t.Context()
	s, buf := openSettingsStore(t)

	for _, v := range []struct {
		value string
		want  int
	}{{"1", 1}, {"50", 50}} {
		if err := s.SetSetting(ctx, "search.top_k", v.value); err != nil {
			t.Fatalf("SetSetting: %v", err)
		}
		if got := s.SettingInt(ctx, "search.top_k", 8, 1, 50); got != v.want {
			t.Errorf("SettingInt(%s) = %d, want %d", v.value, got, v.want)
		}
	}
	if buf.Len() != 0 {
		t.Errorf("unexpected log output: %s", buf.String())
	}
}

// TestSetSettingsWritesAllPairs checks that new keys are inserted and existing keys replaced.
//
// @created-by T047
// @spec FR-018, FR-019
func TestSetSettingsWritesAllPairs(t *testing.T) {
	ctx := t.Context()
	s, _ := openSettingsStore(t)

	want := map[string]string{
		"search.top_k": "20",    // seeded key: replaced
		"llm.model":    "opus",  // seeded key: replaced
		"custom.key":   "fresh", // new key: inserted
	}
	if err := s.SetSettings(ctx, want); err != nil {
		t.Fatalf("SetSettings: %v", err)
	}
	for k, v := range want {
		got, ok, err := s.GetSetting(ctx, k)
		if err != nil {
			t.Fatalf("GetSetting %q: %v", k, err)
		}
		if !ok || got != v {
			t.Errorf("%s = %q, %v; want %q, true", k, got, ok, v)
		}
	}
}

// TestSetSettingsEmptyMapIsNoop checks that nil and empty maps succeed and change nothing.
//
// @created-by T047
// @spec FR-018, FR-019
func TestSetSettingsEmptyMapIsNoop(t *testing.T) {
	ctx := t.Context()
	s, _ := openSettingsStore(t)

	for name, kv := range map[string]map[string]string{"nil": nil, "empty": {}} {
		if err := s.SetSettings(ctx, kv); err != nil {
			t.Errorf("SetSettings(%s) = %v, want nil", name, err)
		}
	}
	if v, ok, err := s.GetSetting(ctx, "search.top_k"); err != nil || !ok || v != "8" {
		t.Errorf("search.top_k = %q, %v, %v; want %q, true, nil", v, ok, err, "8")
	}
}

// TestSetSettingsRollsBackOnFailure forces one write to fail with a test-only trigger and
// checks that no other pair of the same call stays in the database. The map order is random,
// so the call repeats to cover both "bad key first" and "bad key last".
//
// @created-by T047
// @spec FR-018, FR-019
func TestSetSettingsRollsBackOnFailure(t *testing.T) {
	ctx := t.Context()
	s, _ := openSettingsStore(t)

	if _, err := s.db.ExecContext(ctx, `
		CREATE TRIGGER test_reject_bad_key BEFORE INSERT ON settings
		WHEN NEW.key = 'bad.key'
		BEGIN SELECT RAISE(ABORT, 'rejected by test trigger'); END`); err != nil {
		t.Fatalf("create trigger: %v", err)
	}

	for i := range 20 {
		err := s.SetSettings(ctx, map[string]string{
			"search.top_k":    "30",  // existing key: update must be rolled back
			"llm.model":       "x",   // existing key: update must be rolled back
			"custom.good.one": "one", // new key: insert must be rolled back
			"custom.good.two": "two",
			"bad.key":         "boom", // fails
		})
		if err == nil {
			t.Fatalf("run %d: SetSettings = nil, want an error", i)
		}
		if errors.Is(err, ErrReadOnly) {
			t.Fatalf("run %d: err = %v, want a write error, not ErrReadOnly", i, err)
		}

		for k, want := range map[string]string{"search.top_k": "8", "llm.model": "haiku"} {
			if got, ok, gerr := s.GetSetting(ctx, k); gerr != nil || !ok || got != want {
				t.Fatalf("run %d: %s = %q, %v, %v; want unchanged %q", i, k, got, ok, gerr, want)
			}
		}
		for _, k := range []string{"custom.good.one", "custom.good.two", "bad.key"} {
			if got, ok, gerr := s.GetSetting(ctx, k); gerr != nil || ok {
				t.Fatalf("run %d: %s = %q, %v, %v; want absent", i, k, got, ok, gerr)
			}
		}
	}
}

// TestSetSettingsReadOnly checks that a ReadOnly store refuses the write and stores nothing.
//
// @created-by T047
// @spec FR-018, FR-019
func TestSetSettingsReadOnly(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "brain.sqlite")
	rw, err := Open(ctx, path, ReadWrite, testInstance())
	if err != nil {
		t.Fatalf("Open ReadWrite: %v", err)
	}
	if err := rw.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	ro, err := Open(ctx, path, ReadOnly)
	if err != nil {
		t.Fatalf("Open ReadOnly: %v", err)
	}
	t.Cleanup(func() { _ = ro.Close() })

	err = ro.SetSettings(ctx, map[string]string{"search.top_k": "30"})
	if !errors.Is(err, ErrReadOnly) {
		t.Errorf("SetSettings err = %v, want ErrReadOnly", err)
	}
	if v, ok, gerr := ro.GetSetting(ctx, "search.top_k"); gerr != nil || !ok || v != "8" {
		t.Errorf("search.top_k = %q, %v, %v; want unchanged %q", v, ok, gerr, "8")
	}
}
