package api

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/shod/memortex/pkg/apiproto"
)

const (
	// outcomeMarker is a text that must never reach the request log.
	outcomeMarker = "zq-outcome-marker-text"
	// kiB is one kibibyte, the unit of the body limits (research R14).
	kiB = 1024
)

// fakeOutcomes is an OutcomeRecorder with fixed answers. It records every call.
type fakeOutcomes struct {
	mu       sync.Mutex
	answer   apiproto.OutcomeAnswer
	problems []apiproto.FieldProblem
	err      error
	calls    []apiproto.OutcomeRequest
}

func (f *fakeOutcomes) RecordOutcome(_ context.Context, req apiproto.OutcomeRequest) (apiproto.OutcomeAnswer, []apiproto.FieldProblem, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, req)

	return f.answer, f.problems, f.err
}

// callList returns a copy of the requests that RecordOutcome received.
func (f *fakeOutcomes) callList() []apiproto.OutcomeRequest {
	f.mu.Lock()
	defer f.mu.Unlock()

	return slices.Clone(f.calls)
}

// outcomeEnv is a server with a fake OutcomeRecorder, a fake Pauser and a log capture.
type outcomeEnv struct {
	rec    *fakeOutcomes
	pauser *fakePauser
	logs   *logCapture
	h      http.Handler
}

// newOutcomeEnv builds a server. A nil withRecorder leaves Deps.Outcomes unset.
func newOutcomeEnv(t *testing.T, withRecorder bool) *outcomeEnv {
	t.Helper()
	e := &outcomeEnv{
		rec:    &fakeOutcomes{answer: apiproto.OutcomeAnswer{OutcomeCardID: 402, DecisionCardIDs: []int64{403, 404}}},
		pauser: &fakePauser{},
		logs:   &logCapture{},
	}
	deps := Deps{Pauser: e.pauser}
	if withRecorder {
		deps.Outcomes = e.rec
	}
	opts := append(testOptions(), WithLogger(slog.New(e.logs)))
	e.h = New(deps, opts...).Handler()

	return e
}

// post sends POST /outcomes with the good token.
func (e *outcomeEnv) post(t *testing.T, body string) *httptest.ResponseRecorder {
	t.Helper()

	return doBody(t, e.h, http.MethodPost, "/outcomes", strings.NewReader(body))
}

// validOutcomeJSON is a small valid body of the contract.
func validOutcomeJSON() string {
	return `{"project":"stargazer","summary":"Feature 031: daily card screen done.",` +
		`"decisions":[{"text":"Use Firebase Auth emulator in tests","reason":"no network in CI"}],` +
		`"rejected":[{"option":"mock the SDK by hand","reason":"too much code"}],` +
		`"problems":[{"problem":"flaky golden test","fix":"fixed font in test"}],` +
		`"tags":["module:auth","type:feature"]}`
}

// bigValidOutcomeJSON returns a valid body of at least 100 KiB. It fills every
// list to the limit of 20 items with texts of 500 Cyrillic characters (2 bytes each).
func bigValidOutcomeJSON(t *testing.T) string {
	t.Helper()
	text := strings.Repeat("é", 500)
	req := apiproto.OutcomeRequest{Project: "stargazer", Summary: strings.Repeat("é", 2000), Tags: []string{"type:feature"}}
	for range 20 {
		req.Decisions = append(req.Decisions, apiproto.OutcomeDecision{Text: text, Reason: text})
		req.Rejected = append(req.Rejected, apiproto.OutcomeRejected{Option: text, Reason: text})
		req.Problems = append(req.Problems, apiproto.OutcomeProblem{Problem: text, Fix: text})
	}
	raw, err := json.Marshal(req)
	if err != nil {
		t.Fatalf("marshal big outcome: %v", err)
	}
	if len(raw) < 100*kiB || len(raw) >= 256*kiB {
		t.Fatalf("big outcome is %d bytes, want 100 KiB to 256 KiB", len(raw))
	}

	return string(raw)
}

func TestOutcomesCreated(t *testing.T) {
	e := newOutcomeEnv(t, true)

	rec := e.post(t, validOutcomeJSON())

	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, want 201 (body %q)", rec.Code, rec.Body.String())
	}
	got := decodeJSON[apiproto.OutcomeAnswer](t, rec)
	if got.OutcomeCardID != 402 || !slices.Equal(got.DecisionCardIDs, []int64{403, 404}) || got.Duplicate {
		t.Fatalf("answer = %+v, want card 402, decisions [403 404], duplicate false", got)
	}
	calls := e.rec.callList()
	if len(calls) != 1 {
		t.Fatalf("recorder calls = %d, want 1", len(calls))
	}
	in := calls[0]
	if in.Project != "stargazer" || len(in.Decisions) != 1 || in.Decisions[0].Text != "Use Firebase Auth emulator in tests" ||
		in.Decisions[0].Reason != "no network in CI" || len(in.Rejected) != 1 || len(in.Problems) != 1 ||
		!slices.Equal(in.Tags, []string{"module:auth", "type:feature"}) {
		t.Fatalf("recorder got %+v, want the request body decoded", in)
	}
}

func TestOutcomesDuplicate(t *testing.T) {
	e := newOutcomeEnv(t, true)
	e.rec.answer.Duplicate = true

	rec := e.post(t, validOutcomeJSON())

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body %q)", rec.Code, rec.Body.String())
	}
	got := decodeJSON[apiproto.OutcomeAnswer](t, rec)
	if !got.Duplicate || got.OutcomeCardID != 402 || !slices.Equal(got.DecisionCardIDs, []int64{403, 404}) {
		t.Fatalf("answer = %+v, want the ids of the existing cards and duplicate true", got)
	}
}

func TestOutcomesBadRequestFields(t *testing.T) {
	e := newOutcomeEnv(t, true)
	e.rec.problems = []apiproto.FieldProblem{
		{Name: "decisions[3].text", Problem: "must be 1-500 characters"},
		{Name: "summary", Problem: "is required"},
	}

	rec := e.post(t, `{"project":"stargazer"}`)

	apiErr := wantErrorCode(t, rec, http.StatusBadRequest, apiproto.CodeBadRequest)
	if !slices.Equal(apiErr.Fields, e.rec.problems) {
		t.Fatalf("fields = %+v, want %+v", apiErr.Fields, e.rec.problems)
	}
}

func TestOutcomesBadJSON(t *testing.T) {
	e := newOutcomeEnv(t, true)

	rec := e.post(t, `{"project": `)

	wantErrorCode(t, rec, http.StatusBadRequest, apiproto.CodeBadRequest)
	if n := len(e.rec.callList()); n != 0 {
		t.Fatalf("recorder calls = %d, want 0 for a body that is not JSON", n)
	}
}

func TestOutcomesStoreErrorIs500(t *testing.T) {
	e := newOutcomeEnv(t, true)
	e.rec.err = errors.New("disk is full: " + outcomeMarker)

	rec := e.post(t, validOutcomeJSON())

	wantErrorCode(t, rec, http.StatusInternalServerError, apiproto.CodeInternal)
	if strings.Contains(rec.Body.String(), outcomeMarker) {
		t.Fatalf("the 500 answer leaks the error text: %q", rec.Body.String())
	}
}

func TestOutcomesBodyOver256KiBIs413(t *testing.T) {
	e := newOutcomeEnv(t, true)
	body := `{"project":"stargazer","summary":"` + strings.Repeat("a", 256*kiB+1) + `"}`

	rec := e.post(t, body)

	wantErrorCode(t, rec, http.StatusRequestEntityTooLarge, apiproto.CodeTooLarge)
	if n := len(e.rec.callList()); n != 0 {
		t.Fatalf("recorder calls = %d, want 0 for a body over the limit", n)
	}
}

func TestOutcomesBody100KiBIsAccepted(t *testing.T) {
	e := newOutcomeEnv(t, true)

	rec := e.post(t, bigValidOutcomeJSON(t))

	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, want 201 for a valid body of 100 KiB (body %q)", rec.Code, rec.Body.String())
	}
	calls := e.rec.callList()
	if len(calls) != 1 || len(calls[0].Decisions) != 20 {
		t.Fatalf("recorder got %d calls, want 1 with 20 decisions", len(calls))
	}
}

func TestOutcomesWithoutRecorderIs503(t *testing.T) {
	e := newOutcomeEnv(t, false)

	rec := e.post(t, validOutcomeJSON())

	wantErrorCode(t, rec, http.StatusServiceUnavailable, apiproto.CodeUnavailable)
}

func TestOutcomesWithoutTokenIs401(t *testing.T) {
	e := newOutcomeEnv(t, true)
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/outcomes", strings.NewReader(validOutcomeJSON()))
	req.Host = testHost()
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()

	e.h.ServeHTTP(rec, req)

	wantErrorCode(t, rec, http.StatusUnauthorized, apiproto.CodeUnauthorized)
	if n := len(e.rec.callList()); n != 0 {
		t.Fatalf("recorder calls = %d, want 0 without the token", n)
	}
}

func TestOutcomesWorkWhilePaused(t *testing.T) {
	e := newOutcomeEnv(t, true)
	e.pauser.paused = true

	rec := e.post(t, validOutcomeJSON())

	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, want 201 while the pause is on (body %q)", rec.Code, rec.Body.String())
	}
}

func TestOutcomesRequestLogHasNoOutcomeText(t *testing.T) {
	e := newOutcomeEnv(t, true)
	body := strings.Replace(validOutcomeJSON(), "daily card screen done", outcomeMarker, 1)

	rec := e.post(t, body)

	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, want 201 (body %q)", rec.Code, rec.Body.String())
	}
	if rec.Body.Len() == 0 || strings.Contains(rec.Body.String(), outcomeMarker) {
		t.Fatalf("answer must hold ids only, got %q", rec.Body.String())
	}
	dump := e.logs.dump()
	if dump == "" {
		t.Fatal("request log is empty, want one line per request")
	}
	for _, text := range []string{outcomeMarker, "Firebase", "stargazer", "flaky golden"} {
		if strings.Contains(dump, text) {
			t.Fatalf("request log holds outcome text %q:\n%s", text, dump)
		}
	}
}
