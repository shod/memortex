package panel

import (
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/shod/memortex/pkg/apiproto"
)

// Acceptance tests of the "Internal sources" panel on the sources page: the
// collector rows keep the interval and "Sync now", the internal rows show the
// kind, the card count and the last write time, and nothing about a sync.
//
// @created-by T003
// @spec tiny/261207-internal-sources

// internalWrite is the last write time of the manual internal source.
var internalWrite = time.Date(2026, 3, 10, 9, 30, 0, 0, time.UTC)

// internalBackend returns a fake with one collector and the four internal
// sources. Only the manual source has a write time.
func internalBackend() *fakeBackend {
	fb := newFakeBackend()
	wrote := apiproto.Time{Time: internalWrite}
	fb.OnSources.V = apiproto.SourceList{Sources: []apiproto.Source{
		{ID: 1, Name: "claude-code", Kind: "claude_code", Enabled: true, IntervalS: 300, Warnings: []apiproto.WarningDTO{}},
		{ID: 2, Name: "manual", Kind: "manual", Enabled: true, Internal: true, Cards: 3, LastWriteAt: &wrote, Warnings: []apiproto.WarningDTO{}},
		{ID: 3, Name: "Agent outcomes", Kind: "outcome", Enabled: true, Internal: true, Warnings: []apiproto.WarningDTO{}},
		{ID: 4, Name: "cases", Kind: "case", Enabled: true, Internal: true, Warnings: []apiproto.WarningDTO{}},
		{ID: 5, Name: "sync:abc", Kind: "brain_sync", Enabled: true, Internal: true, Warnings: []apiproto.WarningDTO{}},
	}}
	fb.OnStatus.V = apiproto.Status{State: "running"}
	return fb
}

// splitInternal cuts the page at the "Internal sources" heading.
func splitInternal(t *testing.T, body string) (collectors, internal string) {
	t.Helper()
	i := strings.Index(body, "<h2>Internal sources</h2>")
	if i < 0 {
		t.Fatal("page has no Internal sources panel")
	}
	return body[:i], body[i:]
}

func TestSourcesPageSplitsCollectorsAndInternal(t *testing.T) {
	srv, client := newTestPanel(t, internalBackend())
	login(t, srv, client)
	status, body := getBody(t, srv, client, "/sources")
	if status != http.StatusOK {
		t.Fatalf("status = %d, want 200", status)
	}
	collectors, internal := splitInternal(t, body)
	mustContain(t, collectors, "<h2>Collectors</h2>", "claude-code", "5 min")

	// The bar has "Sync all sources"; the row buttons are the "Sync now" ones.
	buttons := syncButtons(body)
	if len(buttons) != 1 {
		t.Fatalf("found %d Sync now buttons, want one (the collector)", len(buttons))
	}
	if !regexp.MustCompile(`(?s)name="source" value="claude-code">\s*<button[^>]*>\s*Sync now`).MatchString(body) {
		t.Error("the Sync now button is not the one of the collector")
	}
	if strings.Contains(internal, "Sync now") {
		t.Error("an internal source has a Sync now button")
	}

	mustContain(t, internal, "manual", "Agent outcomes", "cases", "sync:abc", "internal",
		"outcome", "brain_sync", "2026-03-10", `<td class="mono">3</td>`)
	for _, bad := range []string{"never synced", "5 min", "Interval", "Last sync"} {
		if strings.Contains(internal, bad) {
			t.Errorf("internal panel shows %q", bad)
		}
	}
	if got := strings.Count(internal, "no writes yet"); got != 3 {
		t.Errorf("found %d \"no writes yet\", want 3 (outcome, case, brain_sync)", got)
	}
	// The manual row shows the formatted write time, not the empty text.
	manual := regexp.MustCompile(`(?s)<span class="source-name">manual</span>.*?</tr>`).FindString(internal)
	if manual == "" {
		t.Fatal("no manual row in the internal panel")
	}
	mustContain(t, manual, formatDate(internalWrite))
	if strings.Contains(manual, "no writes yet") {
		t.Error("the manual row shows no writes yet")
	}
}

func TestSourcesListPartHasInternalPanel(t *testing.T) {
	srv, client := newTestPanel(t, internalBackend())
	login(t, srv, client)
	status, body := getBody(t, srv, client, "/parts/sources-list")
	if status != http.StatusOK {
		t.Fatalf("status = %d, want 200", status)
	}
	_, internal := splitInternal(t, body)
	mustContain(t, internal, "sync:abc", "no writes yet")
}
