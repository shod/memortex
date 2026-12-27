package panel

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/shod/memortex/internal/config"
)

// Tests of "memortex-panel open" (contracts/cli.md open, 008 panel-open.md).
// The process start and the URL open are package variables; every test
// replaces them. No test binds a fixed port: httptest picks one.
//
// @created-by T017
// @spec FR-004, FR-005, FR-006

// openRig is one test setup: a data folder, a panel server and fakes for the
// process start and the browser.
type openRig struct {
	t       *testing.T
	dataDir string
	secret  string
	auth    *authStore
	srv     *httptest.Server

	mu         sync.Mutex
	codePosts  int
	startCalls [][]string
	opened     []string
}

// newOpenRig builds the rig. The server runs but is not announced yet: call
// announce to write panel.json and panel.secret.
func newOpenRig(t *testing.T) *openRig {
	t.Helper()
	r := &openRig{t: t, dataDir: t.TempDir(), secret: testSecret(43)}
	r.auth = newAuthStore(time.Now)
	h := Handler(Deps{Backend: newFakeBackend(), Now: time.Now, Secret: r.secret, Auth: r.auth})
	r.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.Method == http.MethodPost && req.URL.Path == "/_login-code" {
			r.mu.Lock()
			r.codePosts++
			r.mu.Unlock()
		}
		h.ServeHTTP(w, req)
	}))
	t.Cleanup(r.srv.Close)

	oldStart, oldOpen, oldWait, oldPoll := startDetached, openURL, openWait, openPoll
	t.Cleanup(func() { startDetached, openURL, openWait, openPoll = oldStart, oldOpen, oldWait, oldPoll })
	openWait, openPoll = 500*time.Millisecond, 5*time.Millisecond
	startDetached = func(argv []string) error {
		r.recordStart(argv)
		return nil
	}
	openURL = func(u string) error {
		r.recordOpen(u)
		return nil
	}
	return r
}

func (r *openRig) recordStart(argv []string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.startCalls = append(r.startCalls, append([]string(nil), argv...))
}

func (r *openRig) recordOpen(u string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.opened = append(r.opened, u)
}

// addr is the host:port of the test server.
func (r *openRig) addr() string { return strings.TrimPrefix(r.srv.URL, "http://") }

// announce writes panel.secret and panel.json like "serve" does.
func (r *openRig) announce() {
	r.t.Helper()
	info, err := json.Marshal(map[string]any{"addr": r.addr(), "pid": os.Getpid(), "started_at": time.Now().UTC().Format(time.RFC3339)})
	if err != nil {
		r.t.Error(err)
		return
	}
	if err := os.WriteFile(config.PanelSecretPath(r.dataDir), []byte(r.secret), 0o600); err != nil {
		r.t.Error(err)
		return
	}
	if err := os.WriteFile(config.PanelInfoPath(r.dataDir), append(info, '\n'), 0o600); err != nil {
		r.t.Error(err)
	}
}

func (r *openRig) options() openOptions {
	return openOptions{Exe: filepath.Join(r.dataDir, "memortex-panel"), ConfigPath: filepath.Join(r.dataDir, "config.toml"), DataDir: r.dataDir}
}

// run calls runOpen and returns the exit code and the stderr text.
func (r *openRig) run() (int, string) {
	r.t.Helper()
	var stderr bytes.Buffer
	code := runOpen(r.options(), &stderr)
	return code, stderr.String()
}

// snapshot returns copies of the recorded calls.
func (r *openRig) snapshot() (posts int, starts [][]string, opened []string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.codePosts, append([][]string(nil), r.startCalls...), append([]string(nil), r.opened...)
}

// loginURLRe matches the URL that open must pass to the browser.
func loginURLRe(addr string) *regexp.Regexp {
	return regexp.MustCompile(`^http://` + regexp.QuoteMeta(addr) + `/login\?c=([A-Za-z0-9_-]{43})$`)
}

// oneLine reports whether text is exactly one non-empty line.
func oneLine(text string) bool {
	trimmed := strings.TrimRight(text, "\n")
	return trimmed != "" && !strings.Contains(trimmed, "\n")
}

// assertNoLeak fails when stderr shows a secret or a login code.
func assertNoLeak(t *testing.T, stderr string, secrets ...string) {
	t.Helper()
	for _, s := range secrets {
		if s != "" && strings.Contains(stderr, s) {
			t.Errorf("stderr contains a secret value: %q", stderr)
		}
	}
	if stderr != "" && !oneLine(stderr) {
		t.Errorf("stderr has more than one line: %q", stderr)
	}
}

func TestOpen_RunningServerIsReused(t *testing.T) {
	r := newOpenRig(t)
	r.announce()

	code, stderr := r.run()

	posts, starts, opened := r.snapshot()
	if code != 0 {
		t.Fatalf("exit = %d, want 0 (stderr %q)", code, stderr)
	}
	if len(starts) != 0 {
		t.Errorf("serve started %d times, want 0", len(starts))
	}
	if posts != 1 {
		t.Errorf("POST /_login-code count = %d, want 1", posts)
	}
	if len(opened) != 1 {
		t.Fatalf("OpenURL calls = %d, want 1", len(opened))
	}
	m := loginURLRe(r.addr()).FindStringSubmatch(opened[0])
	if m == nil {
		t.Fatalf("opened URL %q does not match http://<addr>/login?c=<code>", opened[0])
	}
	if !r.auth.redeem(m[1]) {
		t.Error("the code in the opened URL is not a fresh login code of the server")
	}
	assertNoLeak(t, stderr, r.secret, m[1])
}

func TestOpen_StartsServerWhenNoneRuns(t *testing.T) {
	r := newOpenRig(t)
	// The fake process start brings the server up later, like a real "serve".
	startDetached = func(argv []string) error {
		r.recordStart(argv)
		go func() {
			time.Sleep(30 * time.Millisecond)
			r.announce()
		}()
		return nil
	}

	code, stderr := r.run()

	posts, starts, opened := r.snapshot()
	if code != 0 {
		t.Fatalf("exit = %d, want 0 (stderr %q)", code, stderr)
	}
	if len(starts) != 1 {
		t.Fatalf("serve started %d times, want 1", len(starts))
	}
	o := r.options()
	want := []string{o.Exe, "serve", "--config", o.ConfigPath, "--data-dir", o.DataDir}
	if strings.Join(starts[0], "\x00") != strings.Join(want, "\x00") {
		t.Errorf("serve argv = %q, want %q", starts[0], want)
	}
	if posts != 1 {
		t.Errorf("POST /_login-code count = %d, want 1", posts)
	}
	if len(opened) != 1 {
		t.Fatalf("OpenURL calls = %d, want 1", len(opened))
	}
	m := loginURLRe(r.addr()).FindStringSubmatch(opened[0])
	if m == nil {
		t.Fatalf("opened URL %q does not match http://<addr>/login?c=<code>", opened[0])
	}
	assertNoLeak(t, stderr, r.secret, m[1])
}

func TestOpen_StaleInfoStartsServer(t *testing.T) {
	r := newOpenRig(t)
	// panel.json from a dead server: it names a closed address.
	stale := newOpenRig(t)
	stale.secret = r.secret
	stale.announce()
	stale.srv.Close()
	r.dataDir = stale.dataDir
	openURL = func(u string) error { r.recordOpen(u); return nil } // the second rig replaced this seam
	startDetached = func(argv []string) error {
		r.recordStart(argv)
		r.announce() // the new server overwrites panel.json
		return nil
	}

	code, stderr := r.run()

	_, starts, opened := r.snapshot()
	if code != 0 {
		t.Fatalf("exit = %d, want 0 (stderr %q)", code, stderr)
	}
	if len(starts) != 1 {
		t.Errorf("serve started %d times, want 1", len(starts))
	}
	if len(opened) != 1 {
		t.Errorf("OpenURL calls = %d, want 1", len(opened))
	}
	assertNoLeak(t, stderr, r.secret)
}

func TestOpen_ServerDoesNotComeUp(t *testing.T) {
	r := newOpenRig(t) // never announced: panel.json never appears
	openWait = 60 * time.Millisecond

	code, stderr := r.run()

	_, starts, opened := r.snapshot()
	if code != 1 {
		t.Errorf("exit = %d, want 1", code)
	}
	if len(starts) != 1 {
		t.Errorf("serve started %d times, want 1", len(starts))
	}
	if len(opened) != 0 {
		t.Errorf("OpenURL called %d times, want 0", len(opened))
	}
	if !oneLine(stderr) {
		t.Errorf("stderr = %q, want exactly one line", stderr)
	}
	assertNoLeak(t, stderr, r.secret)
}

func TestOpen_StartFailure(t *testing.T) {
	r := newOpenRig(t)
	startDetached = func([]string) error { return errors.New("cannot start") }

	code, stderr := r.run()

	_, _, opened := r.snapshot()
	if code != 1 {
		t.Errorf("exit = %d, want 1", code)
	}
	if len(opened) != 0 {
		t.Errorf("OpenURL called %d times, want 0", len(opened))
	}
	if !oneLine(stderr) {
		t.Errorf("stderr = %q, want exactly one line", stderr)
	}
	assertNoLeak(t, stderr, r.secret)
}

func TestOpen_BrowserErrorExitsOne(t *testing.T) {
	r := newOpenRig(t)
	r.announce()
	var seenURL string
	openURL = func(u string) error {
		seenURL = u
		return errors.New("no browser for " + u) // a careless error text must not reach stderr
	}

	code, stderr := r.run()

	if code != 1 {
		t.Errorf("exit = %d, want 1", code)
	}
	if !oneLine(stderr) {
		t.Errorf("stderr = %q, want exactly one line", stderr)
	}
	m := loginURLRe(r.addr()).FindStringSubmatch(seenURL)
	if m == nil {
		t.Fatalf("OpenURL got %q, want a login URL", seenURL)
	}
	assertNoLeak(t, stderr, r.secret, m[1])
}
