package doctor

import (
	"context"
	"errors"
	"reflect"
	"testing"
)

// Messages of the SKIP results of the off collectors (contracts/outputs.md).
const (
	retentionOffMessage = "the collector is off in the config"
	collectorOffMessage = "the agent collectors are off in the config"
)

// runWithSwitches runs the checks of the fake with the given collector switches.
//
// @created-by T025
func runWithSwitches(t *testing.T, f *fakeDeps, claudeCodeOff, codexOff bool) (Report, *int) {
	t.Helper()
	d := f.deps()
	d.ClaudeCodeOff, d.CodexOff = claudeCodeOff, codexOff
	retentionCalls := new(int)
	inner := d.Retention
	d.Retention = func(ctx context.Context, a Agent) string {
		*retentionCalls++
		return inner(ctx, a)
	}
	opts := Options{Exists: func(string) bool { return true }}
	return Run(t.Context(), Checks(t.Context(), d, opts)), retentionCalls
}

// TestChecksCollectorSwitches checks the retention and the collector check for
// each combination of the switches.
//
// @created-by T025
// @spec FR-009
func TestChecksCollectorSwitches(t *testing.T) {
	tests := []struct {
		name                    string
		claudeCodeOff, codexOff bool
		retention, collector    Status
	}{
		{name: "all on", retention: StatusWarn, collector: StatusWarn},
		{name: "claude_code off", claudeCodeOff: true, retention: StatusSkip, collector: StatusWarn},
		{name: "codex off", codexOff: true, retention: StatusWarn, collector: StatusWarn},
		{name: "claude_code and codex off", claudeCodeOff: true, codexOff: true, retention: StatusSkip, collector: StatusSkip},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := newFake()
			f.retention = "cleanupPeriodDays is not set"
			f.lastSessionOK = false
			rep, retentionCalls := runWithSwitches(t, f, tc.claudeCodeOff, tc.codexOff)

			retention := find(t, rep, agentID+"retention")
			if retention.Status != tc.retention {
				t.Errorf("retention = %s %q, want %s", retention.Status, retention.Message, tc.retention)
			}
			if tc.retention == StatusSkip {
				if retention.Message != retentionOffMessage || retention.Hint != "" {
					t.Errorf("retention message = %q, hint = %q", retention.Message, retention.Hint)
				}
				if *retentionCalls != 0 {
					t.Errorf("retention calls = %d, want 0", *retentionCalls)
				}
			}

			collector := find(t, rep, IDCollector)
			if collector.Status != tc.collector {
				t.Errorf("collector = %s %q, want %s", collector.Status, collector.Message, tc.collector)
			}
			if tc.collector == StatusSkip {
				if collector.Message != collectorOffMessage || collector.Hint != "" {
					t.Errorf("collector message = %q, hint = %q", collector.Message, collector.Hint)
				}
				if f.lastCalls != 0 {
					t.Errorf("last session calls = %d, want 0", f.lastCalls)
				}
			}
		})
	}
}

// TestChecksCollectorsOffDaemonDown checks that the off collectors give SKIP also
// when the daemon does not answer: an off collector gives no new problem.
//
// @created-by T025
// @spec FR-009
func TestChecksCollectorsOffDaemonDown(t *testing.T) {
	f := newFake()
	f.status = errors.New("connection refused")
	rep, _ := runWithSwitches(t, f, true, true)
	if res := find(t, rep, IDCollector); res.Status != StatusSkip || res.Message != collectorOffMessage {
		t.Errorf("collector = %s %q, want SKIP", res.Status, res.Message)
	}
}

// TestChecksNoSwitchKeepsTheList checks that the switches change no ids, names or
// order, and that with no switch the results equal the old ones.
//
// @created-by T025
// @spec FR-009
func TestChecksNoSwitchKeepsTheList(t *testing.T) {
	strip := func(rep Report) []Result {
		out := append([]Result(nil), rep.Results...)
		for i := range out {
			out[i].DurationMS = 0
		}
		return out
	}
	plain := runChecks(t, newFake(), Options{})
	same, _ := runWithSwitches(t, newFake(), false, false)
	if !reflect.DeepEqual(strip(plain), strip(same)) {
		t.Errorf("results differ with no switch:\n%+v\n%+v", strip(plain), strip(same))
	}
	off, _ := runWithSwitches(t, newFake(), true, true)
	if len(off.Results) != len(plain.Results) {
		t.Fatalf("results = %d, want %d", len(off.Results), len(plain.Results))
	}
	for i, res := range off.Results {
		if res.ID != plain.Results[i].ID || res.Name != plain.Results[i].Name {
			t.Errorf("result %d = %s %q, want %s %q", i, res.ID, res.Name, plain.Results[i].ID, plain.Results[i].Name)
		}
	}
}

// TestChecksNoAgentWithClaudeCodeOff checks that the retention check with no
// detected agent keeps its message.
//
// @created-by T025
// @spec FR-009
func TestChecksNoAgentWithClaudeCodeOff(t *testing.T) {
	f := newFake()
	f.agents = nil
	rep, _ := runWithSwitches(t, f, true, false)
	if res := find(t, rep, "agent.retention"); res.Status != StatusSkip || res.Message != "no agent detected" {
		t.Errorf("agent.retention = %s %q, want SKIP no agent detected", res.Status, res.Message)
	}
}
