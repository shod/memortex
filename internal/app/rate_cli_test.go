package app

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/pkg/apiproto"
)

// rateFake is a fake daemon API for POST /feedback. It records the requests.
type rateFake struct {
	mu     sync.Mutex
	got    []apiproto.FeedbackRequest
	status int
	body   any
}

// rateServer starts the fake API and writes its address to the run file of cfg.
func rateServer(t *testing.T, cfg config.Config, status int, body any) *rateFake {
	t.Helper()
	f := &rateFake{status: status, body: body}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/feedback" || r.Method != http.MethodPost {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("Authorization") != "Bearer tok-test" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		var req apiproto.FeedbackRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		f.mu.Lock()
		f.got = append(f.got, req)
		f.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(f.status)
		_ = json.NewEncoder(w).Encode(f.body)
	}))
	t.Cleanup(srv.Close)
	writeDaemonRunJSON(t, cfg, strings.TrimPrefix(srv.URL, "http://"))
	return f
}

func (f *rateFake) requests() []apiproto.FeedbackRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]apiproto.FeedbackRequest(nil), f.got...)
}

// runRateCLI parses the flags and runs rateCommand against the daemon of cfg.
func runRateCLI(t *testing.T, cfg config.Config, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	fs := flag.NewFlagSet("rate", flag.ContinueOnError)
	fs.SetOutput(&bytes.Buffer{})
	registerRateFlags(fs)
	if err := fs.Parse(args); err != nil {
		t.Fatalf("parse flags: %v", err)
	}
	var out, errOut bytes.Buffer
	env := cmdEnv{Stdout: &out, Stderr: &errOut, Getenv: func(string) string { return "" }, Config: cfg, Flags: fs}
	code = rateCommand(context.Background(), env, fs.Args())
	return code, out.String(), errOut.String()
}

// TestRateCommandSaved checks the text, the exit code and the request of a new mark.
//
// @created-by T026
func TestRateCommandSaved(t *testing.T) {
	cfg := daemonLayout(t)
	f := rateServer(t, cfg, http.StatusOK, apiproto.FeedbackAnswer{CardID: 42, Useful: 1, Wrong: 3})

	code, stdout, stderr := runRateCLI(t, cfg, "--reason", "old fact", "42", "wrong")

	if code != ExitOK {
		t.Fatalf("exit = %d, want 0; stderr %q", code, stderr)
	}
	if want := "Card 42 marked wrong (useful 1, wrong 3).\n"; stdout != want {
		t.Errorf("stdout = %q, want %q", stdout, want)
	}
	want := apiproto.FeedbackRequest{CardID: 42, Verdict: "wrong", Reason: "old fact", Source: "user", Client: "cli"}
	if got := f.requests(); len(got) != 1 || got[0] != want {
		t.Errorf("requests = %+v, want [%+v]", got, want)
	}
}

// TestRateCommandUseful checks a useful mark without a reason.
//
// @created-by T026
func TestRateCommandUseful(t *testing.T) {
	cfg := daemonLayout(t)
	f := rateServer(t, cfg, http.StatusOK, apiproto.FeedbackAnswer{CardID: 7, Useful: 2, Wrong: 0})

	code, stdout, stderr := runRateCLI(t, cfg, "7", "useful")

	if code != ExitOK {
		t.Fatalf("exit = %d, want 0; stderr %q", code, stderr)
	}
	if want := "Card 7 marked useful (useful 2, wrong 0).\n"; stdout != want {
		t.Errorf("stdout = %q, want %q", stdout, want)
	}
	want := apiproto.FeedbackRequest{CardID: 7, Verdict: "useful", Source: "user", Client: "cli"}
	if got := f.requests(); len(got) != 1 || got[0] != want {
		t.Errorf("requests = %+v, want [%+v]", got, want)
	}
}

// TestRateCommandDuplicate checks that a duplicate mark prints its text and exits 0.
//
// @created-by T026
func TestRateCommandDuplicate(t *testing.T) {
	cfg := daemonLayout(t)
	rateServer(t, cfg, http.StatusOK, apiproto.FeedbackAnswer{CardID: 42, Duplicate: true, Useful: 1, Wrong: 3})

	code, stdout, stderr := runRateCLI(t, cfg, "42", "wrong")

	if code != ExitOK {
		t.Fatalf("exit = %d, want 0; stderr %q", code, stderr)
	}
	if want := "Card 42: already marked wrong in the last 10 minutes.\n"; stdout != want {
		t.Errorf("stdout = %q, want %q", stdout, want)
	}
}

// TestRateCommandBadArgs checks exit 2 with the usage line and no daemon call.
//
// @created-by T026
func TestRateCommandBadArgs(t *testing.T) {
	cases := map[string][]string{
		"none":          {},
		"id only":       {"42"},
		"bad verdict":   {"42", "maybe"},
		"id not number": {"abc", "wrong"},
		"zero id":       {"0", "wrong"},
		"negative id":   {"--", "-5", "wrong"},
		"extra word":    {"42", "wrong", "now"},
	}
	for name, args := range cases {
		t.Run(name, func(t *testing.T) {
			cfg := daemonLayout(t)
			f := rateServer(t, cfg, http.StatusOK, apiproto.FeedbackAnswer{CardID: 42})

			code, stdout, stderr := runRateCLI(t, cfg, args...)

			if code != ExitUsage {
				t.Errorf("exit = %d, want %d; stderr %q", code, ExitUsage, stderr)
			}
			if !strings.Contains(stderr, "usage: memortex rate") {
				t.Errorf("stderr = %q, want the usage line", stderr)
			}
			if stdout != "" || len(f.requests()) != 0 {
				t.Errorf("stdout %q, requests %v; want nothing", stdout, f.requests())
			}
		})
	}
}

// TestRateCommandNotFound checks exit 1 and a stderr message for an unknown card.
//
// @created-by T026
func TestRateCommandNotFound(t *testing.T) {
	cfg := daemonLayout(t)
	rateServer(t, cfg, http.StatusNotFound,
		apiproto.ErrorBody{Error: apiproto.APIError{Code: apiproto.CodeNotFound, Message: "card 42 not found"}})

	code, stdout, stderr := runRateCLI(t, cfg, "42", "wrong")

	if code != ExitFailure {
		t.Errorf("exit = %d, want %d", code, ExitFailure)
	}
	if !strings.Contains(stderr, "42") || !strings.Contains(stderr, "not found") {
		t.Errorf("stderr = %q, want a message with the card id and %q", stderr, "not found")
	}
	if stdout != "" {
		t.Errorf("stdout = %q, want empty", stdout)
	}
}

// TestRateCommandDaemonDown checks exit 1 and a stderr message when no daemon runs.
//
// @created-by T026
func TestRateCommandDaemonDown(t *testing.T) {
	cfg := daemonLayout(t) // no run file: the daemon is not running

	code, stdout, stderr := runRateCLI(t, cfg, "42", "wrong")

	if code != ExitFailure {
		t.Errorf("exit = %d, want %d", code, ExitFailure)
	}
	if !strings.Contains(stderr, "daemon") || strings.Contains(stderr, "not implemented") {
		t.Errorf("stderr = %q, want a message that the daemon does not run", stderr)
	}
	if stdout != "" {
		t.Errorf("stdout = %q, want empty", stdout)
	}
}

// TestRateCommandAPIError checks exit 1 and a stderr message for an API error.
//
// @created-by T026
func TestRateCommandAPIError(t *testing.T) {
	cfg := daemonLayout(t)
	rateServer(t, cfg, http.StatusInternalServerError,
		apiproto.ErrorBody{Error: apiproto.APIError{Code: apiproto.CodeInternal, Message: "boom"}})

	code, stdout, stderr := runRateCLI(t, cfg, "42", "wrong")

	if code != ExitFailure {
		t.Errorf("exit = %d, want %d", code, ExitFailure)
	}
	if !strings.Contains(stderr, "internal") || strings.Contains(stderr, "not implemented") {
		t.Errorf("stderr = %q, want the API error code", stderr)
	}
	if stdout != "" {
		t.Errorf("stdout = %q, want empty", stdout)
	}
}

// TestRateCommandBadRequestShowsFields checks that a 400 answer prints the field
// problems, not an "API is not available" message.
//
// @created-by T032
func TestRateCommandBadRequestShowsFields(t *testing.T) {
	cfg := daemonLayout(t)
	rateServer(t, cfg, http.StatusBadRequest, apiproto.ErrorBody{Error: apiproto.APIError{
		Code: apiproto.CodeBadRequest, Message: "bad",
		Fields: []apiproto.FieldProblem{{Name: "reason", Problem: "longer than 500 characters"}},
	}})

	code, _, stderr := runRateCLI(t, cfg, "42", "wrong")

	if code != ExitFailure {
		t.Errorf("exit = %d, want %d", code, ExitFailure)
	}
	if !strings.Contains(stderr, "reason: longer than 500 characters") || strings.Contains(stderr, "not available") {
		t.Errorf("stderr = %q, want the field problem", stderr)
	}
}

// TestRateCommandReasonAfterArgs checks that --reason works after the positional
// words (the order of contracts/cli.md) and in the --reason=value form.
//
// @created-by T032
func TestRateCommandReasonAfterArgs(t *testing.T) {
	cases := map[string][]string{
		"after args":  {"42", "wrong", "--reason", "old fact"},
		"equals form": {"42", "wrong", "--reason=old fact"},
		"single dash": {"42", "wrong", "-reason", "old fact"},
	}
	for name, args := range cases {
		t.Run(name, func(t *testing.T) {
			cfg := daemonLayout(t)
			f := rateServer(t, cfg, http.StatusOK, apiproto.FeedbackAnswer{CardID: 42, Wrong: 1})

			code, _, stderr := runRateCLI(t, cfg, args...)

			if code != ExitOK {
				t.Fatalf("exit = %d, want 0; stderr %q", code, stderr)
			}
			want := apiproto.FeedbackRequest{CardID: 42, Verdict: "wrong", Reason: "old fact", Source: "user", Client: "cli"}
			if got := f.requests(); len(got) != 1 || got[0] != want {
				t.Errorf("requests = %+v, want [%+v]", got, want)
			}
		})
	}
}

// TestRateRegistered checks that the command is in the table.
//
// @created-by T032
func TestRateRegistered(t *testing.T) {
	for _, c := range commands() {
		if c.name == "rate" {
			if !c.needsConfig || c.run == nil || c.flags == nil {
				t.Errorf("rate entry is incomplete: %+v", c)
			}
			return
		}
	}
	t.Error("rate is not in the command table")
}
