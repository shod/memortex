package panel

import (
	"html"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/shod/memortex/pkg/apiproto"
)

// Tests of the notice after "POST /sync" when the answer lists sources of a
// collector that the config switches off (contracts/outputs.md, "Panel").
//
// @created-by T013
// @spec FR-008

// msgCollectorOff is the fixed notice for a sync that skipped an off collector.
const msgCollectorOff = "The collector is off in the config. It did not sync."

// offSyncCases are the sync answers that list at least one off source.
var offSyncCases = []struct {
	name   string
	source string
	answer apiproto.SyncAnswer
}{
	{"one off source", "codex", apiproto.SyncAnswer{
		Started: []string{}, Busy: []string{}, Off: []string{"codex"},
	}},
	{"all sources, others start", "", apiproto.SyncAnswer{
		Started: []string{"claude-code", "notes"}, Busy: []string{}, Off: []string{"codex"},
	}},
	// The page has one notice. The off notice is required whenever "off" is
	// not empty, so it wins over the busy notice.
	{"all sources, one busy", "", apiproto.SyncAnswer{
		Started: []string{}, Busy: []string{"notes"}, Off: []string{"codex"},
	}},
}

func TestSourcesSyncOffShowsNotice(t *testing.T) {
	for _, tc := range offSyncCases {
		t.Run(tc.name+"/plain", func(t *testing.T) {
			fb := sourcesBackend()
			fb.OnSync.V = tc.answer
			r, srv, client := postForm(t, fb, "/sync", url.Values{"source": {tc.source}}, nil)
			if r.Status != http.StatusSeeOther || r.Location != "/sources?msg=off" {
				t.Fatalf("answer = %d %q, want 303 /sources?msg=off", r.Status, r.Location)
			}
			body := html.UnescapeString(followSources(t, srv, client, r))
			mustContain(t, body, msgCollectorOff)
			if hasFold(body, msgAlreadyRunning) {
				t.Error("page shows the busy notice next to the off notice")
			}
		})
		t.Run(tc.name+"/htmx", func(t *testing.T) {
			fb := sourcesBackend()
			fb.OnSync.V = tc.answer
			r, _, _ := postForm(t, fb, "/sync", url.Values{"source": {tc.source}}, map[string]string{"HX-Request": "true"})
			if r.Status != http.StatusOK {
				t.Fatalf("status = %d, want 200", r.Status)
			}
			mustContain(t, html.UnescapeString(r.Body), `id="sources-list"`, msgCollectorOff)
		})
	}
}

func TestSourcesSyncWithoutOffShowsNoOffNotice(t *testing.T) {
	fb := sourcesBackend()
	fb.OnSync.V = apiproto.SyncAnswer{Started: []string{"claude-code"}, Busy: []string{}, Off: []string{}}
	r, srv, client := postForm(t, fb, "/sync", url.Values{"source": {"claude-code"}}, nil)
	if r.Location != "/sources" {
		t.Errorf("Location = %q, want /sources without a notice", r.Location)
	}
	if body := html.UnescapeString(followSources(t, srv, client, r)); strings.Contains(body, msgCollectorOff) {
		t.Error("page shows the off notice for an answer with no off source")
	}
}
