package carder

import (
	"database/sql"
	"encoding/binary"
	"errors"
	"fmt"
	"math/rand/v2"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/shod/memortex/pkg/redact"
)

// @created-by T049
// @spec FR-009, SC-007

// Alphabets for secretToken. Every secret value of this file is built at run
// time from parts, never written as one literal, so the secret scanner stays quiet.
const (
	secAlnum   = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	secURLSafe = secAlnum + "_-"
	secUpper   = "ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	secDigits  = "0123456789"
	secBase64  = secAlnum + "+/"
)

// secretSeed hands out a new seed for every token, so all values differ but stay stable.
var secretSeed uint64 = 9000

// secretToken returns a new deterministic token of n characters.
func secretToken(n int, alphabet string) string {
	secretSeed++
	var key [32]byte
	binary.LittleEndian.PutUint64(key[:8], secretSeed)
	rng := rand.New(rand.NewChaCha8(key))
	chars := []rune(alphabet)
	var b strings.Builder
	for range n {
		b.WriteRune(chars[rng.IntN(len(chars))])
	}

	return b.String()
}

// secretLow returns a new low entropy value (a letter pair, no digits), so only
// the rule of its own type can mask it.
func secretLow() string {
	secretSeed++
	pairs := []string{"aB", "cD", "eF", "gH", "jK", "mN", "pQ", "rS", "tU", "vW", "xY", "zA"}

	return strings.Repeat(pairs[secretSeed%uint64(len(pairs))], 5) + strings.Repeat("z", int(secretSeed%7)+1)
}

// secretSample is one synthetic secret: text is the raw value, leaks are the
// parts that must be in no stored value.
type secretSample struct {
	text  string
	leaks []string
}

type secretMaker func() secretSample

func plainSecret(build func() string) secretMaker {
	return func() secretSample {
		s := build()
		return secretSample{text: s, leaks: []string{s}}
	}
}

// secretMakers has one maker for every type of redact.Default().Types().
func secretMakers() map[string]secretMaker {
	return map[string]secretMaker{
		"private_key": func() secretSample {
			l1, l2 := secretToken(64, secBase64), secretToken(40, secBase64)
			text := "-----BEGIN RSA " + "PRIVATE KEY-----\n" + l1 + "\n" + l2 + "\n-----END RSA " + "PRIVATE KEY-----"
			return secretSample{text: text, leaks: []string{l1, l2}}
		},
		"jwt": plainSecret(func() string {
			return "eyJ" + secretToken(20, secURLSafe) + ".eyJ" + secretToken(30, secURLSafe) + "." + secretToken(40, secURLSafe)
		}),
		"anthropic_key": plainSecret(func() string { return "sk-" + "ant-" + secretToken(30, secURLSafe) }),
		"openai_key":    plainSecret(func() string { return "sk-" + secretToken(32, secURLSafe) }),
		"github_token":  plainSecret(func() string { return "ghp_" + secretToken(36, secAlnum) }),
		"gitlab_token":  plainSecret(func() string { return "glpat-" + secretToken(24, secURLSafe) }),
		"aws_key":       plainSecret(func() string { return "AKI" + "A" + secretToken(16, secUpper) }),
		"telegram_token": plainSecret(func() string {
			return secretToken(9, secDigits) + ":" + secretToken(35, secURLSafe)
		}),
		"db_url": func() secretSample {
			pw := secretLow()
			return secretSample{
				text:  "postgres" + "://" + "app" + ":" + pw + "@" + "db.example.com:5432/shop",
				leaks: []string{pw},
			}
		},
		"env_secret": func() secretSample {
			v := secretLow()
			return secretSample{text: "DB_PASS" + "WORD=" + v, leaks: []string{v}}
		},
		"high_entropy": plainSecret(func() string { return secretToken(40, secAlnum) }),
	}
}

// makeSecret builds one secret of the given type and appends its leaks to dst.
func makeSecret(t *testing.T, typeName string, dst *[]string) string {
	t.Helper()
	mk := secretMakers()[typeName]
	if mk == nil {
		t.Fatalf("no secret sample for type %q", typeName)
	}
	s := mk()
	*dst = append(*dst, s.leaks...)

	return s.text
}

// dumpStored returns the text of every place a secret could be stored: cards,
// entities, llm_calls.error and segments.last_error. The map key names the place.
func (r *retryFix) dumpStored() map[string]string {
	r.t.Helper()
	db, err := sql.Open("sqlite", r.dbPath+"?_pragma=busy_timeout(5000)")
	if err != nil {
		r.t.Fatalf("open reader: %v", err)
	}
	defer func() { _ = db.Close() }()

	queries := map[string]string{
		"cards": `SELECT COALESCE(title,'') || char(10) || COALESCE(summary,'') || char(10) || COALESCE(keywords,'') ||
			char(10) || COALESCE(questions,'') || char(10) || COALESCE(atoms_json,'') || char(10) || COALESCE(atoms_text,'') FROM cards`,
		"entities":          `SELECT COALESCE(name,'') || char(10) || COALESCE(display_name,'') FROM entities`,
		"llm_calls.error":   `SELECT COALESCE(error,'') FROM llm_calls`,
		"segments.last_err": `SELECT COALESCE(last_error,'') FROM segments`,
	}
	out := make(map[string]string, len(queries))
	for place, q := range queries {
		out[place] = r.column(db, place, q)
	}

	return out
}

// column joins the first column of every row of q, one row per line.
func (r *retryFix) column(db *sql.DB, place, q string) string {
	r.t.Helper()
	rows, err := db.QueryContext(r.t.Context(), q)
	if err != nil {
		r.t.Fatalf("query %s: %v", place, err)
	}
	defer func() { _ = rows.Close() }()

	var sb strings.Builder
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			r.t.Fatalf("scan %s: %v", place, err)
		}
		sb.WriteString(s)
		sb.WriteByte('\n')
	}
	if err := rows.Err(); err != nil {
		r.t.Fatalf("rows %s: %v", place, err)
	}

	return sb.String()
}

// assertNoLeak fails for every leak found in one place.
func assertNoLeak(t *testing.T, place, text string, leaks []string) {
	t.Helper()
	for _, l := range leaks {
		if l != "" && strings.Contains(text, l) {
			t.Errorf("secret leaked into %s: %q", place, l)
		}
	}
}

// seedRedacted stores a segment whose text holds one secret of every type, as the
// collector stores it: already redacted. It returns the segment ID and the leaks.
func (r *retryFix) seedRedacted() (int64, []string) {
	r.t.Helper()
	types := redact.Default().Types()
	sort.Strings(types)
	var leaks []string
	var sb strings.Builder
	sb.WriteString("user: please check the access of the service\n")
	for _, name := range types {
		raw := makeSecret(r.t, name, &leaks)
		sb.WriteString("user: the " + name + " value is:\n" + raw + "\nthanks\n")
	}
	redacted := redact.Default().Redact(sb.String()).Text
	assertNoLeak(r.t, "the redacted segment (collector step)", redacted, leaks)

	item := r.item("secrets", nil, carderBase.Add(-time.Hour))
	seg := r.segment(item, 1, "dialog", redacted, 30)

	return seg, leaks
}

// assertClean checks every place of SC-007 for the leaks.
func (r *retryFix) assertClean(leaks []string) {
	r.t.Helper()
	for i, req := range r.prov.recorded() {
		assertNoLeak(r.t, fmt.Sprintf("provider input %d", i), req.System+"\n"+req.Input, leaks)
	}
	for place, text := range r.dumpStored() {
		assertNoLeak(r.t, place, text, leaks)
	}
	assertNoLeak(r.t, "log", r.logs.String(), leaks)
}

func TestSecretsOfEveryTypeNeverLeak(t *testing.T) {
	for _, name := range redact.Default().Types() {
		if secretMakers()[name] == nil {
			t.Errorf("redact type %q has no secret sample in secretMakers: add one", name)
		}
	}
	if t.Failed() {
		return
	}

	r := newRetryFix(t)
	seg, leaks := r.seedRedacted()

	// The fake answer holds a raw secret in a title, an atom and an entity name.
	titleSecret := makeSecret(t, "anthropic_key", &leaks)
	atomSecret := makeSecret(t, "db_url", &leaks)
	entitySecret := makeSecret(t, "github_token", &leaks)
	r.ok(withCard(t, func(c map[string]any) {
		c["title"] = "Access check " + titleSecret
		c["atoms"] = []map[string]string{{"type": "fact", "text": "connection is " + atomSecret}}
		c["entities"] = []map[string]string{{"kind": "tech", "name": entitySecret}}
	}))

	if !r.run(r.carder()) {
		t.Fatal("the pass did no work")
	}
	if got := r.status(seg).Status; got != "carded" {
		t.Fatalf("segment status = %q, want carded", got)
	}
	if n := len(r.prov.recorded()); n != 1 {
		t.Fatalf("provider calls = %d, want 1", n)
	}
	// Not vacuous: the input holds the redacted text, and the card and entity are stored.
	if in := r.prov.recorded()[0].Input; !strings.Contains(in, "access of the service") {
		t.Fatalf("provider input does not hold the segment text: %q", in)
	}
	stored := r.dumpStored()
	if !strings.Contains(stored["cards"], "Access check") || strings.TrimSpace(stored["entities"]) == "" {
		t.Fatalf("the card or its entity was not stored: %+v", stored)
	}

	r.assertClean(leaks)
}

func TestSecretsInProviderErrorNeverLeak(t *testing.T) {
	r := newRetryFix(t)
	seg, leaks := r.seedRedacted()

	errSecret := makeSecret(t, "github_token", &leaks)
	envSecret := makeSecret(t, "env_secret", &leaks)
	r.prov.pushErr(&CallError{Kind: "fake", SafeMsg: "request rejected for " + errSecret + "\n" + envSecret})

	if !r.run(r.carder()) {
		t.Fatal("the pass did no work")
	}
	if r.status(seg).LastError == "" {
		t.Fatal("segments.last_error is empty: the failure was not recorded")
	}
	rows := r.calls()
	if len(rows) == 0 || rows[0].Err == "" {
		t.Fatalf("llm_calls.error is empty: %+v", rows)
	}

	r.assertClean(leaks)
}

// TestSecretsInPlainErrorNeverLeak covers an error that is not a CallError.
func TestSecretsInPlainErrorNeverLeak(t *testing.T) {
	r := newRetryFix(t)
	seg, leaks := r.seedRedacted()

	errSecret := makeSecret(t, "jwt", &leaks)
	r.prov.pushErr(errors.New("connection failed, token " + errSecret))

	r.run(r.carder())
	if r.status(seg).LastError == "" {
		t.Fatal("segments.last_error is empty: the failure was not recorded")
	}

	r.assertClean(leaks)
}
