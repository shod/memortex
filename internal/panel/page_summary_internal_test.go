package panel

import (
	"net/http"
	"strings"
	"testing"

	"github.com/shod/memortex/pkg/apiproto"
)

// Acceptance tests of the summary Sources panel with internal sources: a
// collector keeps "never synced", an internal source shows the badge and the
// last write time with the card count, and nothing about a sync.
//
// @created-by T004
// @spec tiny/261207-internal-sources

// summaryInternalBackend returns a fake with one never-synced collector and two
// internal sources; only the manual one has a write time.
func summaryInternalBackend() *fakeBackend {
	fb := newFakeBackend()
	wrote := apiproto.Time{Time: internalWrite}
	fb.OnSources.V = apiproto.SourceList{Sources: []apiproto.Source{
		{ID: 1, Name: "claude-code", Kind: "claude_code", Enabled: true, IntervalS: 300, Warnings: []apiproto.WarningDTO{}},
		{ID: 2, Name: "manual", Kind: "manual", Enabled: true, Internal: true, Cards: 3, LastWriteAt: &wrote, Warnings: []apiproto.WarningDTO{}},
		{ID: 3, Name: "cases", Kind: "case", Enabled: true, Internal: true, Warnings: []apiproto.WarningDTO{}},
	}}
	fb.OnStatus.V = apiproto.Status{State: "running"}
	return fb
}

func TestSummarySourcesShowsInternalRows(t *testing.T) {
	srv, client := newTestPanel(t, summaryInternalBackend())
	login(t, srv, client)
	status, body := getBody(t, srv, client, "/")
	if status != http.StatusOK {
		t.Fatalf("status = %d, want 200", status)
	}
	i := strings.Index(body, `id="summary-sources"`)
	if i < 0 {
		t.Fatal("page has no summary-sources panel")
	}
	panel := body[i:]
	mustContain(t, panel, "claude-code", "never synced", "internal",
		"last write "+formatDate(internalWrite)+" · 3 cards", "no writes yet")
	if got := strings.Count(panel, "never synced"); got != 1 {
		t.Errorf("found %d \"never synced\", want 1 (the collector only)", got)
	}
}

func TestSummarySourcesPartShowsInternalRows(t *testing.T) {
	srv, client := newTestPanel(t, summaryInternalBackend())
	login(t, srv, client)
	status, body := getBody(t, srv, client, "/parts/summary-sources")
	if status != http.StatusOK {
		t.Fatalf("status = %d, want 200", status)
	}
	mustContain(t, body, "3 cards", "no writes yet")
	if got := strings.Count(body, "never synced"); got != 1 {
		t.Errorf("found %d \"never synced\", want 1", got)
	}
}
