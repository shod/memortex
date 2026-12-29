package app

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/shod/memortex/internal/app/scheduler"
	"github.com/shod/memortex/internal/carder"
	"github.com/shod/memortex/internal/carder/anthropicapi"
	"github.com/shod/memortex/internal/carder/claudecli"
	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/internal/store/storetest"
)

// @created-by T046
// @spec FR-013a, FR-014, FR-015, FR-016, FR-017, FR-020

// notReadyProvider is a carder provider that is never ready. It counts calls.
type notReadyProvider struct {
	mu    *sync.Mutex
	calls *int
}

// Name returns the fake name.
func (notReadyProvider) Name() string { return "fake" }

// Ready reports ErrNotReady with a safe reason.
func (notReadyProvider) Ready(context.Context) error {
	return carder.NotReady("fake command not found")
}

// Call counts the call; the carder must never reach it.
func (p notReadyProvider) Call(context.Context, carder.Request) (carder.Response, error) {
	p.mu.Lock()
	*p.calls++
	p.mu.Unlock()

	return carder.Response{}, errors.New("must not be called")
}

// readStatus reads the carder status of dataDir through a read-only store.
func readStatus(dataDir string) (store.CarderStatus, bool) {
	st, err := store.Open(context.Background(), config.StorePath(dataDir), store.ReadOnly)
	if err != nil {
		return store.CarderStatus{}, false
	}
	defer func() { _ = st.Close() }()
	s, err := st.CarderStatus(context.Background(), "2000-01-01")
	if err != nil {
		return store.CarderStatus{}, false
	}

	return s, true
}

// waitNotReady waits for the state not_ready and returns the status. It fails
// when the daemon ends or the deadline passes.
func waitNotReady(t *testing.T, dataDir string, done <-chan int, stderr *bytes.Buffer, stop func()) store.CarderStatus {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		if s, ok := readStatus(dataDir); ok && s.State.State == "not_ready" {
			return s
		}
		select {
		case code := <-done:
			t.Fatalf("daemon ended with %d before the state not_ready\nstderr: %s", code, stderr.String())
		default:
		}
		if time.Now().After(deadline) {
			stop()
			t.Fatalf("state is not not_ready within 5s\nstderr: %s", stderr.String())
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// stopDaemon cancels the daemon and checks the exit code.
func stopDaemon(t *testing.T, cancel func(), done <-chan int, stderr *bytes.Buffer) {
	t.Helper()
	cancel()
	select {
	case code := <-done:
		if code != ExitOK {
			t.Fatalf("exit code = %d, want %d\nstderr: %s", code, ExitOK, stderr.String())
		}
	case <-time.After(10 * time.Second):
		t.Fatal("daemon did not stop within 10s")
	}
}

// errorRecords counts the error-level records of the daemon log.
func errorRecords(t *testing.T, dataDir string) (count int, text string) {
	t.Helper()
	raw, err := os.ReadFile(config.LogPath(dataDir))
	if err != nil {
		t.Fatalf("read log: %v", err)
	}
	for line := range strings.SplitSeq(string(raw), "\n") {
		if strings.Contains(line, `"level":"ERROR"`) {
			count++
		}
	}

	return count, string(raw)
}

// TestCarderNotReadyKeepsDaemonRunning checks FR-017: a provider that is not
// ready gives the state not_ready with the safe reason and one error log
// record; no batch is taken, and the daemon with its scheduler keeps running.
func TestCarderNotReadyKeepsDaemonRunning(t *testing.T) {
	dataDir := t.TempDir()
	cfg := config.Config{DataDir: dataDir, LogLevel: "info"}
	seedClosedSegments(t, dataDir, cfg)

	var mu sync.Mutex
	calls := 0
	runCtx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var stderr bytes.Buffer
	done := make(chan int, 1)
	hooks := &runHooks{tick: 20 * time.Millisecond, provider: notReadyProvider{mu: &mu, calls: &calls}}
	go func() { done <- runDaemonWith(runCtx, cfg, &stderr, hooks) }()

	s := waitNotReady(t, dataDir, done, &stderr, cancel)
	if s.State.Reason != "fake command not found" {
		t.Errorf("reason = %q, want the safe reason of the provider", s.State.Reason)
	}

	// Let many scheduler ticks pass: the state must not repeat the error record.
	time.Sleep(400 * time.Millisecond)
	select {
	case code := <-done:
		t.Fatalf("daemon ended with %d, want it to keep running\nstderr: %s", code, stderr.String())
	default:
	}
	stopDaemon(t, cancel, done, &stderr)

	s, _ = readStatus(dataDir)
	if s.Queue.Pending == 0 || s.Queue.Processing != 0 {
		t.Errorf("queue = %+v, want pending segments and no batch taken", s.Queue)
	}
	mu.Lock()
	n := calls
	mu.Unlock()
	if n != 0 {
		t.Errorf("provider calls = %d, want 0", n)
	}
	if got, log := errorRecords(t, dataDir); got != 1 {
		t.Errorf("error log records = %d, want 1\n%s", got, log)
	}
}

// TestCarderSelectsProviderFromSettings checks that the real wiring registers
// every provider: llm.provider = anthropic-api without a key gives not_ready
// with the key reason, and codex-cli without its command gives not_ready with
// the command reason.
//
// @modified-by T010
func TestCarderSelectsProviderFromSettings(t *testing.T) {
	t.Setenv("ANTHROPIC_API_KEY", "")
	for provider, reason := range map[string]string{
		"anthropic-api": "ANTHROPIC_API_KEY",
		"codex-cli":     "codex command not found",
	} {
		t.Run(provider, func(t *testing.T) { checkProviderNotReady(t, provider, reason) })
	}
}

// checkProviderNotReady runs the daemon with llm.provider = provider and checks
// that the carder is not_ready by that provider with the reason.
//
// @created-by T010
func checkProviderNotReady(t *testing.T, provider, reason string) {
	t.Helper()
	dataDir := t.TempDir()
	cfg := config.Config{DataDir: dataDir, LogLevel: "info"}
	seedClosedSegments(t, dataDir, cfg)

	st, err := store.Open(t.Context(), config.StorePath(dataDir), store.ReadWrite, storetest.WithInstance())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	if err := st.SetSetting(t.Context(), "llm.provider", provider); err != nil {
		t.Fatalf("set llm.provider: %v", err)
	}
	if err := st.Close(); err != nil {
		t.Fatalf("close store: %v", err)
	}

	runCtx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var stderr bytes.Buffer
	done := make(chan int, 1)
	hooks := &runHooks{tick: 20 * time.Millisecond}
	go func() { done <- runDaemonWith(runCtx, cfg, &stderr, hooks) }()

	s := waitNotReady(t, dataDir, done, &stderr, cancel)
	stopDaemon(t, cancel, done, &stderr)
	if s.State.Provider != provider || !strings.Contains(s.State.Reason, reason) {
		t.Errorf("state = %q / provider %q / reason %q, want not_ready by %s with the reason %q",
			s.State.State, s.State.Provider, s.State.Reason, provider, reason)
	}
}

var (
	fakeClaudeOnce sync.Once
	fakeClaudePath string
	fakeClaudeErr  error
)

// fakeClaude builds the fake claude command of the claudecli tests once.
func fakeClaude(t *testing.T) string {
	t.Helper()
	fakeClaudeOnce.Do(func() {
		dir, err := os.MkdirTemp("", "fakeclaude")
		if err != nil {
			fakeClaudeErr = err
			return
		}
		name := "fakeclaude"
		if runtime.GOOS == "windows" {
			name += ".exe"
		}
		fakeClaudePath = filepath.Join(dir, name)
		cmd := exec.CommandContext(context.Background(), "go", "build", "-o", fakeClaudePath, "./testdata/fakeclaude")
		cmd.Dir = filepath.Join("..", "carder", "claudecli")
		if out, err := cmd.CombinedOutput(); err != nil {
			fakeClaudeErr = errors.New(string(out) + err.Error())
		}
	})
	if fakeClaudeErr != nil {
		t.Fatalf("build fake claude: %v", fakeClaudeErr)
	}

	return fakeClaudePath
}

// cardFields are the card fields that must not depend on the provider.
type cardFields struct {
	Type, Title, Summary, Keywords, Questions, AtomsJSON, AtomsText string
	Importance, PromptVersion, Seq                                  int
}

// runBatch seeds one fresh store, runs one batch through p and returns the cards.
func runBatch(t *testing.T, p carder.Provider) []store.Card {
	t.Helper()
	dataDir := t.TempDir()
	cfg := config.Config{DataDir: dataDir, LogLevel: "info"}
	seedClosedSegments(t, dataDir, cfg)

	st, err := store.Open(t.Context(), config.StorePath(dataDir), store.ReadWrite, storetest.WithInstance())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	clock := newCarderClock(scheduler.RealClock(), t.Context().Done())
	c := carder.New(st, p, carder.WithClock(clock))
	took, err := c.RunOnce(t.Context())
	if err != nil || !took {
		t.Fatalf("RunOnce (%s) = %v, %v, want a batch taken", p.Name(), took, err)
	}
	cards, err := st.ListCards(t.Context(), store.CardFilter{})
	if err != nil {
		t.Fatalf("ListCards: %v", err)
	}

	return cards
}

// TestSameBatchSameCardsThroughBothProviders checks FR-014: claude-cli (a fake
// command) and anthropic-api (an httptest server) give the same card fields for
// the same answer; only the model and the cost may differ.
func TestSameBatchSameCardsThroughBothProviders(t *testing.T) {
	answer, err := os.ReadFile(filepath.Join("..", "carder", "testdata", "answers", "example.json"))
	if err != nil {
		t.Fatalf("read answer: %v", err)
	}

	// claude-cli: the fake command prints a result with the answer as structured output.
	cliOut, err := json.Marshal(map[string]any{
		"type": "result", "subtype": "success", "is_error": false, "result": "",
		"structured_output": json.RawMessage(answer), "total_cost_usd": 0.0123,
		"usage":      map[string]any{"input_tokens": 120, "output_tokens": 45},
		"modelUsage": map[string]any{"claude-haiku-5-5": map[string]any{}},
	})
	if err != nil {
		t.Fatalf("marshal cli output: %v", err)
	}
	outFile := filepath.Join(t.TempDir(), "claude-out.json")
	if err := os.WriteFile(outFile, cliOut, 0o600); err != nil {
		t.Fatalf("write cli output: %v", err)
	}
	t.Setenv("FAKECLAUDE_OUT", outFile)
	t.Setenv("FAKECLAUDE_RECORD", "")
	t.Setenv("FAKECLAUDE_SLEEP", "")
	t.Setenv("FAKECLAUDE_EXIT", "")
	work := filepath.Join(t.TempDir(), "llm work")
	if err := os.MkdirAll(work, 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	viaCLI := runBatch(t, claudecli.New(fakeClaude(t), work))

	// anthropic-api: the server answers with the same text.
	apiBody, err := json.Marshal(map[string]any{
		"id": "msg_01Fixture", "type": "message", "role": "assistant", "model": "claude-haiku-5-5",
		"content":     []any{map[string]any{"type": "text", "text": string(answer)}},
		"stop_reason": "end_turn", "stop_sequence": nil,
		"usage": map[string]any{"input_tokens": 1200, "output_tokens": 85},
	})
	if err != nil {
		t.Fatalf("marshal api body: %v", err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(apiBody)
	}))
	t.Cleanup(srv.Close)
	t.Setenv("ANTHROPIC_API_KEY", runtimeKey())
	clock := newCarderClock(scheduler.RealClock(), t.Context().Done())
	viaAPI := runBatch(t, anthropicapi.New(anthropicapi.WithBaseURL(srv.URL), anthropicapi.WithClock(clock)))

	if len(viaCLI) == 0 || len(viaCLI) != len(viaAPI) {
		t.Fatalf("cards: claude-cli = %d, anthropic-api = %d, want the same non-zero number", len(viaCLI), len(viaAPI))
	}
	for i := range viaCLI {
		if a, b := fieldsOf(viaCLI[i]), fieldsOf(viaAPI[i]); a != b {
			t.Errorf("card %d differs:\n claude-cli    %+v\n anthropic-api %+v", i, a, b)
		}
	}
}

// fieldsOf returns the provider-independent fields of a card.
func fieldsOf(c store.Card) cardFields {
	return cardFields{
		Type: c.Type, Title: c.Title, Summary: c.Summary, Keywords: c.Keywords,
		Questions: c.Questions, AtomsJSON: c.AtomsJSON, AtomsText: c.AtomsText,
		Importance: c.Importance, PromptVersion: c.PromptVersion, Seq: c.Seq,
	}
}

// runtimeKey returns a fake API key built at run time, so no key-like literal
// sits in the source.
func runtimeKey() string {
	var seed [32]byte
	seed[0] = 46
	raw := make([]byte, 12)
	r := rand.New(rand.NewChaCha8(seed))
	for i := range raw {
		raw[i] = byte(r.IntN(256))
	}

	return "fake-" + hex.EncodeToString(raw)
}
