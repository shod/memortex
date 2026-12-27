package doctor

import (
	"context"
	"testing"
	"time"
)

const testLimit = 500 * time.Millisecond

// fixedCheck returns a check that gives one fixed result.
//
// @created-by T003
func fixedCheck(id string, st Status, hint string) Check {
	return Check{
		ID:    id,
		Name:  id,
		Limit: testLimit,
		Run: func(context.Context) Result {
			return Result{Status: st, Message: "m", Hint: hint}
		},
	}
}

// find returns the result with the given ID, or fails the test.
//
// @created-by T003
func find(t *testing.T, r Report, id string) Result {
	t.Helper()
	for _, res := range r.Results {
		if res.ID == id {
			return res
		}
	}
	t.Fatalf("result %q not in report (%d results)", id, len(r.Results))
	return Result{}
}

// @created-by T003
func TestRunExitCode(t *testing.T) {
	cases := []struct {
		name   string
		checks []Check
		want   int
	}{
		{"fail gives 1", []Check{fixedCheck("a", StatusOK, ""), fixedCheck("b", StatusFail, "fix it")}, 1},
		{"warn gives 0", []Check{fixedCheck("a", StatusWarn, "look")}, 0},
		{"skip gives 0", []Check{fixedCheck("a", StatusSkip, "")}, 0},
		{"all ok gives 0", []Check{fixedCheck("a", StatusOK, "")}, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rep := Run(context.Background(), tc.checks)
			if len(rep.Results) != len(tc.checks) {
				t.Fatalf("results = %d, want %d", len(rep.Results), len(tc.checks))
			}
			if rep.ExitCode != tc.want {
				t.Errorf("exit_code = %d, want %d", rep.ExitCode, tc.want)
			}
		})
	}
}

// @created-by T003
func TestRunSummaryCounts(t *testing.T) {
	rep := Run(context.Background(), []Check{
		fixedCheck("a", StatusOK, ""),
		fixedCheck("b", StatusWarn, "h"),
		fixedCheck("c", StatusFail, "h"),
		fixedCheck("d", StatusSkip, ""),
		fixedCheck("e", StatusOK, ""),
	})
	want := Summary{OK: 2, Warn: 1, Fail: 1, Skip: 1}
	if rep.Summary != want {
		t.Errorf("summary = %+v, want %+v", rep.Summary, want)
	}
}

// @created-by T003
func TestRunTimeoutFailsOnlyThatCheck(t *testing.T) {
	slow := Check{
		ID:    "slow",
		Name:  "slow",
		Limit: 20 * time.Millisecond,
		Run: func(ctx context.Context) Result {
			select {
			case <-ctx.Done():
			case <-time.After(2 * time.Second):
			}
			return Result{Status: StatusOK}
		},
	}
	next := fixedCheck("next", StatusOK, "")

	start := time.Now()
	rep := Run(context.Background(), []Check{slow, next})
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Errorf("run took %v, the time limit was not enforced", elapsed)
	}
	if got := find(t, rep, "slow"); got.Status != StatusFail || got.Hint == "" {
		t.Errorf("slow = %+v, want FAIL with a hint", got)
	}
	if got := find(t, rep, "next"); got.Status != StatusOK {
		t.Errorf("next = %+v, want OK (the run must go on)", got)
	}
	if rep.ExitCode != 1 {
		t.Errorf("exit_code = %d, want 1", rep.ExitCode)
	}
}

// @created-by T003
func TestRunPanicFailsAndRunGoesOn(t *testing.T) {
	boom := Check{
		ID:    "boom",
		Name:  "boom",
		Limit: testLimit,
		Run:   func(context.Context) Result { panic("kaboom") },
	}
	rep := Run(context.Background(), []Check{boom, fixedCheck("after", StatusOK, "")})
	if got := find(t, rep, "boom"); got.Status != StatusFail || got.Hint == "" {
		t.Errorf("boom = %+v, want FAIL with a hint", got)
	}
	if got := find(t, rep, "after"); got.Status != StatusOK {
		t.Errorf("after = %+v, want OK (the run must go on)", got)
	}
	if rep.ExitCode != 1 {
		t.Errorf("exit_code = %d, want 1", rep.ExitCode)
	}
}

// @created-by T003
func TestRunKeepsOrder(t *testing.T) {
	ids := []string{"daemon", "database", "agent.x.mcp_entry", "write_probe", "llm"}
	checks := make([]Check, 0, len(ids))
	for _, id := range ids {
		checks = append(checks, fixedCheck(id, StatusOK, ""))
	}
	rep := Run(context.Background(), checks)
	if len(rep.Results) != len(ids) {
		t.Fatalf("results = %d, want %d", len(rep.Results), len(ids))
	}
	for i, id := range ids {
		if rep.Results[i].ID != id {
			t.Errorf("results[%d].ID = %q, want %q", i, rep.Results[i].ID, id)
		}
	}
}

// @created-by T003
func TestRunWarnAndFailHaveHint(t *testing.T) {
	rep := Run(context.Background(), []Check{
		fixedCheck("w", StatusWarn, "do this"),
		fixedCheck("f", StatusFail, "do that"),
		fixedCheck("o", StatusOK, ""),
		fixedCheck("s", StatusSkip, ""),
	})
	if len(rep.Results) != 4 {
		t.Fatalf("results = %d, want 4", len(rep.Results))
	}
	for _, res := range rep.Results {
		switch res.Status {
		case StatusWarn, StatusFail:
			if res.Hint == "" {
				t.Errorf("%s %s has an empty hint", res.ID, res.Status)
			}
		case StatusOK, StatusSkip:
			if res.Hint != "" {
				t.Errorf("%s %s has a hint %q, want empty", res.ID, res.Status, res.Hint)
			}
		}
	}
}

// @created-by T003
func TestRunFillsIdentityAndDuration(t *testing.T) {
	c := Check{
		ID:    "daemon",
		Name:  "Daemon",
		Limit: testLimit,
		Run: func(context.Context) Result {
			time.Sleep(15 * time.Millisecond)
			return Result{Status: StatusOK}
		},
	}
	rep := Run(context.Background(), []Check{c})
	got := find(t, rep, "daemon")
	if got.Name != "Daemon" {
		t.Errorf("name = %q, want Daemon", got.Name)
	}
	if got.DurationMS < 10 {
		t.Errorf("duration_ms = %d, want >= 10", got.DurationMS)
	}
}
