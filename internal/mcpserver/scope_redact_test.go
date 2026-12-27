package mcpserver

import (
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/shod/memortex/internal/store"
)

// redactSecrets holds the secret strings of the masking test. They are built at run time, from
// parts, so the source file holds no literal token or credential. Each one is a form that
// pkg/redact masks (the rules are tested in that package; the mcpserver package must not
// import it).
//
// @created-by T047
type redactSecrets struct {
	githubToken string // a GitHub token form
	awsKey      string // an AWS access key form
	urlPassword string // the password part of a URL credential
	bundleKey   string // the value of a key named like a secret in a bundle problem
}

// newRedactSecrets returns the secrets of the test.
//
// @created-by T047
func newRedactSecrets() redactSecrets {
	return redactSecrets{
		githubToken: "ghp_" + strings.Repeat("aB3dE5fG7h", 3) + "aB3dE5",
		awsKey:      "AKIA" + "IOSFODNN7" + "EXAMPLE",
		urlPassword: "s3cr" + "etPass" + "word99",
		bundleKey:   "hunter2" + "-bundle-" + "value",
	}
}

// all returns every raw secret string.
//
// @created-by T047
func (r redactSecrets) all() []string {
	return []string{r.githubToken, r.awsKey, r.urlPassword, r.bundleKey}
}

// redactEnv is a server over the scope fixture with a bundle problem that holds secrets, the fake
// resolvers of the explain tests, a fake daemon and a debug logger.
//
// @created-by T047
type redactEnv struct {
	cs     *mcp.ClientSession
	daemon *usageFake
	log    *syncBuffer
	stderr *syncBuffer
	sec    redactSecrets
}

// maskedOriginResolver is a source resolver that follows the contract of WithSourceResolver: the
// root and the origin it returns are already masked, as the scope tables hold them. A path that
// holds a secret gives an origin with the marker, never with the raw value.
//
// @created-by T047
func maskedOriginResolver(path string) (root, origin string, ok bool) {
	if strings.Contains(path, "/repos/") {
		return "/w", "github.com/[REDACTED:github_token]", true
	}
	return fakeSourceResolver(path)
}

// newRedactEnv seeds the fixture, stores an invalid bundle with problems that carry the secrets
// and starts a server with the given profile.
//
// @created-by T047
func newRedactEnv(t *testing.T, profile Profile) *redactEnv {
	t.Helper()
	st := newStore(t)
	fx := seedScopeFixture(t, st)
	seedScopeProjectCards(t, st, fx)
	sec := newRedactSecrets()

	repos, err := st.ListScopeRepos(t.Context())
	if err != nil {
		t.Fatalf("ListScopeRepos: %v", err)
	}
	targets := make([]store.ScopeTarget, 0, len(repos))
	for _, r := range repos {
		targets = append(targets, store.ScopeTarget{ID: r.ID, Origin: r.Origin, Scope: "personal", Reason: "no match"})
	}
	_, err = st.ApplyScope(t.Context(), store.ScopeInput{
		BundleState: "invalid",
		BundlePath:  "/w/" + sec.githubToken + "/bundle.yaml",
		Message:     "cannot read bundle: token " + sec.awsKey,
		Problems: []store.ScopeProblem{
			{File: "/w/" + sec.githubToken + "/bundle.yaml", Line: 3, Column: 1, Message: "password: " + sec.bundleKey},
			{File: "bundle.yaml", Line: 4, Column: 2, Message: "bad url https://user:" + sec.urlPassword + "@host/x.git"},
		},
		Repos: targets,
	})
	if err != nil {
		t.Fatalf("ApplyScope: %v", err)
	}

	env := &redactEnv{daemon: &usageFake{fakeDaemon: &fakeDaemon{}}, log: &syncBuffer{}, stderr: &syncBuffer{}, sec: sec}
	logger := slog.New(slog.NewTextHandler(env.log, &slog.HandlerOptions{Level: slog.LevelDebug}))
	env.cs = connectWith(t, st,
		WithClock(func() time.Time { return fx.Clock }),
		WithProfile(profile),
		WithSourceResolver(maskedOriginResolver),
		WithOriginNormalizer(func(u string) string {
			if i := strings.LastIndex(u, "@"); i >= 0 {
				return "github.com/" + u[i+1:]
			}
			return fakeOriginNormalizer(u)
		}),
		WithAllowlistMatcher(fakeAllowlistMatcher),
		WithDaemon(env.daemon),
		WithLogger(logger),
		WithStderr(env.stderr),
	)
	return env
}

// redactCalls are the calls that carry a secret in the input or read a bundle problem with a secret.
//
// @created-by T047
func redactCalls(sec redactSecrets) []leakCall {
	urlCred := "https://user:" + sec.urlPassword + "@host/x.git"
	return []leakCall{
		{"explain_scope", map[string]any{"path": "/w/" + sec.githubToken + "/repo"}},
		{"explain_scope", map[string]any{"path": "/w/" + sec.awsKey + "/repo/file.md"}},
		{"explain_scope", map[string]any{"path": "/w/repos/" + sec.githubToken}},
		{"explain_scope", map[string]any{"path": "/w/repos/" + sec.awsKey, "scope": "all"}},
		{"explain_scope", map[string]any{"url": urlCred}},
		{"explain_scope", map[string]any{"url": urlCred, "scope": "all"}},
		{"explain_scope", map[string]any{"url": "https://" + sec.githubToken + "@github.com/acme/kb.git"}},
		{"explain_scope", map[string]any{"card_id": 1}},
		{"list_sources", map[string]any{}},
		{"list_sources", map[string]any{"scope": "all", "limit": 200}},
		{"search", map[string]any{"query": "deploy", "scope": "all"}},
		{"get_card", map[string]any{"id": 999999}},
	}
}

// TestScopeRedactReplyLogAndStderr calls the scope tools with secrets in the path and URL and with
// a bundle problem that holds secrets, under a team ceiling and under no ceiling. No raw secret may
// appear in a reply (text, structured content or error), in a failure report to the daemon, in the
// server log or on stderr (FR-035).
//
// @created-by T047
// @spec FR-035
func TestScopeRedactReplyLogAndStderr(t *testing.T) {
	profiles := map[string]Profile{
		"team": {Name: "redact-team", MaxScope: scopeTeam, DefaultScope: scopeTeam},
		"all":  {Name: "redact-all", MaxScope: "all", DefaultScope: "all"},
	}
	for name, profile := range profiles {
		t.Run(name, func(t *testing.T) {
			env := newRedactEnv(t, profile)
			for _, c := range redactCalls(env.sec) {
				rep := leakInvoke(t, env.cs, c)
				for _, s := range env.sec.all() {
					if strings.Contains(rep.all, s) {
						t.Errorf("%s %v: the reply holds the raw secret %q:\n%s", c.tool, c.args, s, rep.all)
					}
				}
			}
			// The failure reports and usage posts go out in the background.
			time.Sleep(300 * time.Millisecond)

			var record strings.Builder
			for _, f := range env.daemon.reports() {
				record.WriteString(f.Tool + " " + f.Error + "\n")
			}
			for _, p := range env.daemon.received() {
				record.WriteString(p.Tool + "\n")
			}
			record.WriteString(env.log.String())
			record.WriteString(env.stderr.String())
			for _, s := range env.sec.all() {
				if strings.Contains(record.String(), s) {
					t.Errorf("the session record (failure reports, usage, log, stderr) holds the raw secret %q:\n%s",
						s, record.String())
				}
			}
		})
	}
}

// TestScopeRedactOriginKeepsMarker checks the one reply field that can echo collected text: the
// origin of explain_scope. The resolver gives a masked origin for a path with a token; the reply
// keeps the marker and does not add the raw token from the input (FR-035).
//
// @created-by T047
// @spec FR-035
func TestScopeRedactOriginKeepsMarker(t *testing.T) {
	env := newRedactEnv(t, Profile{Name: "redact-all", MaxScope: "all", DefaultScope: "all"})
	rep := leakInvoke(t, env.cs, leakCall{"explain_scope", map[string]any{
		"path": "/w/repos/" + env.sec.githubToken, "scope": "all",
	}})
	if strings.Contains(rep.all, env.sec.githubToken) {
		t.Fatalf("the reply holds the raw token: %s", rep.all)
	}
	if !strings.Contains(rep.structured, "[REDACTED:github_token]") {
		t.Errorf("the origin of the reply lost the redact marker: %s", rep.all)
	}
}
