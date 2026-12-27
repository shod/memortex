package carder

import (
	"bytes"
	"database/sql"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"
	"time"

	_ "modernc.org/sqlite" // driver, to delete settings rows the store API cannot delete

	"github.com/shod/memortex/internal/queue"
	"github.com/shod/memortex/internal/store"
)

// defaultSettings are the defaults of research R13.
var defaultSettings = Settings{
	Provider:     "claude-cli",
	Model:        "haiku",
	MaxCardChars: 12000,
	Timeout:      300 * time.Second,
	PriceIn:      0.10,
	PriceOut:     0.50,
	Limits:       queue.Limits{Cards: 300, USD: 1.00},
}

// openSettingsStore opens a seeded store and captures the default logger.
// It returns the database path too, for tests that delete rows.
//
// @created-by T014
func openSettingsStore(t *testing.T) (*store.Store, *bytes.Buffer, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "brain.sqlite")
	st, err := store.Open(t.Context(), path, store.ReadWrite,
		store.WithLogger(slog.New(slog.DiscardHandler)))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{
		Level: slog.LevelDebug,
		// Drop the time so a short bad value such as "-1" cannot match a date.
		ReplaceAttr: func(_ []string, a slog.Attr) slog.Attr {
			if a.Key == slog.TimeKey {
				return slog.Attr{}
			}

			return a
		},
	})))
	t.Cleanup(func() { slog.SetDefault(prev) })

	return st, &buf, path
}

func setSetting(t *testing.T, st *store.Store, key, value string) {
	t.Helper()
	if err := st.SetSetting(t.Context(), key, value); err != nil {
		t.Fatalf("SetSetting(%q): %v", key, err)
	}
}

func TestReadSettingsSeededDefaults(t *testing.T) {
	st, buf, _ := openSettingsStore(t)

	got := ReadSettings(t.Context(), st)
	if got != defaultSettings {
		t.Errorf("ReadSettings = %+v, want %+v", got, defaultSettings)
	}
	if buf.Len() != 0 {
		t.Errorf("unexpected log for seeded values: %s", buf.String())
	}
}

func TestReadSettingsMissingKeysUseDefaults(t *testing.T) {
	st, buf, path := openSettingsStore(t)
	keys := []string{
		"llm.provider", "llm.model", "llm.max_card_chars", "llm.timeout_s",
		"llm.price_in_usd_per_mtok", "llm.price_out_usd_per_mtok",
		"budget.daily_cards", "budget.daily_usd",
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("sql.Open: %v", err)
	}
	defer func() { _ = db.Close() }()
	for _, k := range keys {
		if _, err := db.ExecContext(t.Context(), `DELETE FROM settings WHERE key = ?`, k); err != nil {
			t.Fatalf("delete %s: %v", k, err)
		}
	}

	got := ReadSettings(t.Context(), st)
	if got != defaultSettings {
		t.Errorf("ReadSettings = %+v, want %+v", got, defaultSettings)
	}
	for _, k := range keys {
		if n := strings.Count(buf.String(), "key="+k+" "); n != 1 {
			t.Errorf("key %s logged %d times, want 1", k, n)
		}
	}
}

func TestReadSettingsValidValues(t *testing.T) {
	st, buf, _ := openSettingsStore(t)
	setSetting(t, st, "llm.provider", "anthropic-api")
	setSetting(t, st, "llm.model", "claude-sonnet-4-5")
	setSetting(t, st, "llm.max_card_chars", "20000")
	setSetting(t, st, "llm.timeout_s", "60")
	setSetting(t, st, "llm.price_in_usd_per_mtok", "3")
	setSetting(t, st, "llm.price_out_usd_per_mtok", "15.5")
	setSetting(t, st, "budget.daily_cards", "50")
	setSetting(t, st, "budget.daily_usd", "2.25")

	want := Settings{
		Provider:     "anthropic-api",
		Model:        "claude-sonnet-4-5",
		MaxCardChars: 20000,
		Timeout:      60 * time.Second,
		PriceIn:      3,
		PriceOut:     15.5,
		Limits:       queue.Limits{Cards: 50, USD: 2.25},
	}
	if got := ReadSettings(t.Context(), st); got != want {
		t.Errorf("ReadSettings = %+v, want %+v", got, want)
	}
	if buf.Len() != 0 {
		t.Errorf("unexpected log: %s", buf.String())
	}
}

func TestReadSettingsBoundaries(t *testing.T) {
	st, buf, _ := openSettingsStore(t)
	setSetting(t, st, "llm.max_card_chars", "2000")
	setSetting(t, st, "llm.timeout_s", "1800")
	setSetting(t, st, "llm.price_in_usd_per_mtok", "0")
	setSetting(t, st, "llm.price_out_usd_per_mtok", "500")
	setSetting(t, st, "budget.daily_cards", "0")
	setSetting(t, st, "budget.daily_usd", "1000")

	got := ReadSettings(t.Context(), st)
	if got.MaxCardChars != 2000 || got.Timeout != 1800*time.Second ||
		got.PriceIn != 0 || got.PriceOut != 500 ||
		got.Limits.Cards != 0 || got.Limits.USD != 1000 {
		t.Errorf("boundary values not kept: %+v", got)
	}
	if buf.Len() != 0 {
		t.Errorf("unexpected log: %s", buf.String())
	}
}

func TestReadSettingsBadValuesFallBack(t *testing.T) {
	const secret = "sk-ant-SECRET-pasted-by-mistake"
	cases := []struct {
		key   string
		value string
	}{
		{"llm.provider", "openai"},
		{"llm.provider", secret},
		{"llm.model", "   "},
		{"llm.max_card_chars", "1999"},
		{"llm.max_card_chars", "100001"},
		{"llm.max_card_chars", "12k"},
		{"llm.max_card_chars", secret},
		{"llm.timeout_s", "29"},
		{"llm.timeout_s", "1801"},
		{"llm.timeout_s", "5m"},
		{"llm.price_in_usd_per_mtok", "-0.1"},
		{"llm.price_in_usd_per_mtok", "100.01"},
		{"llm.price_in_usd_per_mtok", "1,5"},
		{"llm.price_out_usd_per_mtok", "500.01"},
		{"llm.price_out_usd_per_mtok", "NaN"},
		{"llm.price_out_usd_per_mtok", secret},
		{"budget.daily_cards", "-1"},
		{"budget.daily_cards", "100001"},
		{"budget.daily_cards", "1.5"},
		{"budget.daily_usd", "1000.01"},
		{"budget.daily_usd", "-1"},
		{"budget.daily_usd", "Inf"},
		{"budget.daily_usd", "1e2"},
		{"budget.daily_usd", ""},
		{"budget.daily_usd", secret},
	}
	for _, tc := range cases {
		t.Run(tc.key+"="+tc.value, func(t *testing.T) {
			st, buf, _ := openSettingsStore(t)
			setSetting(t, st, tc.key, tc.value)

			got := ReadSettings(t.Context(), st)
			if got != defaultSettings {
				t.Errorf("ReadSettings = %+v, want defaults %+v", got, defaultSettings)
			}
			out := buf.String()
			if n := strings.Count(out, "key="+tc.key+" "); n != 1 {
				t.Errorf("key %s logged %d times, want 1; log:\n%s", tc.key, n, out)
			}
			if lines := strings.Count(strings.TrimSpace(out), "\n") + 1; lines != 1 {
				t.Errorf("log has %d records, want 1:\n%s", lines, out)
			}
			if !strings.Contains(out, "level=WARN") || !strings.Contains(out, "default=") {
				t.Errorf("log is not a warning with the default: %s", out)
			}
			if strings.TrimSpace(tc.value) != "" && strings.Contains(out, tc.value) {
				t.Errorf("log holds the bad value %q: %s", tc.value, out)
			}
		})
	}
}

func TestReadSettingsOneBadKeyKeepsOthers(t *testing.T) {
	st, _, _ := openSettingsStore(t)
	setSetting(t, st, "llm.timeout_s", "10")
	setSetting(t, st, "llm.model", "sonnet")

	got := ReadSettings(t.Context(), st)
	if got.Timeout != 300*time.Second {
		t.Errorf("Timeout = %v, want the default 5m", got.Timeout)
	}
	if got.Model != "sonnet" {
		t.Errorf("Model = %q, want sonnet", got.Model)
	}
}

func TestReadSettingsTrimsSpaces(t *testing.T) {
	st, buf, _ := openSettingsStore(t)
	setSetting(t, st, "budget.daily_usd", " 0.5 ")
	setSetting(t, st, "budget.daily_cards", " 7 ")
	setSetting(t, st, "llm.model", " haiku-x ")

	got := ReadSettings(t.Context(), st)
	if got.Limits.USD != 0.5 || got.Limits.Cards != 7 || got.Model != "haiku-x" {
		t.Errorf("trimmed values wrong: %+v", got)
	}
	if buf.Len() != 0 {
		t.Errorf("unexpected log: %s", buf.String())
	}
}

func TestReadSettingsReadsOnEveryCall(t *testing.T) {
	st, _, _ := openSettingsStore(t)

	if got := ReadSettings(t.Context(), st).Limits.Cards; got != 300 {
		t.Fatalf("first read Cards = %d, want 300", got)
	}
	setSetting(t, st, "budget.daily_cards", "12")
	if got := ReadSettings(t.Context(), st).Limits.Cards; got != 12 {
		t.Errorf("second read Cards = %d, want 12", got)
	}
}

func TestParseFloat(t *testing.T) {
	cases := []struct {
		in   string
		want float64
		ok   bool
	}{
		{"1.00", 1, true},
		{"0.1", 0.1, true},
		{"0", 0, true},
		{"15", 15, true},
		{" 0.5 ", 0.5, true},
		{"1,5", 0, false},
		{"", 0, false},
		{"abc", 0, false},
		{"-1", 0, false},
		{"+1", 0, false},
		{".5", 0, false},
		{"1.", 0, false},
		{"1e2", 0, false},
		{"0x10", 0, false},
		{"NaN", 0, false},
		{"Inf", 0, false},
		{"1.5.2", 0, false},
	}
	for _, tc := range cases {
		got, ok := parseFloat(tc.in)
		if ok != tc.ok || got != tc.want {
			t.Errorf("parseFloat(%q) = %v, %v; want %v, %v", tc.in, got, ok, tc.want, tc.ok)
		}
	}
}
