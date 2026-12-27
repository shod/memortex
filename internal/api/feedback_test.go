package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/pkg/apiproto"
)

// codeCardNotFound is the error code that contracts/http-api.md names for a
// missing card on POST /feedback.
const codeCardNotFound = "card_not_found"

// fakeFeedback is a FeedbackRecorder with fixed answers. It records every call.
// The masking and the event are tested with the real recorder in internal/app.
//
// @created-by T024
// @spec FR-010
type fakeFeedback struct {
	mu       sync.Mutex
	answer   apiproto.FeedbackAnswer
	problems []apiproto.FieldProblem
	err      error
	calls    []apiproto.FeedbackRequest
}

func (f *fakeFeedback) RecordFeedback(_ context.Context, req apiproto.FeedbackRequest) (apiproto.FeedbackAnswer, []apiproto.FieldProblem, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, req)

	return f.answer, f.problems, f.err
}

// callList returns a copy of the requests that RecordFeedback received.
func (f *fakeFeedback) callList() []apiproto.FeedbackRequest {
	f.mu.Lock()
	defer f.mu.Unlock()

	return slices.Clone(f.calls)
}

// feedbackEnv is a server with a fake FeedbackRecorder and a fake Pauser.
type feedbackEnv struct {
	rec    *fakeFeedback
	pauser *fakePauser
	h      http.Handler
}

// newFeedbackEnv builds a server. withRecorder false leaves Deps.Feedback unset.
func newFeedbackEnv(t *testing.T, withRecorder bool) *feedbackEnv {
	t.Helper()
	e := &feedbackEnv{
		rec:    &fakeFeedback{answer: apiproto.FeedbackAnswer{CardID: 42, Useful: 1, Wrong: 3}},
		pauser: &fakePauser{},
	}
	deps := Deps{Pauser: e.pauser}
	if withRecorder {
		deps.Feedback = e.rec
	}
	e.h = New(deps, testOptions()...).Handler()

	return e
}

// post sends POST /feedback with the good token.
func (e *feedbackEnv) post(t *testing.T, body string) *httptest.ResponseRecorder {
	t.Helper()

	return doBody(t, e.h, http.MethodPost, "/feedback", strings.NewReader(body))
}

// validFeedbackJSON is the request body of contracts/http-api.md.
func validFeedbackJSON() string {
	return `{"card_id":42,"verdict":"wrong","reason":"the cache moved to Redis","source":"agent","client":"claude-code"}`
}

// TestFeedbackStoredIs200WithCounts checks the 200 answer with the counters and
// that the handler passes the decoded body to the recorder.
//
// @created-by T024
// @spec FR-010
func TestFeedbackStoredIs200WithCounts(t *testing.T) {
	e := newFeedbackEnv(t, true)

	rec := e.post(t, validFeedbackJSON())

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body %q)", rec.Code, rec.Body.String())
	}
	got := decodeJSON[apiproto.FeedbackAnswer](t, rec)
	if want := (apiproto.FeedbackAnswer{CardID: 42, Duplicate: false, Useful: 1, Wrong: 3}); got != want {
		t.Fatalf("answer = %+v, want %+v", got, want)
	}
	calls := e.rec.callList()
	want := apiproto.FeedbackRequest{CardID: 42, Verdict: "wrong", Reason: "the cache moved to Redis", Source: "agent", Client: "claude-code"}
	if len(calls) != 1 || calls[0] != want {
		t.Fatalf("recorder calls = %+v, want one call with %+v", calls, want)
	}
}

// TestFeedbackDuplicateIs200 checks that a repeat answers 200 with duplicate true.
//
// @created-by T024
// @spec FR-010
func TestFeedbackDuplicateIs200(t *testing.T) {
	e := newFeedbackEnv(t, true)
	e.rec.answer.Duplicate = true

	rec := e.post(t, validFeedbackJSON())

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body %q)", rec.Code, rec.Body.String())
	}
	got := decodeJSON[apiproto.FeedbackAnswer](t, rec)
	if !got.Duplicate || got.CardID != 42 || got.Useful != 1 || got.Wrong != 3 {
		t.Fatalf("answer = %+v, want duplicate true with the counters", got)
	}
}

// TestFeedbackInvalidIs400WithProblems checks that the problems of the recorder
// become the fields of a 400 answer.
//
// @created-by T024
// @spec FR-010
func TestFeedbackInvalidIs400WithProblems(t *testing.T) {
	e := newFeedbackEnv(t, true)
	e.rec.problems = []apiproto.FieldProblem{{Name: "verdict", Problem: "must be useful or wrong"}}

	rec := e.post(t, `{"card_id":42,"verdict":"bad","source":"agent"}`)

	apiErr := wantErrorCode(t, rec, http.StatusBadRequest, apiproto.CodeBadRequest)
	if !slices.Equal(apiErr.Fields, e.rec.problems) {
		t.Fatalf("fields = %+v, want %+v", apiErr.Fields, e.rec.problems)
	}
}

// TestFeedbackUnknownCardIs404 checks that store.ErrNotFound from the recorder
// gives 404 card_not_found.
//
// @created-by T024
// @spec FR-010
func TestFeedbackUnknownCardIs404(t *testing.T) {
	e := newFeedbackEnv(t, true)
	e.rec.err = fmt.Errorf("add feedback: %w", store.ErrNotFound)

	rec := e.post(t, validFeedbackJSON())

	wantErrorCode(t, rec, http.StatusNotFound, codeCardNotFound)
}

// TestFeedbackOtherErrorIs500 checks that any other error gives 500 and no detail.
//
// @created-by T024
// @spec FR-010
func TestFeedbackOtherErrorIs500(t *testing.T) {
	e := newFeedbackEnv(t, true)
	e.rec.err = errors.New("disk full: secret-detail")

	rec := e.post(t, validFeedbackJSON())

	wantErrorCode(t, rec, http.StatusInternalServerError, apiproto.CodeInternal)
	if strings.Contains(rec.Body.String(), "secret-detail") {
		t.Fatalf("answer holds the error detail: %q", rec.Body.String())
	}
}

// TestFeedbackWithoutRecorderIs503 checks the answer when Deps.Feedback is unset.
//
// @created-by T024
// @spec FR-010
func TestFeedbackWithoutRecorderIs503(t *testing.T) {
	e := newFeedbackEnv(t, false)

	rec := e.post(t, validFeedbackJSON())

	wantErrorCode(t, rec, http.StatusServiceUnavailable, apiproto.CodeUnavailable)
}

// TestFeedbackWorksWhilePaused checks that the user pause does not block a mark.
//
// @created-by T024
// @spec FR-010
func TestFeedbackWorksWhilePaused(t *testing.T) {
	e := newFeedbackEnv(t, true)
	e.pauser.paused = true

	rec := e.post(t, validFeedbackJSON())

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 while the pause is on (body %q)", rec.Code, rec.Body.String())
	}
}

// TestFeedbackWithoutTokenIs401 checks that the route is behind the token check.
//
// @created-by T024
// @spec FR-010
func TestFeedbackWithoutTokenIs401(t *testing.T) {
	e := newFeedbackEnv(t, true)
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/feedback", strings.NewReader(validFeedbackJSON()))
	req.Host = testHost()
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()

	e.h.ServeHTTP(rec, req)

	wantErrorCode(t, rec, http.StatusUnauthorized, apiproto.CodeUnauthorized)
	if n := len(e.rec.callList()); n != 0 {
		t.Fatalf("recorder calls = %d, want 0 without the token", n)
	}
}
