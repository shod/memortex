package api

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/shod/memortex/pkg/apiproto"
)

// @created-by T020
// @spec FR-008
func TestWithRoutesJoinsMuxBehindMiddleware(t *testing.T) {
	ok := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("module")) })
	boom := http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic("secret internal detail") })
	h := New(Deps{}, append(testOptions(), WithRoutes([]Route{
		{Method: http.MethodGet, Pattern: "/mod/ok", Handler: ok},
		{Method: http.MethodGet, Pattern: "/mod/boom", Handler: boom},
	}))...).Handler()

	if rec := do(t, h, http.MethodGet, "/mod/ok"); rec.Code != http.StatusOK || rec.Body.String() != "module" {
		t.Fatalf("module route = %d %q, want 200 module", rec.Code, rec.Body.String())
	}
	if rec := do(t, h, http.MethodPost, "/mod/ok"); rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("wrong method = %d, want 405", rec.Code)
	}
	// The token check of the core runs before the module handler.
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/mod/ok", http.NoBody)
	req.Host = testHost()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("no token = %d, want 401", rec.Code)
	}
	// A panic of the module handler gives the core 500 answer.
	rec = do(t, h, http.MethodGet, "/mod/boom")
	if rec.Code != http.StatusInternalServerError || decodeError(t, rec).Code != apiproto.CodeInternal {
		t.Fatalf("panic = %d %q, want the core 500 body", rec.Code, rec.Body.String())
	}
}

// TestCoreRoutesListsTheServerTable checks that CoreRoutes names the real core routes.
//
// @created-by T021
// @modified-by T074
// @spec FR-018
func TestCoreRoutesListsTheServerTable(t *testing.T) {
	got := map[string]bool{}
	for _, r := range CoreRoutes() {
		got[r.Method+" "+r.Pattern] = true
	}
	for _, want := range []string{"GET /status", "POST /notes", "GET /events"} {
		if !got[want] {
			t.Errorf("CoreRoutes has no %q", want)
		}
	}
	// The exact route list of the open-source build is checked by TestOpenSourceSurface.
	if n := len((&Server{}).routes()); n != len(got) {
		t.Errorf("CoreRoutes has %d routes, the table has %d", len(got), n)
	}
}
