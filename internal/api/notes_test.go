package api

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/shod/memortex/pkg/apiproto"
)

// noteMarker is a text that must never reach the answer body or the request log.
const noteMarker = "zq-note-marker-text"

// fakeNotes is a NoteRecorder with fixed answers. It records every call.
//
// @created-by T008
type fakeNotes struct {
	mu       sync.Mutex
	answer   apiproto.NoteAnswer
	problems []apiproto.FieldProblem
	err      error
	calls    []apiproto.NoteRequest
}

func (f *fakeNotes) RecordNote(_ context.Context, req apiproto.NoteRequest) (apiproto.NoteAnswer, []apiproto.FieldProblem, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, req)

	return f.answer, f.problems, f.err
}

// callList returns a copy of the requests that RecordNote received.
func (f *fakeNotes) callList() []apiproto.NoteRequest {
	f.mu.Lock()
	defer f.mu.Unlock()

	return slices.Clone(f.calls)
}

// noteEnv is a server with a fake NoteRecorder, a fake Pauser and a log capture.
type noteEnv struct {
	rec    *fakeNotes
	pauser *fakePauser
	logs   *logCapture
	h      http.Handler
}

// newNoteEnv builds a server. withRecorder false leaves Deps.Notes unset.
func newNoteEnv(t *testing.T, withRecorder bool) *noteEnv {
	t.Helper()
	e := &noteEnv{
		rec:    &fakeNotes{answer: apiproto.NoteAnswer{CardID: 512, Type: "decision", Project: "acme-store"}},
		pauser: &fakePauser{},
		logs:   &logCapture{},
	}
	deps := Deps{Pauser: e.pauser}
	if withRecorder {
		deps.Notes = e.rec
	}
	opts := append(testOptions(), WithLogger(slog.New(e.logs)))
	e.h = New(deps, opts...).Handler()

	return e
}

// post sends POST /notes with the good token.
func (e *noteEnv) post(t *testing.T, body string) *httptest.ResponseRecorder {
	t.Helper()

	return doBody(t, e.h, http.MethodPost, "/notes", strings.NewReader(body))
}

// validNoteJSON is a valid body of the contract.
func validNoteJSON() string {
	return `{"text":"We keep FTS5 only","type":"decision","reason":"vector search is out of scope",` +
		`"project":"acme-store","tags":["module:search"]}`
}

func TestNotesCreated(t *testing.T) {
	e := newNoteEnv(t, true)

	rec := e.post(t, validNoteJSON())

	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, want 201 (body %q)", rec.Code, rec.Body.String())
	}
	got := decodeJSON[apiproto.NoteAnswer](t, rec)
	if got.CardID != 512 || got.Type != "decision" || got.Project != "acme-store" || got.Duplicate {
		t.Fatalf("answer = %+v, want card 512, decision, acme-store, duplicate false", got)
	}
	calls := e.rec.callList()
	if len(calls) != 1 {
		t.Fatalf("recorder calls = %d, want 1", len(calls))
	}
	in := calls[0]
	if in.Text != "We keep FTS5 only" || in.Type != "decision" || in.Project != "acme-store" ||
		in.Reason != "vector search is out of scope" || !slices.Equal(in.Tags, []string{"module:search"}) {
		t.Fatalf("recorder got %+v, want the request body decoded", in)
	}
}

func TestNotesDuplicate(t *testing.T) {
	e := newNoteEnv(t, true)
	e.rec.answer.Duplicate = true

	rec := e.post(t, validNoteJSON())

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body %q)", rec.Code, rec.Body.String())
	}
	got := decodeJSON[apiproto.NoteAnswer](t, rec)
	if !got.Duplicate || got.CardID != 512 {
		t.Fatalf("answer = %+v, want the id of the existing card and duplicate true", got)
	}
}

func TestNotesEmptyTextIs400WithFields(t *testing.T) {
	e := newNoteEnv(t, true)
	e.rec.problems = []apiproto.FieldProblem{{Name: "text", Problem: "is required"}}

	rec := e.post(t, `{"text":""}`)

	apiErr := wantErrorCode(t, rec, http.StatusBadRequest, apiproto.CodeBadRequest)
	if !slices.Equal(apiErr.Fields, e.rec.problems) {
		t.Fatalf("fields = %+v, want %+v", apiErr.Fields, e.rec.problems)
	}
}

func TestNotesBodyOver64KiBIs413(t *testing.T) {
	e := newNoteEnv(t, true)
	body := `{"text":"` + strings.Repeat("a", 64*kiB+1) + `"}`

	rec := e.post(t, body)

	wantErrorCode(t, rec, http.StatusRequestEntityTooLarge, apiproto.CodeTooLarge)
	if n := len(e.rec.callList()); n != 0 {
		t.Fatalf("recorder calls = %d, want 0 for a body over the limit", n)
	}
}

func TestNotesWithoutRecorderIs503(t *testing.T) {
	e := newNoteEnv(t, false)

	rec := e.post(t, validNoteJSON())

	wantErrorCode(t, rec, http.StatusServiceUnavailable, apiproto.CodeUnavailable)
}

func TestNotesWithoutTokenIs401(t *testing.T) {
	e := newNoteEnv(t, true)
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/notes", strings.NewReader(validNoteJSON()))
	req.Host = testHost()
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()

	e.h.ServeHTTP(rec, req)

	wantErrorCode(t, rec, http.StatusUnauthorized, apiproto.CodeUnauthorized)
	if n := len(e.rec.callList()); n != 0 {
		t.Fatalf("recorder calls = %d, want 0 without the token", n)
	}
}

func TestNotesWorkWhilePaused(t *testing.T) {
	e := newNoteEnv(t, true)
	e.pauser.paused = true

	rec := e.post(t, validNoteJSON())

	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, want 201 while the pause is on (body %q)", rec.Code, rec.Body.String())
	}
}

func TestNotesAnswerHasNoRecordText(t *testing.T) {
	e := newNoteEnv(t, true)
	body := `{"text":"` + noteMarker + `","reason":"` + noteMarker + `","project":"acme-store"}`

	rec := e.post(t, body)

	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, want 201 (body %q)", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), noteMarker) {
		t.Fatalf("answer must hold ids only, got %q", rec.Body.String())
	}
	if dump := e.logs.dump(); strings.Contains(dump, noteMarker) {
		t.Fatalf("request log holds record text:\n%s", dump)
	}
}
