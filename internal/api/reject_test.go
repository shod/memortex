package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/pkg/apiproto"
)

// fakeLinks is a LinkRejecter with a fixed answer. It records every call.
//
// @created-by T025
type fakeLinks struct {
	mu      sync.Mutex
	removed int
	err     error
	calls   [][2]int64
}

func (f *fakeLinks) RejectLink(_ context.Context, a, b int64) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, [2]int64{a, b})

	return f.removed, f.err
}

func (f *fakeLinks) callList() [][2]int64 {
	f.mu.Lock()
	defer f.mu.Unlock()

	return append([][2]int64(nil), f.calls...)
}

// postReject sends POST /links/reject with the good token. withDep false leaves
// Deps.Links unset.
func postReject(t *testing.T, f *fakeLinks, withDep bool, body string) *httptest.ResponseRecorder {
	t.Helper()
	deps := Deps{Pauser: &fakePauser{}}
	if withDep {
		deps.Links = f
	}
	h := New(deps, testOptions()...).Handler()

	return doBody(t, h, http.MethodPost, "/links/reject", strings.NewReader(body))
}

// TestRejectLinkRemoved checks the 200 answer with the count and the ids.
//
// @created-by T025
// @spec FR-011
func TestRejectLinkRemoved(t *testing.T) {
	f := &fakeLinks{removed: 2}

	rec := postReject(t, f, true, `{"card_a": 812, "card_b": 1290}`)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body %s", rec.Code, rec.Body.String())
	}
	var got apiproto.RejectLinkAnswer
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	want := apiproto.RejectLinkAnswer{Removed: 2, CardA: 812, CardB: 1290}
	if got != want {
		t.Errorf("answer = %+v, want %+v", got, want)
	}
	if calls := f.callList(); len(calls) != 1 || calls[0] != [2]int64{812, 1290} {
		t.Errorf("calls = %v, want [[812 1290]]", calls)
	}
}

// TestRejectLinkNoAutomaticLink checks 404 with the contract message for a count of 0.
//
// @created-by T025
// @spec FR-011
func TestRejectLinkNoAutomaticLink(t *testing.T) {
	rec := postReject(t, &fakeLinks{}, true, `{"card_a": 812, "card_b": 1290}`)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
	var body apiproto.ErrorBody
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body.Error.Code != apiproto.CodeNotFound {
		t.Errorf("code = %q, want %q", body.Error.Code, apiproto.CodeNotFound)
	}
	if want := "no automatic link between #812 and #1290"; body.Error.Message != want {
		t.Errorf("message = %q, want %q", body.Error.Message, want)
	}
}

// TestRejectLinkMissingCard checks that a missing card also gives 404.
//
// @created-by T025
// @spec FR-011
func TestRejectLinkMissingCard(t *testing.T) {
	rec := postReject(t, &fakeLinks{err: store.ErrNotFound}, true, `{"card_a": 1, "card_b": 2}`)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
}

// TestRejectLinkBadIDs checks that a bad id gives 400 with the field name and no call.
//
// @created-by T025
// @spec FR-011
func TestRejectLinkBadIDs(t *testing.T) {
	cases := []struct {
		name  string
		body  string
		field string
	}{
		{"missing a", `{"card_b": 2}`, "card_a"},
		{"missing b", `{"card_a": 2}`, "card_b"},
		{"zero a", `{"card_a": 0, "card_b": 2}`, "card_a"},
		{"negative b", `{"card_a": 1, "card_b": -3}`, "card_b"},
		{"equal", `{"card_a": 5, "card_b": 5}`, "card_b"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := &fakeLinks{removed: 1}
			rec := postReject(t, f, true, tc.body)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400; body %s", rec.Code, rec.Body.String())
			}
			var body apiproto.ErrorBody
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
				t.Fatalf("decode: %v", err)
			}
			if len(body.Error.Fields) != 1 || body.Error.Fields[0].Name != tc.field {
				t.Errorf("fields = %+v, want field %s", body.Error.Fields, tc.field)
			}
			if calls := f.callList(); len(calls) != 0 {
				t.Errorf("RejectLink was called %d times, want 0", len(calls))
			}
		})
	}
}

// TestRejectLinkBadBody checks 400 for a body that is not JSON.
//
// @created-by T025
func TestRejectLinkBadBody(t *testing.T) {
	rec := postReject(t, &fakeLinks{removed: 1}, true, `not json`)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
}

// TestRejectLinkUnavailableAndInternal checks 503 without the dependency and 500 on a store error.
//
// @created-by T025
func TestRejectLinkUnavailableAndInternal(t *testing.T) {
	if rec := postReject(t, nil, false, `{"card_a": 1, "card_b": 2}`); rec.Code != http.StatusServiceUnavailable {
		t.Errorf("no dependency: status = %d, want 503", rec.Code)
	}
	rec := postReject(t, &fakeLinks{err: errors.New("disk full")}, true, `{"card_a": 1, "card_b": 2}`)
	if rec.Code != http.StatusInternalServerError {
		t.Errorf("store error: status = %d, want 500", rec.Code)
	}
	if strings.Contains(rec.Body.String(), "disk full") {
		t.Errorf("the answer leaks the error text: %s", rec.Body.String())
	}
}
