package api

import (
	"encoding/base64"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/pkg/apiproto"
)

// Limits of the read endpoints (contracts/http-api.md).
const (
	maxQueryChars     = 1000
	maxSearchLimit    = 50
	defaultCardsLimit = 20
	maxCardsLimit     = 100
)

// params reads the query parameters of one request. It collects a problem for
// every known parameter with a bad value. A problem names the parameter and
// never holds its value (FR-040).
//
// @created-by T021
// @spec FR-024
type params struct {
	q        url.Values
	problems []apiproto.FieldProblem
}

// newParams wraps the query of r.
func newParams(r *http.Request) *params { return &params{q: r.URL.Query()} }

// fail records a problem for the parameter name.
func (p *params) fail(name, problem string) {
	p.problems = append(p.problems, apiproto.FieldProblem{Name: name, Problem: problem})
}

// text returns the raw value of a parameter ("" when absent).
func (p *params) text(name string) string { return p.q.Get(name) }

// cardType reads the optional type filter. It accepts a built-in type or a
// well-formed custom type id (store.ValidCardType).
//
// @modified-by T030
// @spec FR-017
func (p *params) cardType() string {
	v := p.q.Get("type")
	if v != "" && !store.ValidCardType(v) {
		p.fail("type", "unknown card type")
		return ""
	}
	return v
}

// day reads an optional local day YYYY-MM-DD and returns its midnight in the
// local time zone. The zero time means the parameter is absent or bad.
func (p *params) day(name string) time.Time {
	v := p.q.Get(name)
	if v == "" {
		return time.Time{}
	}
	t, err := time.ParseInLocation(time.DateOnly, v, time.Local)
	if err != nil {
		p.fail(name, "must be a date YYYY-MM-DD")
		return time.Time{}
	}
	return t
}

// period reads from and to. From is the start of its local day, to is the last
// millisecond of its local day, so that both ends are inclusive.
func (p *params) period() (from, to time.Time) {
	from = p.day("from")
	to = p.day("to")
	if !to.IsZero() {
		to = to.AddDate(0, 0, 1).Add(-time.Millisecond)
	}
	return from, to
}

// limit reads the optional limit. A value above max is clamped to max. It
// returns def when the parameter is absent.
func (p *params) limit(def, maxLimit int) int {
	v := p.q.Get("limit")
	if v == "" {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 1 {
		p.fail("limit", "must be a positive integer")
		return def
	}
	return min(n, maxLimit)
}

// cursor reads the optional page cursor.
func (p *params) cursor() *store.CardCursor {
	v := p.q.Get("cursor")
	if v == "" {
		return nil
	}
	c, ok := decodeCursor(v)
	if !ok {
		p.fail("cursor", "not a valid cursor")
		return nil
	}
	return &c
}

// positiveID parses a decimal id above zero.
func positiveID(v string) (int64, bool) {
	n, err := strconv.ParseInt(v, 10, 64)
	return n, err == nil && n > 0
}

// encodeCursor builds the cursor: base64url of "occurred_at|id".
func encodeCursor(c store.CardCursor) string {
	raw := c.OccurredAt.UTC().Format(time.RFC3339Nano) + "|" + strconv.FormatInt(c.ID, 10)
	return base64.RawURLEncoding.EncodeToString([]byte(raw))
}

// decodeCursor reads a cursor made by encodeCursor.
func decodeCursor(v string) (store.CardCursor, bool) {
	raw, err := base64.RawURLEncoding.DecodeString(v)
	if err != nil {
		return store.CardCursor{}, false
	}
	at, idText, ok := strings.Cut(string(raw), "|")
	if !ok {
		return store.CardCursor{}, false
	}
	t, err := time.Parse(time.RFC3339Nano, at)
	if err != nil {
		return store.CardCursor{}, false
	}
	id, ok := positiveID(idText)
	if !ok {
		return store.CardCursor{}, false
	}
	return store.CardCursor{OccurredAt: t.UTC(), ID: id}, true
}

// tooLong reports whether the query text is over the limit, counted in characters.
func tooLong(q string) bool { return utf8.RuneCountInString(q) > maxQueryChars }
