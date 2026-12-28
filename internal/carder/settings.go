package carder

import (
	"context"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/shod/memortex/internal/queue"
	"github.com/shod/memortex/internal/store"
)

// Setting keys and defaults of research R13.
const (
	keyProvider     = "llm.provider"
	keyModel        = "llm.model"
	keyMaxCardChars = "llm.max_card_chars"
	keyTimeoutS     = "llm.timeout_s"
	keyPriceIn      = "llm.price_in_usd_per_mtok"
	keyPriceOut     = "llm.price_out_usd_per_mtok"

	defProvider     = "claude-cli"
	defModel        = "haiku"
	defMaxCardChars = 12000
	defTimeoutS     = 300
	defPriceIn      = 0.10
	defPriceOut     = 0.50
)

// The budget keys, defaults and ranges live in internal/queue
// (queue.KeyDailyCards, queue.KeyDailyUSD and friends): the local API shows the
// same limits that the carder enforces.

// Settings are the carder settings read from the settings table.
//
// @created-by T014
// @spec FR-020
type Settings struct {
	Provider     string
	Model        string
	MaxCardChars int
	Timeout      time.Duration
	PriceIn      float64 // USD per million input tokens
	PriceOut     float64 // USD per million output tokens
	Limits       queue.Limits
}

// ReadSettings reads the carder settings from st. It reads the table on every
// call, so a change takes effect at the next batch (FR-020).
//
// A missing, malformed or out-of-range value falls back to the default of
// research R13 with one warning on slog.Default. The warning names the key and
// the default only: the bad value could be a secret pasted by mistake.
//
// @created-by T014
// @modified-by T041
// @spec FR-020
func ReadSettings(ctx context.Context, st *store.Store) Settings {
	r := settingsReader{ctx: ctx, st: st, log: slog.Default()}

	return Settings{
		Provider:     r.enum(keyProvider, defProvider, "claude-cli", "anthropic-api", "codex-cli"),
		Model:        r.text(keyModel, defModel),
		MaxCardChars: r.integer(keyMaxCardChars, defMaxCardChars, 2000, 100000),
		Timeout:      time.Duration(r.integer(keyTimeoutS, defTimeoutS, 30, 1800)) * time.Second,
		PriceIn:      r.float(keyPriceIn, defPriceIn, 0, 100),
		PriceOut:     r.float(keyPriceOut, defPriceOut, 0, 500),
		Limits: queue.Limits{
			Cards: readParsed(r, queue.KeyDailyCards, queue.DefaultDailyCards, queue.ParseDailyCards),
			USD:   readParsed(r, queue.KeyDailyUSD, queue.DefaultDailyUSD, queue.ParseDailyUSD),
		},
	}
}

// readParsed reads key with the shared parser parse. A missing, unreadable or
// invalid value gives def with the same warnings as the other settings.
//
// @created-by T041
// @spec FR-019
func readParsed[T any](r settingsReader, key string, def T, parse func(string) (T, bool)) T {
	v, ok := r.raw(key, def)
	if !ok {
		return def
	}
	got, ok := parse(v)
	if !ok {
		r.invalid(key, def)
		return def
	}

	return got
}

// settingsReader reads typed values and logs one warning per bad key.
type settingsReader struct {
	ctx context.Context //nolint:containedctx // short-lived helper of one ReadSettings call
	st  *store.Store
	log *slog.Logger
}

// raw returns the trimmed value of key. ok is false (and a warning is logged)
// when the key is missing or unreadable.
func (r settingsReader) raw(key string, def any) (string, bool) {
	v, ok, err := r.st.GetSetting(r.ctx, key)
	if err != nil {
		r.log.Warn("carder setting unreadable, using default", "key", key, "default", def)
		return "", false
	}
	if !ok {
		r.log.Warn("carder setting missing, using default", "key", key, "default", def)
		return "", false
	}

	return strings.TrimSpace(v), true
}

// invalid logs the warning for a present but bad value, without the value.
func (r settingsReader) invalid(key string, def any) {
	r.log.Warn("carder setting invalid, using default", "key", key, "default", def)
}

func (r settingsReader) text(key, def string) string {
	v, ok := r.raw(key, def)
	if !ok {
		return def
	}
	if v == "" {
		r.invalid(key, def)
		return def
	}

	return v
}

func (r settingsReader) enum(key, def string, allowed ...string) string {
	v, ok := r.raw(key, def)
	if !ok {
		return def
	}
	for _, a := range allowed {
		if v == a {
			return v
		}
	}
	r.invalid(key, def)

	return def
}

func (r settingsReader) integer(key string, def, lo, hi int) int {
	v, ok := r.raw(key, def)
	if !ok {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < lo || n > hi {
		r.invalid(key, def)
		return def
	}

	return n
}

func (r settingsReader) float(key string, def, lo, hi float64) float64 {
	v, ok := r.raw(key, def)
	if !ok {
		return def
	}
	f, ok := parseFloat(v)
	if !ok || f < lo || f > hi {
		r.invalid(key, def)
		return def
	}

	return f
}

// parseFloat parses a non-negative decimal setting such as "1.00" or "0.5"
// with queue.ParseDecimal, the one decimal parser of the settings. It rejects a
// comma decimal ("1,5"), a sign, an exponent, hex, NaN and Inf.
//
// @created-by T014
// @modified-by T041
// @spec FR-020
func parseFloat(s string) (float64, bool) {
	return queue.ParseDecimal(s)
}
