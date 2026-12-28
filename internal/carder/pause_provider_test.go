package carder

import (
	"testing"
	"time"

	"github.com/shod/memortex/internal/store"
)

// @spec 043-codex-cli-provider/FR-010

// limitedCarder stores a limit pause of claude-cli that ends in 30 minutes,
// seeds one segment and returns a carder that picks its provider by the settings.
func limitedCarder(t *testing.T) (r *retryFix, c *Carder, cli, codex *fakeProvider, resume time.Time, item int64) {
	t.Helper()
	r = newRetryFix(t)
	item, _ = r.seed()
	resume = carderBase.Add(30 * time.Minute)
	err := r.st.SetCarderState(t.Context(), store.CarderState{
		State: "paused_limit", Reason: "provider usage limit", ResumeAt: &resume,
		Provider: "claude-cli", Model: "haiku", UpdatedAt: carderBase,
	})
	if err != nil {
		t.Fatalf("SetCarderState: %v", err)
	}
	cli, codex = namedProvider("claude-cli"), namedProvider("codex-cli")
	for _, p := range []*fakeProvider{cli, codex} {
		p.push(Response{Text: readAnswer(t, "example.json"), Model: "m", TokensIn: 10, TokensOut: 5})
	}
	c = New(r.st, r.prov, WithClock(r.clock), WithDeps(selectDeps(cli, namedProvider("anthropic-api"), codex)))

	return r, c, cli, codex, resume, item
}

func TestLimitPauseDoesNotHoldForAnotherProvider(t *testing.T) {
	r, c, cli, codex, _, item := limitedCarder(t)
	r.set("llm.provider", "codex-cli")

	if !r.run(c) {
		t.Fatal("RunOnce took no batch: the limit of claude-cli holds codex-cli")
	}
	if cli.callCount() != 0 || codex.callCount() != 1 {
		t.Errorf("calls: claude-cli = %d, codex-cli = %d, want 0 and 1", cli.callCount(), codex.callCount())
	}
	if n := len(r.cards(item)); n != 1 {
		t.Errorf("cards = %d, want 1", n)
	}
	r.wantState("working", "", nil)
}

// A change of the model only keeps the pause of the same provider.
func TestLimitPauseHoldsForTheSameProvider(t *testing.T) {
	r, c, cli, _, resume, _ := limitedCarder(t)
	r.set("llm.provider", "claude-cli")
	r.set("llm.model", "sonnet")

	if r.run(c) || cli.callCount() != 0 {
		t.Fatalf("the carder took a batch or called claude-cli before resume_at (calls = %d)", cli.callCount())
	}
	r.wantState("paused_limit", "provider usage limit", &resume)
}

// The limit is forgotten after a pass of another provider: back on the first
// provider, the carder calls it again.
func TestLimitPauseIsForgottenAfterASwitch(t *testing.T) {
	r, c, cli, codex, _, _ := limitedCarder(t)
	r.set("llm.provider", "codex-cli")
	codex.readyErr = NotReady("codex command not found")
	if r.run(c) {
		t.Fatal("RunOnce took a batch while the provider is not ready")
	}
	r.wantState("not_ready", "codex command not found", nil)

	r.set("llm.provider", "claude-cli")
	if !r.run(c) || cli.callCount() != 1 {
		t.Errorf("claude-cli calls = %d after the switch back, want 1", cli.callCount())
	}
}
