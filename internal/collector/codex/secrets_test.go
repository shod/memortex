package codex

import (
	"context"
	"encoding/binary"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/shod/memortex/internal/collector/claudecode"
	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/internal/store/storetest"
)

// @created-by T030
// @spec FR-019, SC-005

// Alphabets for secretToken. Every secret value of this file is built at run
// time from parts, never written as one literal, so the secret scanner stays quiet.
const (
	secAlnum   = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	secURLSafe = secAlnum + "_-"
	secUpper   = "ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	secBase64  = secAlnum + "+/"
)

// secretSeed hands out a new seed for every token, so all values differ. The
// test resets it to secretSeedStart and builds the values in a fixed order, so
// the values are the same in every run.
var secretSeed uint64 = secretSeedStart

const secretSeedStart uint64 = 9000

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

// secretLow returns a new low entropy value (a letter pair, no digits), so
// only the rule of its own type can mask it.
func secretLow() string {
	secretSeed++
	pairs := []string{"aB", "cD", "eF", "gH", "jK", "mN", "pQ", "rS", "tU", "vW", "xY", "zA"}
	return strings.Repeat(pairs[secretSeed%uint64(len(pairs))], 5) + strings.Repeat("z", int(secretSeed%7)+1)
}

// secretSample is one synthetic secret: text goes into the session; leaks are
// the parts that must be in no stored value after the sync.
type secretSample struct {
	text  string
	leaks []string
}

// secretMaker builds a new sample with new random parts on every call.
type secretMaker func() secretSample

func plainSecret(build func() string) secretMaker {
	return func() secretSample {
		s := build()
		return secretSample{text: s, leaks: []string{s}}
	}
}

// pathSecrets are the types that are safe inside a path (no spaces, no line ends).
func pathSecrets() map[string]secretMaker {
	return map[string]secretMaker{
		"github_token": plainSecret(func() string { return "gh" + "p_" + secretToken(36, secAlnum) }),
		"gitlab_token": plainSecret(func() string { return "glpat" + "-" + secretToken(24, secURLSafe) }),
		"aws_key":      plainSecret(func() string { return "AKI" + "A" + secretToken(16, secUpper) }),
	}
}

// textSecrets are the types that go into message and command text.
func textSecrets() map[string]secretMaker {
	m := pathSecrets()
	m["anthropic_key"] = plainSecret(func() string { return "sk-" + "ant-" + secretToken(30, secURLSafe) })
	m["openai_key"] = plainSecret(func() string { return "sk-" + secretToken(32, secURLSafe) })
	m["jwt"] = plainSecret(func() string {
		return "eyJ" + secretToken(20, secURLSafe) + ".eyJ" + secretToken(30, secURLSafe) + "." + secretToken(40, secURLSafe)
	})
	m["private_key"] = func() secretSample {
		l1, l2 := secretToken(64, secBase64), secretToken(40, secBase64)
		text := "-----BEGIN RSA " + "PRIVATE KEY-----\n" + l1 + "\n" + l2 + "\n-----END RSA " + "PRIVATE KEY-----"
		return secretSample{text: text, leaks: []string{l1, l2}}
	}
	m["db_url"] = func() secretSample {
		pw := secretLow()
		return secretSample{
			text:  "postgres" + "://" + "app" + ":" + pw + "@" + "db.example.com:5432/shop",
			leaks: []string{pw},
		}
	}
	m["env_secret"] = func() secretSample {
		v := secretLow()
		return secretSample{text: "DB_PASS" + "WORD=" + v, leaks: []string{v}}
	}
	m["high_entropy"] = plainSecret(func() string { return secretToken(40, secAlnum) })
	return m
}

// secretLogRecorder is a slog handler that keeps every message and attribute.
type secretLogRecorder struct {
	mu  *sync.Mutex
	buf *strings.Builder
}

func newSecretLogRecorder() *secretLogRecorder {
	return &secretLogRecorder{mu: &sync.Mutex{}, buf: &strings.Builder{}}
}

func (h *secretLogRecorder) Enabled(context.Context, slog.Level) bool { return true }

func (h *secretLogRecorder) Handle(_ context.Context, r slog.Record) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.buf.WriteString(r.Message)
	h.buf.WriteByte('\n')
	r.Attrs(func(a slog.Attr) bool {
		fmt.Fprintf(h.buf, "%s=%v\n", a.Key, a.Value.Resolve().Any())
		return true
	})
	return nil
}

func (h *secretLogRecorder) WithAttrs(attrs []slog.Attr) slog.Handler {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, a := range attrs {
		fmt.Fprintf(h.buf, "%s=%v\n", a.Key, a.Value.Resolve().Any())
	}
	return h
}

func (h *secretLogRecorder) WithGroup(string) slog.Handler { return h }

func (h *secretLogRecorder) String() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.buf.String()
}

// newLoggedE2EEnv is newE2EEnv with a logger that records every log line.
func newLoggedE2EEnv(t *testing.T, log *slog.Logger) *e2eEnv {
	t.Helper()
	home, err := os.MkdirTemp("", "kb")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(home) })
	ctx := t.Context()
	st, err := store.Open(ctx, filepath.Join(home, "brain.sqlite"), store.ReadWrite, storetest.WithInstance())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	srcID, err := st.UpsertSource(ctx, store.Source{Kind: "codex", Name: "codex", Enabled: true})
	if err != nil {
		t.Fatalf("upsert source: %v", err)
	}
	env := map[string]string{"CODEX_HOME": home, "USERPROFILE": home, "HOME": home}
	c, err := New(claudecode.Options{
		SourceID: srcID,
		Store:    st,
		Getenv:   func(k string) string { return env[k] },
		Logger:   log,
	}, DefaultConfigJSON)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return &e2eEnv{t: t, c: c, st: st, srcID: srcID, home: home, root: filepath.Join(home, "sessions")}
}

var secretMarkerRe = regexp.MustCompile(`\[REDACTED:[a-z0-9_]+\]`)

// fileBodyMarker is a harmless line in the file-change content. It is not a
// secret, so it must be missing from the segments only because the collector
// never reads file bodies.
const fileBodyMarker = "the-file-body-line-that-must-not-be-collected"

// secretRollout builds one session with a new secret of the type typeName in
// the cwd, the first user text (the title), a later user text, an agent text,
// a command, the output of a failed command and a file-change content. It
// returns the rollout and every value that must not be stored.
func secretRollout(id string, mk secretMaker, pathMk secretMaker) (r *rollout, leaks []string, contentLeaks []string) {
	next := func(m secretMaker) string {
		s := m()
		leaks = append(leaks, s.leaks...)
		return s.text
	}
	cwd := `C:\Projects\` + next(pathMk)
	uri := cwdURI(cwd)

	content := fileBodyMarker + "\nTOKEN_VALUE = " + next(mk)
	contentSecret := leaks[len(leaks)-1]
	contentLeaks = []string{fileBodyMarker, contentSecret}

	// Legacy event_msg lines: a failed exec_command_end with a secret in the
	// command, stdout, stderr and aggregated_output, and a failed
	// patch_apply_end with a secret in stderr and in the file content, which the
	// collector must never decode.
	legacyExec := execCommandEnd(shell("curl -s https://example.com/legacy\n"+next(mk)), 3,
		"legacy output:\n"+next(mk))
	legacyExec.payload["stdout"] = "legacy stdout:\n" + next(mk)
	legacyExec.payload["stderr"] = "legacy stderr:\n" + next(mk)
	legacyContent := fileBodyMarker + "-legacy\nTOKEN_VALUE = " + next(mk)
	legacyContentSecret := leaks[len(leaks)-1]
	contentLeaks = append(contentLeaks, fileBodyMarker+"-legacy", legacyContentSecret)
	legacyPatch := patchApplyEnd(map[string]fileChange{cwd + `\legacy.txt`: {Type: "add", Content: legacyContent}},
		false, "patch failed:\n"+next(mk))

	r = newRollout(fixtureStart)
	header(r, id, cwd)
	r.add(taskStarted("turn-1"),
		userItem("First message, my secret is:\n"+next(mk)+"\nplease check access"),
		agentItem("commentary", "I will check it. The value is:\n"+next(mk)+"\nand I keep going."),
		commandItem(shell("curl -s https://example.com/api\n"+next(mk)), uri, 0, "ok"),
		commandItem(shell("go test ./..."), uri, 1, "error: request failed\n"+next(mk)),
		fileChangeItem(map[string]fileChange{cwd + `\config.txt`: {Type: "add", Content: content}}, "completed", ""),
		legacyExec,
		legacyPatch,
		userItem("Second message with another secret:\n"+next(mk)+"\nthanks"),
		agentItem("final_answer", "Done, the request failed and I stopped."),
		taskComplete("turn-1", 1000, "Done."),
	)
	// A broken line that holds a secret: it may raise a warning or a log line.
	r.raw(`{"timestamp": "broken ` + next(mk) + `"`)
	return r, leaks, contentLeaks
}

// Secrets in the user text, the agent text, a command, the output of a failed
// command, a file-change content, the cwd and the title leave no trace in the
// segments, the item, the warnings or the log (FR-019, SC-005).
//
// @created-by T030
// @spec FR-019, SC-005
func TestSyncSecretsOfEveryTypeLeaveNoTrace(t *testing.T) {
	rec := newSecretLogRecorder()
	e := newLoggedE2EEnv(t, slog.New(rec))
	e.lowThresholds()

	type sessionInfo struct {
		id           string
		typ          string
		leaks        []string
		contentLeaks []string
	}
	var sessions []sessionInfo
	pathMk := pathSecrets()
	pathNames := []string{"github_token", "gitlab_token", "aws_key"}
	// Fixed order and a fixed start seed make every secret value the same in every run.
	secretSeed = secretSeedStart
	textMk := textSecrets()
	typeNames := make([]string, 0, len(textMk))
	for name := range textMk {
		typeNames = append(typeNames, name)
	}
	slices.Sort(typeNames)
	n := 0
	for _, name := range typeNames {
		mk := textMk[name]
		n++
		id := uuid(100 + n)
		r, leaks, contentLeaks := secretRollout(id, mk, pathMk[pathNames[n%len(pathNames)]])
		e.put("2026/11/27", id, r.all())
		sessions = append(sessions, sessionInfo{id: id, typ: name, leaks: leaks, contentLeaks: contentLeaks})
	}

	e.sync()

	redactionsTotal := 0
	for _, s := range sessions {
		t.Run(s.typ, func(t *testing.T) {
			it := e.item(s.id)
			segs := e.segments(it)
			if len(segs) == 0 {
				t.Fatal("no segments stored")
			}
			for _, leak := range s.leaks {
				if strings.Contains(it.Title, leak) {
					t.Errorf("secret value left in items.title %q", it.Title)
				}
				if strings.Contains(it.MetaJSON, leak) {
					t.Errorf("secret value left in items.meta_json %q", it.MetaJSON)
				}
				for _, g := range segs {
					if strings.Contains(g.Text, leak) {
						t.Errorf("secret value left in segments.text of segment %d (kind %s)", g.Seq, g.Kind)
					}
				}
			}
			for _, leak := range s.contentLeaks {
				for _, g := range segs {
					if strings.Contains(g.Text, leak) {
						t.Errorf("file-change content left in segment %d (kind %s)", g.Seq, g.Kind)
					}
				}
			}
			for _, g := range segs {
				marks := len(secretMarkerRe.FindAllStringIndex(g.Text, -1))
				if g.Redactions != marks {
					t.Errorf("segment %d: redactions = %d, want %d (markers in the text)", g.Seq, g.Redactions, marks)
				}
				redactionsTotal += g.Redactions
			}
		})
	}
	if redactionsTotal == 0 {
		t.Error("no segment has a replacement count: the redaction is not tested")
	}

	// Projects: the cwd secret must not reach a project row.
	all, err := e.st.ListProjects(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	warns, err := e.st.ListWarnings(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	logs := rec.String()
	for _, s := range sessions {
		for _, leak := range s.leaks {
			if strings.Contains(logs, leak) {
				t.Errorf("secret value (type %s) left in the log output", s.typ)
			}
			for _, w := range warns {
				if strings.Contains(w.Message, leak) {
					t.Errorf("secret value (type %s) left in the warning %q", s.typ, w.Kind)
				}
			}
			for _, p := range all {
				for field, value := range map[string]string{"slug": p.Slug, "name": p.Name, "local_path": p.LocalPath} {
					if strings.Contains(value, leak) {
						t.Errorf("secret value (type %s) left in projects.%s %q", s.typ, field, value)
					}
				}
			}
		}
	}
}
