package claudecode

import (
	"context"
	"encoding/binary"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/pkg/redact"
)

// @created-by T037
// @spec FR-021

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
var secretSeed uint64 = 5000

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

// secretLow returns a new low entropy value (a letter pair, no digits). A later
// entropy rule never masks it, so it tests only the rule of its own type.
func secretLow() string {
	secretSeed++
	pairs := []string{"aB", "cD", "eF", "gH", "jK", "mN", "pQ", "rS", "tU", "vW", "xY", "zA"}
	return strings.Repeat(pairs[secretSeed%uint64(len(pairs))], 5) + strings.Repeat("z", int(secretSeed%7)+1)
}

// secretSample is one synthetic secret. text is what goes into the session;
// leaks are the parts that must be in no stored value after Sync.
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

// secretMakers has one maker for every type of redact.Default().Types().
// The test fails for a type that has no maker here.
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

// secretSession builds one session for the type typeName with a new secret in
// the first user message (the title), the gitBranch, a later user message, an
// assistant text, a Bash command and a failed tool result. When run is true
// the session has enough tool calls to be a run segment (a digest). It
// returns the builder and every value that must not be stored.
func secretSession(id string, mk secretMaker, run bool) (*sessionBuilder, []string) {
	var leaks []string
	next := func() string {
		s := mk()
		leaks = append(leaks, s.leaks...)
		return s.text
	}
	b := newSession(id, fixtureCwd, fixtureStart())
	b.gitBranch = "feature/" + next()
	b.userText("First message, my secret is:\n" + next() + "\nplease check access").
		assistantText("I will check it. The value is:\n" + next() + "\nand I keep going with the task.")
	if run {
		for i := range 45 {
			b.assistantToolUse("Bash", map[string]any{"command": fmt.Sprintf("echo step-%d", i)})
			b.userToolResult(b.toolID(), "step done", false)
		}
	}
	b.userText("Second message with another secret:\n" + next() + "\nthanks")
	b.assistantToolUse("Bash", map[string]any{"command": "curl -s https://example.com/api\n" + next()})
	b.userToolResult(b.toolID(), "error: request failed\n"+next(), true)
	b.assistantText("Done, the request failed and I stopped.")
	return b, leaks
}

func TestSyncSecretsOfEveryTypeLeaveNoTrace(t *testing.T) {
	makers := secretMakers()
	types := redact.Default().Types()
	for _, name := range types {
		if makers[name] == nil {
			t.Errorf("redact type %q has no secret sample in secretMakers: add one", name)
		}
	}
	if t.Failed() {
		return
	}

	e := newEnv(t, nil)
	e.lowFilter()
	rec := newSecretLogRecorder()
	c, err := New(Options{
		SourceID:   e.srcID,
		Config:     e.cfg,
		LLMWorkDir: filepath.Join(t.TempDir(), "llm-workdir"),
		Store:      e.store,
		Now:        fixtureStart,
		Getenv:     func(string) string { return "" },
		Logger:     slog.New(rec),
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	type sessionInfo struct {
		id    string
		typ   string
		run   bool
		leaks []string
	}
	var sessions []sessionInfo
	for _, name := range types {
		for _, run := range []bool{false, true} {
			id := "sess-secret-" + name
			if run {
				id += "-run"
			}
			b, leaks := secretSession(id, makers[name], run)
			e.put(demoFolder, id+".jsonl", b.bytes())
			sessions = append(sessions, sessionInfo{id: id, typ: name, run: run, leaks: leaks})
		}
	}

	if _, err := c.Sync(context.Background(), SyncFull); err != nil {
		t.Fatalf("Sync: %v", err)
	}

	for _, s := range sessions {
		t.Run(s.id, func(t *testing.T) {
			it := e.item(s.id)
			segs := e.segments(it.ID)
			if len(segs) == 0 {
				t.Fatal("no segments stored")
			}
			if s.run {
				found := false
				for _, g := range segs {
					found = found || g.Kind == kindRun
				}
				if !found {
					t.Errorf("no segment of kind %q: the run digest path is not tested", kindRun)
				}
			}
			for _, leak := range s.leaks {
				if strings.Contains(it.Title, leak) {
					t.Errorf("secret value (type %s) left in items.title %q", s.typ, it.Title)
				}
				if strings.Contains(it.MetaJSON, leak) {
					t.Errorf("secret value (type %s) left in items.meta_json %q", s.typ, it.MetaJSON)
				}
				for _, g := range segs {
					if strings.Contains(g.Text, leak) {
						t.Errorf("secret value (type %s) left in segments.text of segment %d (kind %s)", s.typ, g.Seq, g.Kind)
					}
				}
			}
			for _, g := range segs {
				marks := len(redactMarkerRe.FindAllStringIndex(g.Text, -1))
				if marks == 0 {
					t.Errorf("segment %d: no redaction marker in the text", g.Seq)
				}
				if g.Redactions != marks {
					t.Errorf("segment %d: redactions = %d, want %d (markers in the text)", g.Seq, g.Redactions, marks)
				}
			}
		})
	}

	logs := rec.String()
	for _, s := range sessions {
		for _, leak := range s.leaks {
			if strings.Contains(logs, leak) {
				t.Errorf("secret value (type %s, session %s) left in the log output", s.typ, s.id)
			}
		}
	}
}

// TestSyncWorktreeSecretsLeaveNoTraceInProjects (SC-005) collects sessions from a
// Claude Code worktree and a herdr worktree whose name and sub-folder are
// secrets, then checks that no projects row holds a secret and that the
// sessions go to the main projects.
//
// @created-by T014
// @spec FR-001, FR-002, SC-005
func TestSyncWorktreeSecretsLeaveNoTraceInProjects(t *testing.T) {
	const home = `C:\Users\alex`
	e := resolveEnv(t, home)
	e.lowFilter()
	e.c.opts.ProjectRules = store.ProjectRules{Home: home}

	// Secrets are built at run time, never written as one literal.
	nameClaude, subClaude := secretToken(40, secAlnum), "ghp_"+secretToken(36, secAlnum)
	nameHerdr, subHerdr := secretToken(40, secAlnum), "glpat-"+secretToken(24, secURLSafe)
	leaks := []string{nameClaude, subClaude, nameHerdr, subHerdr}

	sessions := []struct{ id, cwd, wantSlug string }{
		{"sess-wt-claude", `C:\Projects\stargazer\.claude\worktrees\` + nameClaude + `\` + subClaude, "stargazer"},
		{"sess-wt-herdr", home + `\.herdr\worktrees\acme-b2c\` + nameHerdr + `\` + subHerdr, "acme-b2c"},
	}
	for _, s := range sessions {
		e.put(demoFolder, s.id+".jsonl", newSession(s.id, s.cwd, fixtureStart()).
			userText("first").assistantText("ok").bytes())
	}
	e.syncFull()

	all, err := e.store.ListProjects(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range all {
		for _, leak := range leaks {
			for field, value := range map[string]string{"slug": p.Slug, "name": p.Name, "local_path": p.LocalPath} {
				if strings.Contains(value, leak) {
					t.Errorf("secret value left in projects.%s %q (project %d)", field, value, p.ID)
				}
			}
		}
	}
	for _, s := range sessions {
		if _, ok := projectBySlug(t, e, s.wantSlug); !ok {
			t.Errorf("%s: project %q not created", s.id, s.wantSlug)
		}
	}
}
