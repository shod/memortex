package mcpserver

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"sync"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/shod/memortex/internal/store"
)

// fakeDaemon is a Daemon that records its input and returns a set answer.
//
// @created-by T034
type fakeDaemon struct {
	mu    sync.Mutex
	calls []OutcomeInput
	res   OutcomeResult
	err   error

	noteCalls []NoteInput // record_note inputs (T009)
	noteRes   NoteResult  // answer of RecordNote
	noteErr   error       // error of RecordNote

	rateCalls []RateInput // rate_card requests (T025)
	rateRes   RateResult  // answer of RateCard
	rateErr   error       // error of RateCard

	failures  []Failure       // reports received by ReportFailure (T047)
	reportErr error           // returned by ReportFailure
	hold      <-chan struct{} // when set, ReportFailure blocks until it is closed (T047)
}

// ReportFailure records the failure. When hold is set, it blocks until hold is
// closed or ctx ends, to simulate a slow daemon.
//
// @created-by T047
func (f *fakeDaemon) ReportFailure(ctx context.Context, fl Failure) error {
	f.mu.Lock()
	f.failures = append(f.failures, fl)
	hold, err := f.hold, f.reportErr
	f.mu.Unlock()
	if hold != nil {
		select {
		case <-hold:
		case <-ctx.Done():
		}
	}
	return err
}

// ReportUsage is a no-op: the usage tests use usageFake.
//
// @created-by T041
func (f *fakeDaemon) ReportUsage(context.Context, UsageReport) error { return nil }

// reports returns a copy of the failures received so far.
//
// @created-by T047
func (f *fakeDaemon) reports() []Failure {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]Failure(nil), f.failures...)
}

// RecordOutcome records the input and returns the set answer.
//
// @created-by T034
func (f *fakeDaemon) RecordOutcome(_ context.Context, in OutcomeInput) (OutcomeResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, in)
	return f.res, f.err
}

// callCount returns the number of calls so far.
//
// @created-by T034
func (f *fakeDaemon) callCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}

// connectDaemon starts a server with the fake daemon and an opener that fails
// the test when it is called: record_outcome must not open the store.
//
// @created-by T034
func connectDaemon(t *testing.T, d Daemon) *mcp.ClientSession {
	t.Helper()
	open := func(context.Context) (*store.Store, error) {
		t.Errorf("record_outcome opened the store; the server must not write to it")
		return nil, errors.New("store must not be opened")
	}
	srv := New(open, "brain.sqlite", "test", WithDaemon(d))
	serverT, clientT := mcp.NewInMemoryTransports()
	go func() { _ = srv.Run(t.Context(), serverT) }()
	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "1"}, nil)
	cs, err := client.Connect(t.Context(), clientT, nil)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	return cs
}

// outcomeArgs returns a valid argument set.
//
// @created-by T034
func outcomeArgs() map[string]any {
	return map[string]any{"project": "stargazer", "summary": "Daily card done"}
}

// TestRecordOutcomeNew checks the text and the structured content of a new outcome.
//
// @created-by T034
// @spec FR-040
func TestRecordOutcomeNew(t *testing.T) {
	d := &fakeDaemon{res: OutcomeResult{OutcomeCardID: 402, DecisionCardIDs: []int64{403, 404}}}
	cs := connectDaemon(t, d)
	args := outcomeArgs()
	args["decisions"] = []any{map[string]any{"text": "Use Riverpod", "reason": "less code"}}
	args["rejected"] = []any{map[string]any{"option": "Bloc", "reason": "too heavy"}}
	args["problems"] = []any{map[string]any{"problem": "flaky test", "fix": "fake clock"}}
	args["tags"] = []any{"module:daily"}

	res := callTool(t, cs, "record_outcome", args)
	if res.IsError {
		t.Fatalf("isError; text %q", resultText(t, res))
	}
	want := "Outcome recorded for stargazer: outcome card #402, decision cards #403, #404."
	if got := resultText(t, res); got != want {
		t.Errorf("text = %q; want %q", got, want)
	}
	var sc struct {
		OutcomeCardID   int64   `json:"outcome_card_id"`
		DecisionCardIDs []int64 `json:"decision_card_ids"`
		Duplicate       bool    `json:"duplicate"`
	}
	decodeStructured(t, res, &sc)
	if sc.OutcomeCardID != 402 || !reflect.DeepEqual(sc.DecisionCardIDs, []int64{403, 404}) || sc.Duplicate {
		t.Errorf("structured = %+v", sc)
	}
	if d.callCount() != 1 {
		t.Fatalf("daemon calls = %d; want 1", d.callCount())
	}
	wantIn := OutcomeInput{
		Project:   "stargazer",
		Summary:   "Daily card done",
		Decisions: []OutcomeDecision{{Text: "Use Riverpod", Reason: "less code"}},
		Rejected:  []OutcomeRejected{{Option: "Bloc", Reason: "too heavy"}},
		Problems:  []OutcomeProblem{{Problem: "flaky test", Fix: "fake clock"}},
		Tags:      []string{"module:daily"},
	}
	if !reflect.DeepEqual(d.calls[0], wantIn) {
		t.Errorf("daemon input = %+v; want %+v", d.calls[0], wantIn)
	}
}

// TestRecordOutcomeDuplicate checks the text and the flag of a duplicate.
//
// @created-by T034
// @spec FR-044
func TestRecordOutcomeDuplicate(t *testing.T) {
	d := &fakeDaemon{res: OutcomeResult{OutcomeCardID: 402, DecisionCardIDs: []int64{403, 404}, Duplicate: true}}
	cs := connectDaemon(t, d)

	res := callTool(t, cs, "record_outcome", outcomeArgs())
	if res.IsError {
		t.Fatalf("isError; text %q", resultText(t, res))
	}
	want := "This outcome is already recorded for stargazer: outcome card #402, decision cards #403, #404."
	if got := resultText(t, res); got != want {
		t.Errorf("text = %q; want %q", got, want)
	}
	var sc struct {
		Duplicate bool `json:"duplicate"`
	}
	decodeStructured(t, res, &sc)
	if !sc.Duplicate {
		t.Errorf("duplicate = false; want true")
	}
}

// TestRecordOutcomeStringItems checks that plain strings are accepted as list items.
//
// @created-by T034
// @spec FR-040
func TestRecordOutcomeStringItems(t *testing.T) {
	d := &fakeDaemon{res: OutcomeResult{OutcomeCardID: 1, DecisionCardIDs: []int64{2}}}
	cs := connectDaemon(t, d)
	args := outcomeArgs()
	args["decisions"] = []any{"Use X"}
	args["rejected"] = []any{"Use Y"}
	args["problems"] = []any{"Slow start"}

	res := callTool(t, cs, "record_outcome", args)
	if res.IsError {
		t.Fatalf("isError; text %q", resultText(t, res))
	}
	if d.callCount() != 1 {
		t.Fatalf("daemon calls = %d; want 1", d.callCount())
	}
	got := d.calls[0]
	if !reflect.DeepEqual(got.Decisions, []OutcomeDecision{{Text: "Use X"}}) {
		t.Errorf("decisions = %+v", got.Decisions)
	}
	if !reflect.DeepEqual(got.Rejected, []OutcomeRejected{{Option: "Use Y"}}) {
		t.Errorf("rejected = %+v", got.Rejected)
	}
	if !reflect.DeepEqual(got.Problems, []OutcomeProblem{{Problem: "Slow start"}}) {
		t.Errorf("problems = %+v", got.Problems)
	}
}

// TestRecordOutcomeErrors checks the error texts of the contract table.
//
// @created-by T034
// @spec FR-045
func TestRecordOutcomeErrors(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want string
	}{
		{
			name: "daemon not running",
			err:  ErrDaemonNotRunning,
			want: "the memortex daemon does not run; start it. The outcome was not saved",
		},
		{
			name: "wrapped daemon not running",
			err:  fmt.Errorf("dial: %w", ErrDaemonNotRunning),
			want: "the memortex daemon does not run; start it. The outcome was not saved",
		},
		{
			name: "field problems",
			err: &DaemonError{Code: "bad_request", Fields: []FieldProblem{
				{Name: "summary", Problem: "is required"},
				{Name: "decisions[3].text", Problem: "is longer than 500 characters"},
			}},
			want: "outcome not saved: summary: is required; decisions[3].text: is longer than 500 characters",
		},
		{
			name: "api not available",
			err:  &DaemonError{Code: "unavailable", Reason: "token rejected"},
			want: "the memortex daemon API is not available (token rejected); check memortex status. The outcome was not saved",
		},
		{
			name: "other api error",
			err:  &DaemonError{Code: "internal"},
			want: "outcome not saved: the memortex daemon answered internal; check memortex status",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cs := connectDaemon(t, &fakeDaemon{err: tc.err})
			res := callTool(t, cs, "record_outcome", outcomeArgs())
			if !res.IsError {
				t.Fatalf("isError = false; text %q", resultText(t, res))
			}
			if got := resultText(t, res); got != tc.want {
				t.Errorf("text = %q; want %q", got, tc.want)
			}
		})
	}
}

// TestRecordOutcomeNeverOpensStore checks that the tool works with a server that
// has a store opener but never calls it: the server has no write path to the store.
//
// @created-by T034
// @spec FR-040
func TestRecordOutcomeNeverOpensStore(t *testing.T) {
	d := &fakeDaemon{res: OutcomeResult{OutcomeCardID: 5}}
	cs := connectDaemon(t, d) // the opener fails the test when called

	res := callTool(t, cs, "record_outcome", outcomeArgs())
	if res.IsError {
		t.Fatalf("isError; text %q", resultText(t, res))
	}
	if d.callCount() != 1 {
		t.Errorf("daemon calls = %d; want 1", d.callCount())
	}
}
