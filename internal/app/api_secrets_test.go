package app

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"math/rand/v2"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/shod/memortex/internal/app/scheduler"
	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/internal/store/storetest"
	"github.com/shod/memortex/pkg/apiclient"
	"github.com/shod/memortex/pkg/apiproto"
	"github.com/shod/memortex/pkg/redact"
)

// @created-by T059
// @spec FR-001, FR-026, SC-007

// Alphabets for apiSecToken. Every secret value of this file is built at run
// time from parts, never written as one literal, so the secret scanner stays quiet.
const (
	apiSecAlnum   = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	apiSecURLSafe = apiSecAlnum + "_-"
	apiSecUpper   = "ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	apiSecDigits  = "0123456789"
	apiSecBase64  = apiSecAlnum + "+/"
)

// apiSecSeed hands out a new seed for every token, so all values differ but
// stay stable between runs.
var apiSecSeed uint64 = 4200

// apiSecToken returns a new deterministic token of n characters.
func apiSecToken(n int, alphabet string) string {
	apiSecSeed++
	var key [32]byte
	binary.LittleEndian.PutUint64(key[:8], apiSecSeed)
	rng := rand.New(rand.NewChaCha8(key))
	chars := []rune(alphabet)
	var b strings.Builder
	for range n {
		b.WriteRune(chars[rng.IntN(len(chars))])
	}
	return b.String()
}

// apiSecLow returns a new low entropy value (a letter pair, no digits), so only
// the rule of its own type can mask it.
func apiSecLow() string {
	apiSecSeed++
	pairs := []string{"aB", "cD", "eF", "gH", "jK", "mN", "pQ", "rS", "tU", "vW", "xY", "zA"}
	return strings.Repeat(pairs[apiSecSeed%uint64(len(pairs))], 5) + strings.Repeat("z", int(apiSecSeed%7)+1)
}

// apiSecSample is one synthetic secret: text is the raw value, leaks are the
// parts that must be in no answer and no log.
type apiSecSample struct {
	text  string
	leaks []string
}

// apiSecPlain makes a sample whose whole text is the leak.
func apiSecPlain(build func() string) func() apiSecSample {
	return func() apiSecSample {
		s := build()
		return apiSecSample{text: s, leaks: []string{s}}
	}
}

// apiSecMakers has one maker for every type of redact.Default().Types().
func apiSecMakers() map[string]func() apiSecSample {
	return map[string]func() apiSecSample{
		"private_key": func() apiSecSample {
			l1, l2 := apiSecToken(64, apiSecBase64), apiSecToken(40, apiSecBase64)
			text := "-----BEGIN RSA " + "PRIVATE KEY-----\n" + l1 + "\n" + l2 + "\n-----END RSA " + "PRIVATE KEY-----"
			return apiSecSample{text: text, leaks: []string{l1, l2}}
		},
		"jwt": apiSecPlain(func() string {
			return "eyJ" + apiSecToken(20, apiSecURLSafe) + ".eyJ" + apiSecToken(30, apiSecURLSafe) + "." + apiSecToken(40, apiSecURLSafe)
		}),
		"anthropic_key": apiSecPlain(func() string { return "sk-" + "ant-" + apiSecToken(30, apiSecURLSafe) }),
		"openai_key":    apiSecPlain(func() string { return "sk-" + apiSecToken(32, apiSecURLSafe) }),
		"github_token":  apiSecPlain(func() string { return "ghp_" + apiSecToken(36, apiSecAlnum) }),
		"gitlab_token":  apiSecPlain(func() string { return "glpat-" + apiSecToken(24, apiSecURLSafe) }),
		"aws_key":       apiSecPlain(func() string { return "AKI" + "A" + apiSecToken(16, apiSecUpper) }),
		"telegram_token": apiSecPlain(func() string {
			return apiSecToken(9, apiSecDigits) + ":" + apiSecToken(35, apiSecURLSafe)
		}),
		"db_url": func() apiSecSample {
			pw := apiSecLow()
			return apiSecSample{
				text:  "postgres" + "://" + "app" + ":" + pw + "@" + "db.example.com:5432/shop",
				leaks: []string{pw},
			}
		},
		"env_secret": func() apiSecSample {
			v := apiSecLow()
			return apiSecSample{text: "DB_PASS" + "WORD=" + v, leaks: []string{v}}
		},
		"high_entropy": apiSecPlain(func() string { return apiSecToken(40, apiSecAlnum) }),
	}
}

// apiSecMasked builds one sentence per redact type, masks the whole text with
// pkg/redact (as the collector and the carder do before the store), and
// returns the masked text and every raw leak.
func apiSecMasked(t *testing.T, lead string) (string, []string) {
	t.Helper()
	makers := apiSecMakers()
	types := redact.Default().Types()
	sort.Strings(types)
	var leaks []string
	var raw strings.Builder
	raw.WriteString(lead)
	for _, name := range types {
		mk := makers[name]
		if mk == nil {
			t.Fatalf("redact type %q has no secret sample in apiSecMakers: add one", name)
		}
		s := mk()
		leaks = append(leaks, s.leaks...)
		raw.WriteString(" the " + name + " value is:\n" + s.text + "\nthanks;")
	}
	masked := redact.Default().Redact(raw.String()).Text
	for _, l := range leaks {
		if strings.Contains(masked, l) {
			t.Fatalf("redact left a raw secret in the seed text: %q", l)
		}
	}
	return masked, leaks
}

// recordingTransport keeps the body of every answer, errors included, so the
// test can search them for secrets. The caller still gets the same body.
type recordingTransport struct {
	next http.RoundTripper
	mu   sync.Mutex
	rec  []string
}

// RoundTrip sends the request, then records "METHOD path status body".
func (rt *recordingTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := rt.next.RoundTrip(req)
	if err != nil {
		return nil, err
	}
	data, rerr := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if rerr != nil {
		return nil, rerr
	}
	resp.Body = io.NopCloser(strings.NewReader(string(data)))
	rt.mu.Lock()
	rt.rec = append(rt.rec, req.Method+" "+req.URL.Path+" "+resp.Status+"\n"+string(data))
	rt.mu.Unlock()
	return resp, nil
}

// answers returns the recorded answers.
func (rt *recordingTransport) answers() []string {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	return append([]string(nil), rt.rec...)
}

// TestAPISecretsNeverInAnswersOrLog seeds the store with text masked by
// pkg/redact, runs the daemon, calls every endpoint and reads /events while
// a manual sync runs. No answer body, no event frame, no log file and no stderr
// text may hold a raw secret or the API token (SC-007, FR-026).
//
// @created-by T059
// @spec FR-001, FR-026, SC-007
func TestAPISecretsNeverInAnswersOrLog(t *testing.T) {
	ctx := context.Background()
	cfg := apiTestConfig(t, loopbackPort(t))
	cfg.LogLevel = "debug"
	if err := os.MkdirAll(cfg.DataDir, 0o700); err != nil {
		t.Fatalf("create data folder: %v", err)
	}

	// Seed: two cards with masked text, an entity, a link, a source for the sync.
	bodyText, leaks1 := apiSecMasked(t, "credentialrotation notes about the access of the service.")
	titleText, leaks2 := apiSecMasked(t, "credentialrotation title")
	leaks := append(append([]string(nil), leaks1...), leaks2...)
	warnText, leaks3 := apiSecMasked(t, "unknown line shape near")
	leaks = append(leaks, leaks3...)
	entityName, leaks4 := apiSecMasked(t, "rotation owner")
	leaks = append(leaks, leaks4...)

	seed, err := store.Open(ctx, config.StorePath(cfg.DataDir), store.ReadWrite, storetest.WithInstance())
	if err != nil {
		t.Fatalf("open store to seed: %v", err)
	}
	cards := storetest.SeedCards(t, seed, []store.Card{
		{Type: "note", Title: "Credential rotation", Summary: bodyText, Keywords: bodyText, Questions: bodyText, AtomsText: bodyText, AtomsJSON: "[]", Importance: 2},
		{Type: "decision", Title: titleText, Summary: "credentialrotation second card", Importance: 1},
	})
	entityID, err := seed.UpsertEntity(ctx, store.Entity{Kind: "topic", Name: entityName})
	if err != nil {
		t.Fatalf("upsert entity: %v", err)
	}
	if err := seed.LinkCardEntity(ctx, cards[0].ID, entityID); err != nil {
		t.Fatalf("link entity: %v", err)
	}
	if err := seed.UpsertCardLink(ctx, store.CardLink{SrcCardID: cards[0].ID, DstCardID: cards[1].ID}); err != nil {
		t.Fatalf("link cards: %v", err)
	}
	srcID, err := seed.UpsertSource(ctx, store.Source{Kind: "github", Name: "secrets-src", Enabled: true})
	if err != nil {
		t.Fatalf("upsert source: %v", err)
	}
	if err := seed.Close(); err != nil {
		t.Fatalf("close seed store: %v", err)
	}

	reg := scheduler.NewRegistry()
	gate := make(chan struct{})
	reg.Register("github", func(store.Source) (scheduler.Job, error) { return &quietJob{gate: gate}, nil })
	d := startEventsDaemon(t, cfg, &runHooks{tick: 20 * time.Millisecond, registry: reg})

	ep, err := apiclient.Discover(apiclient.DiscoverOptions{ConfigPath: cfg.ConfigPath, DataDir: cfg.DataDir, Getenv: func(string) string { return "" }})
	if err != nil {
		t.Fatalf("Discover: %v", err)
	}
	if len(ep.Token) < 16 {
		t.Fatalf("API token is too short to test (%d characters)", len(ep.Token))
	}
	rt := &recordingTransport{next: http.DefaultTransport}
	c := apiclient.New(ep, apiclient.WithHTTPClient(&http.Client{Transport: rt}))

	// frames keeps every event frame as "name data".
	var frames []string
	collect := func(name string, limit time.Duration, match func(map[string]any) bool) {
		t.Helper()
		deadline := time.Now().Add(limit)
		for {
			left := time.Until(deadline)
			if left <= 0 {
				t.Fatalf("event %q did not arrive within %s", name, limit)
			}
			ev, ok := d.tryNext(left)
			if !ok {
				t.Fatalf("event %q did not arrive within %s (stream error: %v)", name, limit, d.stream.Err())
			}
			frames = append(frames, ev.Name+" "+string(ev.Data))
			if ev.Name == name && (match == nil || match(eventFields(ev))) {
				return
			}
		}
	}

	// The first pass after start is held at the gate. Release it and wait for
	// it to end, so the manual sync below is a run of its own.
	close(gate)
	collect(apiproto.EventSyncFinished, 5*time.Second, nil)

	// A warning with masked text gives a format.warning frame.
	if err := d.st.RaiseWarning(ctx, store.SourceWarning{SourceID: srcID, Kind: "format", Message: warnText}); err != nil {
		t.Fatalf("raise warning: %v", err)
	}
	collect(apiproto.EventFormatWarning, eventDeadline, nil)

	// Every endpoint, with the client.
	if _, err := c.Status(ctx); err != nil {
		t.Fatalf("Status: %v", err)
	}
	found, err := c.Search(ctx, apiproto.SearchParams{Query: "credentialrotation"})
	if err != nil || len(found.Hits) == 0 {
		t.Fatalf("Search: hits = %d, err = %v, want at least one hit", len(found.Hits), err)
	}
	page, err := c.Cards(ctx, apiproto.CardParams{})
	if err != nil || len(page.Cards) != 2 {
		t.Fatalf("Cards: n = %d, err = %v, want 2 cards", len(page.Cards), err)
	}
	for _, card := range cards {
		if _, err := c.Card(ctx, card.ID); err != nil {
			t.Fatalf("Card %d: %v", card.ID, err)
		}
	}
	graph, err := c.Graph(ctx, cards[0].ID)
	if err != nil || len(graph.Nodes) < 2 {
		t.Fatalf("Graph: nodes = %d, err = %v, want the card, its entity and its neighbor", len(graph.Nodes), err)
	}
	if _, err := c.Sources(ctx); err != nil {
		t.Fatalf("Sources: %v", err)
	}
	if _, err := c.Queue(ctx); err != nil {
		t.Fatalf("Queue: %v", err)
	}
	if _, err := c.Costs(ctx); err != nil {
		t.Fatalf("Costs: %v", err)
	}
	if _, err := c.Settings(ctx); err != nil {
		t.Fatalf("Settings: %v", err)
	}
	if _, err := c.UpdateSettings(ctx, map[string]any{"search.top_k": 12}); err != nil {
		t.Fatalf("UpdateSettings: %v", err)
	}

	// Error answers carry no secret either: a missing card, a rejected value.
	var apiErr *apiproto.APIError
	if _, err := c.Card(ctx, 987654); !errors.As(err, &apiErr) {
		t.Errorf("Card of a missing id: err = %v, want an API error", err)
	}
	if _, err := c.UpdateSettings(ctx, map[string]any{"search.top_k": "not a number"}); !errors.As(err, &apiErr) {
		t.Errorf("UpdateSettings with a bad value: err = %v, want an API error", err)
	}

	// Raw secrets as client input. The search answer echoes the query by design
	// (it is the caller's own text), so the query secret is only searched for in
	// the logs, the events and stderr. The other inputs must be in no place.
	querySecret := apiSecMakers()["github_token"]().text
	if _, err := c.Search(ctx, apiproto.SearchParams{Query: querySecret}); err != nil {
		t.Fatalf("Search with a secret query: %v", err)
	}
	settingSecret := apiSecMakers()["anthropic_key"]().text
	if _, err := c.UpdateSettings(ctx, map[string]any{"llm.model": settingSecret + "\x01"}); !errors.As(err, &apiErr) {
		t.Errorf("UpdateSettings with a control character: err = %v, want an API error", err)
	}
	sourceSecret := apiSecMakers()["aws_key"]().text
	if _, err := c.Sync(ctx, sourceSecret); !errors.As(err, &apiErr) {
		t.Errorf("Sync of an unknown source: err = %v, want an API error", err)
	}
	wrongEP := ep
	wrongEP.Token = apiSecMakers()["high_entropy"]().text
	wrong := apiclient.New(wrongEP, apiclient.WithHTTPClient(&http.Client{Transport: rt}))
	if _, err := wrong.Status(ctx); !errors.Is(err, apiclient.ErrUnauthorized) {
		t.Errorf("Status with a wrong token: err = %v, want %v", err, apiclient.ErrUnauthorized)
	}
	leaks = append(leaks, settingSecret, sourceSecret, wrongEP.Token)

	// A manual sync, with the stream open.
	if _, err := c.Sync(ctx, "secrets-src"); err != nil {
		t.Fatalf("Sync: %v", err)
	}
	collect(apiproto.EventSyncStarted, eventDeadline, func(m map[string]any) bool { return m["trigger"] == "manual" })
	collect(apiproto.EventSyncFinished, eventDeadline, nil)

	// Pause, a refused sync, resume.
	if _, err := c.Pause(ctx); err != nil {
		t.Fatalf("Pause: %v", err)
	}
	if _, err := c.Sync(ctx, ""); !errors.As(err, &apiErr) {
		t.Errorf("Sync while paused: err = %v, want an API error", err)
	}
	if _, err := c.Resume(ctx); err != nil {
		t.Fatalf("Resume: %v", err)
	}
	// Read what is left on the stream for a short time.
	for {
		ev, ok := d.tryNext(300 * time.Millisecond)
		if !ok {
			break
		}
		frames = append(frames, ev.Name+" "+string(ev.Data))
	}

	// Stop the daemon, then read the log files.
	d.cancel()
	select {
	case code := <-d.done:
		d.done <- code
		if code != ExitOK {
			t.Fatalf("exit code = %d, want %d; stderr: %s", code, ExitOK, d.stderr.String())
		}
	case <-time.After(10 * time.Second):
		t.Fatal("daemon did not stop within 10s")
	}
	logFiles, err := filepath.Glob(filepath.Join(filepath.Dir(config.LogPath(cfg.DataDir)), "*"))
	if err != nil || len(logFiles) == 0 {
		t.Fatalf("no log files found (err %v)", err)
	}

	// Search every place. The test has data in each place, so 0 matches mean something.
	needles := append(append([]string(nil), leaks...), ep.Token)
	places := map[string]string{
		"events":      strings.Join(frames, "\n"),
		"daemon.err":  d.stderr.String(),
		"all answers": strings.Join(rt.answers(), "\n"),
	}
	for _, f := range logFiles {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatalf("read %s: %v", f, err)
		}
		places["log file "+filepath.Base(f)] = string(data)
	}
	for place, text := range places {
		for _, n := range needles {
			if n != "" && strings.Contains(text, n) {
				kind := "a raw secret"
				if n == ep.Token {
					kind = "the API token"
				}
				t.Errorf("%s holds %s (%d characters)", place, kind, len(n))
			}
		}
		if place != "all answers" && strings.Contains(text, querySecret) {
			t.Errorf("%s holds the secret search query (%d characters)", place, len(querySecret))
		}
	}
	if !strings.Contains(places["all answers"], querySecret) {
		t.Error("the search answer does not echo the query: the query check saw no data")
	}

	// The scan must have had something to see.
	answers := places["all answers"]
	if got := strings.Count(answers, "[REDACTED:"); got == 0 {
		t.Error("no answer holds a redaction marker: the seeded text did not reach the API")
	}
	if !strings.Contains(places["events"], "format.warning") || !strings.Contains(places["events"], "sync.finished") {
		t.Errorf("events lack the expected frames:\n%s", places["events"])
	}
	if len(rt.answers()) < 14 {
		t.Errorf("only %d answers were recorded, want every endpoint called", len(rt.answers()))
	}
}

// eventFields decodes the data of an event as a JSON object; a bad frame gives nil.
func eventFields(ev apiproto.Event) map[string]any {
	var m map[string]any
	if err := json.Unmarshal(ev.Data, &m); err != nil {
		return nil
	}
	return m
}
