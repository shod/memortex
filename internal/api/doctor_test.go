package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/internal/store/storetest"
	"github.com/shod/memortex/pkg/apiproto"
)

// fakeProber is a WriteProber with a fixed answer. It counts the calls.
type fakeProber struct {
	steps []string
	err   error
	calls int
}

func (f *fakeProber) WriteProbe(context.Context) ([]string, error) {
	f.calls++

	return f.steps, f.err
}

// postProbe sends POST /doctor/probe through the full handler. An empty auth sends no token.
func postProbe(t *testing.T, deps Deps, auth string) *httptest.ResponseRecorder {
	t.Helper()
	h := New(deps, testOptions()...).Handler()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/doctor/probe", http.NoBody)
	req.Host = testHost()
	if auth != "" {
		req.Header.Set("Authorization", "Bearer "+auth)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	return rec
}

// decodeProbe decodes the body of a 200 answer.
func decodeProbe(t *testing.T, rec *httptest.ResponseRecorder) apiproto.ProbeAnswer {
	t.Helper()
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body %q)", rec.Code, rec.Body.String())
	}
	var got apiproto.ProbeAnswer
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode %q: %v", rec.Body.String(), err)
	}

	return got
}

// @created-by T013
// @spec FR-060
func TestDoctorProbeSuccess(t *testing.T) {
	fake := &fakeProber{steps: []string{store.ProbeStepInsert, store.ProbeStepRead, store.ProbeStepRollback}}

	rec := postProbe(t, Deps{Probe: fake}, mwToken(1))

	got := decodeProbe(t, rec)
	if ct := rec.Header().Get("Content-Type"); ct != jsonContentType {
		t.Errorf("Content-Type = %q, want %q", ct, jsonContentType)
	}
	want := apiproto.ProbeAnswer{OK: true, Steps: []string{"insert", "read", "rollback"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("answer = %+v, want %+v", got, want)
	}
	if fake.calls != 1 {
		t.Errorf("WriteProbe calls = %d, want 1", fake.calls)
	}
}

// @created-by T013
// @spec FR-060
func TestDoctorProbeFailedStep(t *testing.T) {
	tests := []struct {
		name string
		step string
		msg  string
		done []string
	}{
		{"insert", store.ProbeStepInsert, "attempt to write a readonly database", nil},
		{"read", store.ProbeStepRead, "probe row not found", []string{"insert"}},
		{"rollback", store.ProbeStepRollback, "rollback failed", []string{"insert", "read"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			fake := &fakeProber{steps: tc.done, err: &store.ProbeError{Step: tc.step, Msg: tc.msg}}

			rec := postProbe(t, Deps{Probe: fake}, mwToken(1))

			got := decodeProbe(t, rec)
			if got.OK {
				t.Error("ok = true, want false")
			}
			if got.FailedStep != tc.step {
				t.Errorf("failed_step = %q, want %q", got.FailedStep, tc.step)
			}
			if got.Error != tc.msg {
				t.Errorf("error = %q, want %q", got.Error, tc.msg)
			}
		})
	}
}

// An error that is not a *store.ProbeError must not leak its text: the answer is still
// 200 with ok false.
//
// @created-by T013
// @spec FR-060
func TestDoctorProbeUnknownErrorIsNotLeaked(t *testing.T) {
	fake := &fakeProber{err: errors.New("open C:/Users/me/secret/brain.sqlite: boom")}

	rec := postProbe(t, Deps{Probe: fake}, mwToken(1))

	got := decodeProbe(t, rec)
	if got.OK {
		t.Error("ok = true, want false")
	}
	if strings.Contains(rec.Body.String(), "secret") {
		t.Errorf("body leaks the error text: %q", rec.Body.String())
	}
}

// @created-by T013
// @spec FR-062
func TestDoctorProbeNeedsToken(t *testing.T) {
	for _, tc := range []struct{ name, auth string }{
		{"no token", ""},
		{"wrong token", mwToken(2)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fake := &fakeProber{steps: []string{"insert", "read", "rollback"}}

			rec := postProbe(t, Deps{Probe: fake}, tc.auth)

			wantReject(t, rec, http.StatusUnauthorized, apiproto.CodeUnauthorized)
			if fake.calls != 0 {
				t.Errorf("WriteProbe calls = %d, want 0", fake.calls)
			}
		})
	}
}

// The probe leaves the card count unchanged and sends no SSE event.
//
// @created-by T013
// @spec FR-060
func TestDoctorProbeChangesNothing(t *testing.T) {
	st, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "brain.sqlite"), store.ReadWrite, storetest.WithInstance())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	before, err := st.Status(t.Context())
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	hub := NewHub()
	sub := hubSubscribe(t, hub)
	t.Cleanup(func() { hub.Unsubscribe(sub) })

	rec := postProbe(t, Deps{Store: st, Probe: st, Events: hub}, mwToken(1))

	got := decodeProbe(t, rec)
	if !got.OK || !reflect.DeepEqual(got.Steps, []string{"insert", "read", "rollback"}) {
		t.Errorf("answer = %+v, want ok with three steps", got)
	}
	after, err := st.Status(t.Context())
	if err != nil {
		t.Fatalf("Status after: %v", err)
	}
	if after.CardsTotal != before.CardsTotal {
		t.Errorf("cards_total = %d, want %d", after.CardsTotal, before.CardsTotal)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	if ev, err := sub.Next(ctx); err == nil {
		t.Errorf("SSE event %q sent, want none", ev.Name)
	}
}
