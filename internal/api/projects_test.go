package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/shod/memortex/internal/store/storetest"
	"github.com/shod/memortex/pkg/apiproto"
)

// decodeProjects decodes a 200 answer of GET /projects.
func decodeProjects(t *testing.T, rec *httptest.ResponseRecorder) apiproto.ProjectList {
	t.Helper()
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body %q)", rec.Code, rec.Body.String())
	}
	var ans apiproto.ProjectList
	if err := json.Unmarshal(rec.Body.Bytes(), &ans); err != nil {
		t.Fatalf("decode project list: %v (body %q)", err, rec.Body.String())
	}
	return ans
}

// @created-by T005
// @spec FR-001
func TestProjectsListsAllSlugsInOrder(t *testing.T) {
	e := newReadEnv(t)
	all, _ := storetest.SeedProjectSpread(t, e.st)

	ans := decodeProjects(t, e.get(t, "/projects"))

	if !slices.Equal(ans.Projects, all) {
		t.Fatalf("projects = %v, want %v", ans.Projects, all)
	}
}

// @created-by T005
// @spec FR-001
func TestProjectsEmptyStoreIsEmptyArray(t *testing.T) {
	e := newReadEnv(t)

	rec := e.get(t, "/projects")

	ans := decodeProjects(t, rec)
	if len(ans.Projects) != 0 {
		t.Fatalf("projects = %v, want none", ans.Projects)
	}
	if got := strings.TrimSpace(rec.Body.String()); got != `{"projects":[]}` {
		t.Fatalf("body = %q, want {\"projects\":[]}", got)
	}
}

// @created-by T005
// @spec FR-009
func TestProjectsWithoutTokenIs401(t *testing.T) {
	e := newReadEnv(t)
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/projects", http.NoBody)
	req.Host = testHost()
	rec := httptest.NewRecorder()

	e.h.ServeHTTP(rec, req)

	wantErrorCode(t, rec, http.StatusUnauthorized, "unauthorized")
}

// @created-by T005
// @spec FR-010
func TestProjectsWithoutStoreIs503Unavailable(t *testing.T) {
	h := New(Deps{}, testOptions()...).Handler()

	rec := do(t, h, http.MethodGet, "/projects")

	wantErrorCode(t, rec, http.StatusServiceUnavailable, "unavailable")
}

// @created-by T005
// @spec FR-009
func TestProjectsPostIs405(t *testing.T) {
	e := newReadEnv(t)

	rec := do(t, e.h, http.MethodPost, "/projects")

	wantErrorCode(t, rec, http.StatusMethodNotAllowed, "method_not_allowed")
}

// @created-by T005
// @spec FR-001
func TestProjectsIgnoresUnknownQueryParameters(t *testing.T) {
	e := newReadEnv(t)
	all, _ := storetest.SeedProjectSpread(t, e.st)

	ans := decodeProjects(t, e.get(t, "/projects?limit=1&foo=bar"))

	if !slices.Equal(ans.Projects, all) {
		t.Fatalf("projects = %v, want %v", ans.Projects, all)
	}
}

// @created-by T021
// @spec FR-011
func TestProjectsCallDoesNotChangeCardsOrSearch(t *testing.T) {
	e := newReadEnv(t)
	storetest.SeedProjectSpread(t, e.st)

	// searchCards returns the hit cards in answer order. The ranking numbers
	// (score, age_days) depend on the wall clock, so they are not compared.
	searchCards := func() []apiproto.ShortCard {
		t.Helper()
		ans := e.search(t, "q=spread")
		cards := make([]apiproto.ShortCard, 0, len(ans.Hits))
		for _, h := range ans.Hits {
			cards = append(cards, h.ShortCard)
		}
		return cards
	}
	cardsBody := func() string {
		t.Helper()
		rec := e.get(t, "/cards?limit=100")
		if rec.Code != http.StatusOK {
			t.Fatalf("GET /cards?limit=100 = %d, want 200 (body %q)", rec.Code, rec.Body.String())
		}
		return rec.Body.String()
	}

	cardsBefore, searchBefore := cardsBody(), searchCards()
	if len(searchBefore) == 0 {
		t.Fatal("search fixture matched no cards")
	}
	decodeProjects(t, e.get(t, "/projects"))

	if got := cardsBody(); got != cardsBefore {
		t.Fatalf("GET /cards changed after GET /projects")
	}
	if got := searchCards(); !slices.Equal(got, searchBefore) {
		t.Fatalf("GET /search changed after GET /projects: before %v, after %v", searchBefore, got)
	}
}

// @created-by T021
// @spec FR-011
func TestMCPServerDoesNotReferenceProjectsWithCards(t *testing.T) {
	dir := filepath.Join("..", "mcpserver")
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read dir %s: %v", dir, err)
	}
	scanned := 0
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".go") {
			continue
		}
		path := filepath.Join(dir, entry.Name())
		src, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read %s: %v", path, err)
		}
		scanned++
		if strings.Contains(string(src), "ProjectsWithCards") {
			t.Errorf("%s references ProjectsWithCards; MCP tools must not use it (FR-011)", path)
		}
	}
	if scanned == 0 {
		t.Fatalf("no Go files found in %s; the guard would pass silently", dir)
	}
}
