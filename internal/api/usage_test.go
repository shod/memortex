package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/shod/memortex/pkg/apiproto"
)

// maxUsageIDs is the limit of contracts/http-api.md for POST /usage: at most 50
// ids in returned and opened together.
const maxUsageIDs = 50

// fakeUsage is a UsageRecorder with a fixed error. It records every call.
//
// @created-by T040
// @spec FR-005
type fakeUsage struct {
	mu    sync.Mutex
	err   error
	calls []apiproto.UsageRequest
}

func (f *fakeUsage) RecordUsage(_ context.Context, req apiproto.UsageRequest) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, req)

	return f.err
}

// callList returns a copy of the requests that RecordUsage received.
func (f *fakeUsage) callList() []apiproto.UsageRequest {
	f.mu.Lock()
	defer f.mu.Unlock()

	return slices.Clone(f.calls)
}

// usageEnv is a server with a fake UsageRecorder and a fake Pauser.
type usageEnv struct {
	rec    *fakeUsage
	pauser *fakePauser
	h      http.Handler
}

// newUsageEnv builds a server. withRecorder false leaves Deps.Usage unset.
func newUsageEnv(t *testing.T, withRecorder bool) *usageEnv {
	t.Helper()
	e := &usageEnv{rec: &fakeUsage{}, pauser: &fakePauser{}}
	deps := Deps{Pauser: e.pauser}
	if withRecorder {
		deps.Usage = e.rec
	}
	e.h = New(deps, testOptions()...).Handler()

	return e
}

// post sends POST /usage with the good token.
func (e *usageEnv) post(t *testing.T, body string) *httptest.ResponseRecorder {
	t.Helper()

	return doBody(t, e.h, http.MethodPost, "/usage", strings.NewReader(body))
}

// usageJSON builds a body with n ids in returned and m ids in opened.
func usageJSON(n, m int) string {
	ids := func(count int) string {
		parts := make([]string, count)
		for i := range parts {
			parts[i] = fmt.Sprint(i + 1)
		}

		return strings.Join(parts, ",")
	}

	return fmt.Sprintf(`{"tool":"search","returned":[%s],"opened":[%s]}`, ids(n), ids(m))
}

// TestUsageIs204AndPassesBody checks the 204 answer, the empty body and that the
// handler passes the decoded body to the recorder.
//
// @created-by T040
// @spec FR-005
func TestUsageIs204AndPassesBody(t *testing.T) {
	e := newUsageEnv(t, true)

	rec := e.post(t, `{"tool":"search","returned":[1,2,3],"opened":[2]}`)

	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204 (body %q)", rec.Code, rec.Body.String())
	}
	if rec.Body.Len() != 0 {
		t.Fatalf("body = %q, want empty", rec.Body.String())
	}
	calls := e.rec.callList()
	if len(calls) != 1 || calls[0].Tool != "search" ||
		!slices.Equal(calls[0].Returned, []int64{1, 2, 3}) || !slices.Equal(calls[0].Opened, []int64{2}) {
		t.Fatalf("recorder calls = %+v, want one call with the body", calls)
	}
}

// TestUsageAtLimitIs204 checks that exactly 50 ids in total are accepted.
//
// @created-by T040
// @spec FR-005
func TestUsageAtLimitIs204(t *testing.T) {
	e := newUsageEnv(t, true)

	rec := e.post(t, usageJSON(30, maxUsageIDs-30))

	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204 for %d ids (body %q)", rec.Code, maxUsageIDs, rec.Body.String())
	}
}

// TestUsageBadBodyIs400 checks that a body that is not valid gives 400 and that
// nothing is recorded.
//
// @created-by T040
// @spec FR-005
func TestUsageBadBodyIs400(t *testing.T) {
	bodies := map[string]string{
		"not json":      `not json`,
		"empty":         ``,
		"wrong id type": `{"tool":"search","returned":["a"],"opened":[]}`,
		"trailing data": `{"tool":"search","returned":[1],"opened":[]} {}`,
	}
	for name, body := range bodies {
		t.Run(name, func(t *testing.T) {
			e := newUsageEnv(t, true)

			rec := e.post(t, body)

			wantErrorCode(t, rec, http.StatusBadRequest, apiproto.CodeBadRequest)
			if n := len(e.rec.callList()); n != 0 {
				t.Fatalf("recorder calls = %d, want 0", n)
			}
		})
	}
}

// TestUsageTooManyIdsIs400 checks the limit of 50 ids in returned and opened
// together (contracts/http-api.md: "at most 50 ids in total").
//
// @created-by T040
// @spec FR-005
func TestUsageTooManyIdsIs400(t *testing.T) {
	cases := map[string]string{
		"51 in returned":     usageJSON(maxUsageIDs+1, 0),
		"51 in opened":       usageJSON(0, maxUsageIDs+1),
		"30 and 21 together": usageJSON(30, 21),
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			e := newUsageEnv(t, true)

			rec := e.post(t, body)

			wantErrorCode(t, rec, http.StatusBadRequest, apiproto.CodeBadRequest)
			if n := len(e.rec.callList()); n != 0 {
				t.Fatalf("recorder calls = %d, want 0", n)
			}
		})
	}
}

// TestUsageRequestHasNoTextField checks FR-005: the request type holds only the
// tool name and id lists, so no text can reach the store. The decoder of the API
// does not reject unknown fields, so the type is the guard.
//
// @created-by T040
// @spec FR-005
func TestUsageRequestHasNoTextField(t *testing.T) {
	typ := reflect.TypeFor[apiproto.UsageRequest]()
	idList := reflect.TypeFor[[]int64]()
	for i := range typ.NumField() {
		f := typ.Field(i)
		switch {
		case f.Name == "Tool" && f.Type.Kind() == reflect.String:
		case f.Type == idList:
		default:
			t.Errorf("field %s (%s) is not the tool name or an id list", f.Name, f.Type)
		}
	}
}

// TestUsageRecorderErrorIs500 checks that an error gives 500 and no detail.
//
// @created-by T040
// @spec FR-005
func TestUsageRecorderErrorIs500(t *testing.T) {
	e := newUsageEnv(t, true)
	e.rec.err = errors.New("disk full: secret-detail")

	rec := e.post(t, usageJSON(2, 1))

	wantErrorCode(t, rec, http.StatusInternalServerError, apiproto.CodeInternal)
	if strings.Contains(rec.Body.String(), "secret-detail") {
		t.Fatalf("answer holds the error detail: %q", rec.Body.String())
	}
}

// TestUsageWithoutRecorderIs503 checks the answer when Deps.Usage is unset.
//
// @created-by T040
// @spec FR-005
func TestUsageWithoutRecorderIs503(t *testing.T) {
	e := newUsageEnv(t, false)

	rec := e.post(t, usageJSON(1, 0))

	wantErrorCode(t, rec, http.StatusServiceUnavailable, apiproto.CodeUnavailable)
}

// TestUsageWorksWhilePaused checks that the user pause does not block usage.
//
// @created-by T040
// @spec FR-005
func TestUsageWorksWhilePaused(t *testing.T) {
	e := newUsageEnv(t, true)
	e.pauser.paused = true

	rec := e.post(t, usageJSON(1, 0))

	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204 while the pause is on (body %q)", rec.Code, rec.Body.String())
	}
}

// TestUsageWithoutTokenIs401 checks that the route is behind the token check.
//
// @created-by T040
// @spec FR-005
func TestUsageWithoutTokenIs401(t *testing.T) {
	e := newUsageEnv(t, true)
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/usage", strings.NewReader(usageJSON(1, 0)))
	req.Host = testHost()
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()

	e.h.ServeHTTP(rec, req)

	wantErrorCode(t, rec, http.StatusUnauthorized, apiproto.CodeUnauthorized)
	if n := len(e.rec.callList()); n != 0 {
		t.Fatalf("recorder calls = %d, want 0 without the token", n)
	}
}
