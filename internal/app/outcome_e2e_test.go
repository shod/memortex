package app

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	_ "modernc.org/sqlite" // pure-Go SQLite driver, for the llm_calls count

	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/store"
)

// outcomeDaemonDownText is the exact text of the not-running error.
const outcomeDaemonDownText = "the memortex daemon does not run; start it. The outcome was not saved"

// fakeGitHubToken builds a token-shaped value at run time, so that no literal
// token sits in the source file.
//
// @created-by T046
// @spec FR-044
func fakeGitHubToken() string {
	const alnum = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	var b strings.Builder
	b.WriteString("gh" + "p_")
	for i := range 36 {
		b.WriteByte(alnum[(i*7+3)%len(alnum)])
	}
	return b.String()
}

// callText calls an MCP tool and returns the first text and the error flag.
//
// @created-by T046
func callText(t *testing.T, cs *mcp.ClientSession, name string, args map[string]any) (string, bool) {
	t.Helper()
	res, err := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("CallTool %s: %v", name, err)
	}
	if len(res.Content) == 0 {
		t.Fatalf("CallTool %s: no content", name)
	}
	tc, ok := res.Content[0].(*mcp.TextContent)
	if !ok {
		t.Fatalf("CallTool %s: content is %T, want text", name, res.Content[0])
	}
	return tc.Text, res.IsError
}

// countLLMCalls returns the number of llm_calls rows of the database.
//
// @created-by T046
// @spec SC-007
func countLLMCalls(t *testing.T, dataDir string) int {
	t.Helper()
	db, err := sql.Open("sqlite", rawStoreDSN(config.StorePath(dataDir)))
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	defer func() { _ = db.Close() }()
	var n int
	if err := db.QueryRowContext(t.Context(), "SELECT COUNT(*) FROM llm_calls").Scan(&n); err != nil {
		t.Fatalf("count llm_calls: %v", err)
	}
	return n
}

// countCards returns the number of cards of the database.
//
// @created-by T046
func countCards(t *testing.T, dataDir string) int {
	t.Helper()
	st, err := store.Open(t.Context(), config.StorePath(dataDir), store.ReadOnly)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer func() { _ = st.Close() }()
	c, err := st.Status(t.Context())
	if err != nil {
		t.Fatalf("status: %v", err)
	}
	return c.CardsTotal
}

// TestRecordOutcomeEndToEnd runs the whole loop: the daemon runtime with the
// API on a free port, an in-memory MCP client, record_outcome with a secret in
// the summary, search_context, get_card, a duplicate call, no LLM call, and the
// not-running error after the daemon stops.
//
// @created-by T046
// @spec FR-040
// @spec FR-041
// @spec FR-044
// @spec FR-045
// @spec SC-003
// @spec SC-007
func TestRecordOutcomeEndToEnd(t *testing.T) {
	if testing.Short() {
		t.Skip("end-to-end test starts the daemon runtime")
	}
	cfg := apiTestConfig(t, loopbackPort(t))
	token := fakeGitHubToken()

	runCtx, cancelRun := context.WithCancel(t.Context())
	defer cancelRun()
	var stderr bytes.Buffer
	done := make(chan int, 1)
	ready := make(chan struct{}, 1)
	hooks := &runHooks{tick: 20 * time.Millisecond, afterReady: func(*slog.Logger) { ready <- struct{}{} }}
	go func() { done <- runDaemonWith(runCtx, cfg, &stderr, hooks) }()
	select {
	case <-ready:
	case code := <-done:
		t.Fatalf("runDaemon returned %d before ready\nstderr: %s", code, stderr.String())
	case <-time.After(10 * time.Second):
		t.Fatal("daemon was not ready within 10s")
	}
	stopped := false
	stopDaemon := func() {
		if stopped {
			return
		}
		stopped = true
		cancelRun()
		select {
		case code := <-done:
			if code != ExitOK {
				t.Fatalf("daemon exit code = %d, want 0\nstderr: %s", code, stderr.String())
			}
		case <-time.After(10 * time.Second):
			t.Fatal("daemon did not stop within 10s")
		}
	}
	t.Cleanup(stopDaemon)

	srv := newMCPServer(cfg)
	st, ct := mcp.NewInMemoryTransports()
	srvCtx, stopSrv := context.WithCancel(t.Context())
	srvDone := make(chan struct{})
	go func() {
		defer close(srvDone)
		_ = srv.Run(srvCtx, st)
	}()
	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "1"}, nil)
	cs, err := client.Connect(t.Context(), ct, nil)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	// Close the session and the server (it closes its store) before the temp
	// folder is removed. Cleanups run last in, first out.
	t.Cleanup(func() {
		_ = cs.Close()
		stopSrv()
		<-srvDone
	})

	raw, err := os.ReadFile("../outcome/testdata/valid.json")
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	args := decodeOutcomeArgs(t, raw)
	args["summary"] = "Feature 031: daily card screen done. Key " + token

	llmBefore := countLLMCalls(t, cfg.DataDir)

	text, isErr := callText(t, cs, "record_outcome", args)
	if isErr || !strings.HasPrefix(text, "Outcome recorded for stargazer: outcome card #") {
		t.Fatalf("first record_outcome = %q (error %v)", text, isErr)
	}
	cardsAfterFirst := countCards(t, cfg.DataDir)
	if cardsAfterFirst != 3 {
		t.Fatalf("cards after the first call = %d, want 3 (outcome + 2 decisions)", cardsAfterFirst)
	}

	// SC-003: the outcome card is found by a summary word within 5 s.
	deadline := time.Now().Add(5 * time.Second)
	var found string
	for {
		found, isErr = callText(t, cs, "search_context", map[string]any{"query": "daily card screen"})
		if !isErr && strings.Contains(found, "daily card screen") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("search_context did not find the outcome card within 5s; last text: %q", found)
		}
		time.Sleep(100 * time.Millisecond)
	}

	card, isErr := callText(t, cs, "get_card", map[string]any{"id": firstCardID(t, text)})
	if isErr {
		t.Fatalf("get_card failed: %q", card)
	}
	if !strings.Contains(card, "[REDACTED:") {
		t.Fatalf("get_card text has no [REDACTED: marker: %q", card)
	}
	if strings.Contains(card, token) {
		t.Fatalf("get_card text holds the token")
	}

	dup, isErr := callText(t, cs, "record_outcome", args)
	if isErr || !strings.HasPrefix(dup, "This outcome is already recorded for stargazer: outcome card #") {
		t.Fatalf("second record_outcome = %q (error %v)", dup, isErr)
	}
	if n := countCards(t, cfg.DataDir); n != cardsAfterFirst {
		t.Fatalf("cards after the duplicate = %d, want %d", n, cardsAfterFirst)
	}

	// SC-007: the outcome path never calls an LLM.
	if n := countLLMCalls(t, cfg.DataDir); n != llmBefore {
		t.Fatalf("llm_calls rows = %d, want %d (no new rows)", n, llmBefore)
	}

	stopDaemon()
	down, isErr := callText(t, cs, "record_outcome", args)
	if !isErr || down != outcomeDaemonDownText {
		t.Fatalf("record_outcome after stop = %q (error %v), want %q", down, isErr, outcomeDaemonDownText)
	}
	if n := countCards(t, cfg.DataDir); n != cardsAfterFirst {
		t.Fatalf("cards after the stop = %d, want %d", n, cardsAfterFirst)
	}
}

// decodeOutcomeArgs decodes the outcome JSON fixture into tool arguments.
//
// @created-by T046
func decodeOutcomeArgs(t *testing.T, raw []byte) map[string]any {
	t.Helper()
	var args map[string]any
	if err := json.Unmarshal(raw, &args); err != nil {
		t.Fatalf("decode fixture: %v", err)
	}
	return args
}

// firstCardID reads the outcome card id from the text "... outcome card #N, ...".
//
// @created-by T046
func firstCardID(t *testing.T, text string) int64 {
	t.Helper()
	_, rest, ok := strings.Cut(text, "outcome card #")
	if !ok {
		t.Fatalf("no outcome card id in %q", text)
	}
	end := 0
	for end < len(rest) && rest[end] >= '0' && rest[end] <= '9' {
		end++
	}
	id, err := strconv.ParseInt(rest[:end], 10, 64)
	if err != nil {
		t.Fatalf("parse card id in %q: %v", text, err)
	}
	return id
}
