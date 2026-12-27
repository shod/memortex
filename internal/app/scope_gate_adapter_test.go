package app

import (
	"testing"

	"github.com/shod/memortex/internal/bundle"
	"github.com/shod/memortex/internal/collector/claudecode"
	"github.com/shod/memortex/internal/collector/markdown"
)

// TestScopeGateAdapters checks that both collector adapters map the three decisions and the
// scope and rule of an admit (FR-020).
//
// @created-by T030
// @spec FR-020
func TestScopeGateAdapters(t *testing.T) {
	valid := bundle.Snapshot{State: bundle.StateOK, ID: "t", Root: t.TempDir(), Patterns: []string{"github.com/acme/*"}}
	cases := []struct {
		name         string
		snap         bundle.Snapshot
		root, origin string
		wantCC       claudecode.GateDecision
		wantMD       markdown.GateDecision
	}{
		{"defer", bundle.Snapshot{}, "/w/app", "github.com/acme/app", claudecode.GateDefer, markdown.GateDefer},
		{"admit", valid, "/w/app", "github.com/acme/app", claudecode.GateAdmit, markdown.GateAdmit},
		{"skip", valid, "/w/me", "github.com/me/notes", claudecode.GateSkip, markdown.GateSkip},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gate := newScopeGate(func() bundle.Snapshot { return tc.snap })
			dec, scope, rule := gate.claudeCode().Decide(claudecode.GateFacts{RepoRoot: tc.root, Origin: tc.origin})
			if dec != tc.wantCC || (dec == claudecode.GateAdmit && (scope != scopeTeam || rule == "")) {
				t.Errorf("claudecode adapter = (%v, %q, %q)", dec, scope, rule)
			}
			mdDec, mdScope, mdRule := gate.markdown().Decide(markdown.GateFacts{RepoRoot: tc.root, Origin: tc.origin})
			if mdDec != tc.wantMD || (mdDec == markdown.GateAdmit && (mdScope != scopeTeam || mdRule == "")) {
				t.Errorf("markdown adapter = (%v, %q, %q)", mdDec, mdScope, mdRule)
			}
		})
	}
}

// TestScopeRunnerGateSnapshot checks that the runner gives the gate the last valid snapshot and
// drops it as soon as a cycle finds the allowlist invalid or missing (fail closed, FR-020).
//
// @created-by T030
// @spec FR-020
func TestScopeRunnerGateSnapshot(t *testing.T) {
	e := newFailClosedEnv(t)
	gate := newScopeGate(e.runner.gateSnapshot)
	facts := gateFacts{RepoRoot: e.teamRoot, Origin: "github.com/acme/kb"}

	if dec, _, _ := gate.Decide(facts); dec != gateAdmit {
		t.Fatalf("decision with a valid allowlist = %v, want admit", dec)
	}
	e.setBundle(t, "bad-yaml")
	e.cycle()
	if dec, _, _ := gate.Decide(facts); dec != gateDefer {
		t.Errorf("decision with an invalid allowlist = %v, want defer", dec)
	}
}
