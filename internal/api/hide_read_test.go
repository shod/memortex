package api

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/pkg/apiproto"
)

// TestReadEndpointsHideAllInTeamOnly checks FR-025 for the HTTP read endpoints. In team-only mode
// with the allowlist state none or invalid, GET /search and GET /cards answer an empty list and
// GET /cards/{id} and GET /graph answer 404. With the state ok, or in normal mode, the data stays.
//
// @created-by phase-5-review
// @spec FR-025
func TestReadEndpointsHideAllInTeamOnly(t *testing.T) {
	cases := []struct {
		name     string
		state    string // "" leaves the fresh store (state none)
		teamOnly bool
		hidden   bool
	}{
		{"team-only none", "", true, true},
		{"team-only invalid", "invalid", true, true},
		{"team-only ok", "ok", true, false},
		{"normal none", "", false, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e := newSearchEnv(t, 0)
			if tc.state != "" {
				if _, err := e.st.ApplyScope(t.Context(), store.ScopeInput{BundleState: tc.state}); err != nil {
					t.Fatalf("ApplyScope: %v", err)
				}
			}
			e.h = New(Deps{Store: e.st}, append(testOptions(), WithTeamOnly(tc.teamOnly))...).Handler()
			id := e.decisionID

			search := decodeJSON[apiproto.SearchAnswer](t, e.get(t, "/search?q=sqlite"))
			page := decodeJSON[apiproto.CardPage](t, e.get(t, "/cards"))
			card := e.get(t, fmt.Sprintf("/cards/%d", id))
			graph := e.get(t, fmt.Sprintf("/graph?card=%d", id))
			projects := decodeJSON[apiproto.ProjectList](t, e.get(t, "/projects"))
			queue := decodeJSON[apiproto.QueueSummary](t, e.get(t, "/queue"))
			quality := decodeJSON[apiproto.QualityReport](t, e.get(t, "/quality"))

			if tc.hidden {
				if len(projects.Projects) != 0 {
					t.Errorf("projects %v; want none", projects.Projects)
				}
				if queue.Counts != (apiproto.QueueCounts{}) || len(queue.Failed) != 0 {
					t.Errorf("queue %+v; want zero counts and no failed segments", queue)
				}
				if quality.Total != 0 || len(quality.Worst) != 0 || len(quality.Groups) != 0 {
					t.Errorf("quality total %d, worst %d, groups %d; want 0", quality.Total, len(quality.Worst), len(quality.Groups))
				}
				if len(search.Hits) != 0 || len(page.Cards) != 0 {
					t.Errorf("hits %d, cards %d; want 0", len(search.Hits), len(page.Cards))
				}
				if card.Code != http.StatusNotFound || graph.Code != http.StatusNotFound {
					t.Errorf("card %d, graph %d; want 404", card.Code, graph.Code)
				}
				return
			}
			if len(search.Hits) == 0 || len(page.Cards) == 0 {
				t.Errorf("hits %d, cards %d; want data", len(search.Hits), len(page.Cards))
			}
			if len(projects.Projects) == 0 {
				t.Error("projects empty; want the seeded projects")
			}
			if card.Code != http.StatusOK || graph.Code != http.StatusOK {
				t.Errorf("card %d, graph %d; want 200", card.Code, graph.Code)
			}
		})
	}
}
