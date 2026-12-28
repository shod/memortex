package carder

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/shod/memortex/internal/store"
)

// @created-by T046
// @spec FR-013a, FR-014, FR-017, FR-020

// namedProvider returns a fake provider with the given name.
func namedProvider(name string) *fakeProvider {
	f := newFakeProvider()
	f.name = name

	return f
}

// selectDeps registers one fake per provider name.
func selectDeps(cli, api, codex *fakeProvider) Deps {
	return Deps{Factories: map[string]Factory{
		"claude-cli":    func() Provider { return cli },
		"anthropic-api": func() Provider { return api },
		"codex-cli":     func() Provider { return codex },
	}}
}

func TestNewProviderReturnsRegisteredProvider(t *testing.T) {
	cli, api := namedProvider("claude-cli"), namedProvider("anthropic-api")
	codex := namedProvider("codex-cli")
	deps := selectDeps(cli, api, codex)

	for name, want := range map[string]*fakeProvider{"claude-cli": cli, "anthropic-api": api, "codex-cli": codex} {
		if got := NewProvider(name, deps); got != Provider(want) {
			t.Errorf("NewProvider(%s) = %v, want the %s provider", name, got.Name(), name)
		}
	}
}

func TestNewProviderUnknownNameIsNotReady(t *testing.T) {
	p := NewProvider("no-such-provider", selectDeps(
		namedProvider("claude-cli"), namedProvider("anthropic-api"), namedProvider("codex-cli")))

	err := p.Ready(t.Context())
	if !errors.Is(err, ErrNotReady) {
		t.Fatalf("Ready() = %v, want ErrNotReady", err)
	}
	if strings.Contains(err.Error(), "not implemented") {
		t.Errorf("Ready() = %q, want a reason about the unknown provider", err)
	}
}

// TestNotReadyProviderSetsStateAndTakesNoBatch checks FR-017: a not-ready
// provider gives the state not_ready with the safe reason, one error record for
// many passes, and no batch is taken.
func TestNotReadyProviderSetsStateAndTakesNoBatch(t *testing.T) {
	r := newRetryFix(t)
	r.prov.readyErr = NotReady("claude command not found")
	_, seg := r.seed()
	c := r.carder()

	for range 3 {
		if r.run(c) {
			t.Fatal("RunOnce took a batch while the provider is not ready")
		}
	}

	if n := r.prov.callCount(); n != 0 {
		t.Errorf("provider calls = %d, want 0", n)
	}
	if got := r.status(seg).Status; got != "pending" {
		t.Errorf("segment status = %q, want pending", got)
	}
	r.wantState("not_ready", "claude command not found", nil)
	if n := strings.Count(r.logs.String(), "level=ERROR"); n != 1 {
		t.Errorf("error log records = %d, want 1 for 3 passes\n%s", n, r.logs.String())
	}
}

// TestNotReadyProviderRecoversWhenReady checks that the scheduler loop is not
// stopped: the next pass after the provider becomes ready takes the batch.
func TestNotReadyProviderRecoversWhenReady(t *testing.T) {
	r := newRetryFix(t)
	r.prov.readyErr = NotReady("claude command not found")
	_, seg := r.seed()
	r.pushCards(1, 0.001)
	c := r.carder()

	if r.run(c) {
		t.Fatal("RunOnce took a batch while the provider is not ready")
	}
	r.prov.mu.Lock()
	r.prov.readyErr = nil
	r.prov.mu.Unlock()

	if !r.run(c) {
		t.Fatal("RunOnce took no batch after the provider became ready")
	}
	if got := r.status(seg).Status; got != "carded" {
		t.Errorf("segment status = %q, want carded", got)
	}
}

// TestProviderSwitchesAtNextBatch checks FR-020: a change of llm.provider takes
// effect at the next batch, without a restart.
func TestProviderSwitchesAtNextBatch(t *testing.T) {
	r := newRetryFix(t)
	cli, api := namedProvider("claude-cli"), namedProvider("anthropic-api")
	r.seedItems(2)
	for i := 1; i <= 2; i++ {
		cli.push(Response{Text: partAnswer(t, i), Model: "m", TokensIn: 10, TokensOut: 5, CostUSD: 0.001, CostReported: true})
		api.push(Response{Text: partAnswer(t, i), Model: "m", TokensIn: 10, TokensOut: 5})
	}
	c := New(r.st, r.prov, WithClock(r.clock), WithDeps(selectDeps(cli, api, namedProvider("codex-cli"))))

	r.set("llm.provider", "claude-cli")
	if !r.run(c) {
		t.Fatal("first batch was not taken")
	}
	r.set("llm.provider", "anthropic-api")
	if !r.run(c) {
		t.Fatal("second batch was not taken")
	}

	if cli.callCount() != 1 || api.callCount() != 1 {
		t.Errorf("calls: claude-cli = %d, anthropic-api = %d, want 1 and 1", cli.callCount(), api.callCount())
	}
}

// TestNotReadyKeepsStoredLimitPause checks FR-013a together with FR-017 (Phase 8
// review): a stored paused_limit with a future resume_at survives a not_ready
// pass, also across a second restart, and the carder makes no call before
// resume_at.
//
// @spec FR-013a, FR-017
func TestNotReadyKeepsStoredLimitPause(t *testing.T) {
	r := newRetryFix(t)
	item, _ := r.seed()
	resume := carderBase.Add(30 * time.Minute)
	err := r.st.SetCarderState(t.Context(), store.CarderState{
		State: "paused_limit", Reason: "provider usage limit", ResumeAt: &resume,
		Provider: "fake", Model: "haiku", UpdatedAt: carderBase,
	})
	if err != nil {
		t.Fatalf("SetCarderState: %v", err)
	}
	r.ok(readAnswer(t, "example.json"))

	// First start: the provider is not ready. The stored resume time must stay.
	r.prov.readyErr = NotReady("claude command not found")
	if r.run(r.carder()) {
		t.Fatal("RunOnce took a batch while the provider is not ready")
	}
	r.wantState("not_ready", "claude command not found", &resume)

	// Second start: the provider is ready, but resume_at is still in the future.
	r.prov.mu.Lock()
	r.prov.readyErr = nil
	r.prov.mu.Unlock()
	c := r.carder()
	r.clock.Advance(10 * time.Minute)
	if r.run(c) || r.prov.callCount() != 0 {
		t.Fatalf("the carder took a batch or called the provider before resume_at (calls = %d)", r.prov.callCount())
	}

	r.clock.Advance(20 * time.Minute)
	if !r.run(c) {
		t.Fatal("RunOnce = false at resume_at, want true (work resumes)")
	}
	if n := len(r.cards(item)); n != 1 {
		t.Errorf("cards = %d after the resume, want 1", n)
	}
}
