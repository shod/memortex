package panel

import (
	"html"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/shod/memortex/pkg/apiproto"
)

// Tests of the sources page and of the source list of the summary page for the
// collectors that the config switches off (contracts/outputs.md, "Panel";
// research R7).
//
// @created-by T024
// @spec 042-agent-collector-switch/FR-009

const (
	offBadge       = `<span class="state state-none">disabled (config)</span>`
	offStoredCodex = "stored for kind codex: 12 sessions, 40 segments, 31 cards, 3 waiting"
	offListPath    = "/parts/sources-list"
	offSummaryPath = "/parts/summary-sources"
)

// offBackend returns a fake with one source that is on, two sources of the off
// kind "codex" and the off kind "cursor" with no source. The off sources carry a
// failed run, an unfinished run and a warning, so the tests see that the panel
// hides these states itself.
func offBackend() *fakeBackend {
	fb := newFakeBackend()
	at := apiproto.Time{Time: time.Date(2026, 3, 10, 11, 50, 0, 0, time.UTC)}
	fb.OnSources.V = apiproto.SourceList{
		Sources: []apiproto.Source{
			{ID: 1, Name: "claude-code", Kind: "claude_code", Enabled: true, IntervalS: 300, Warnings: []apiproto.WarningDTO{}},
			{
				ID: 2, Name: "codex-home", Kind: "codex", Enabled: true, IntervalS: 900, DisabledByConfig: true,
				LastSync: &apiproto.SyncInfo{
					StartedAt: at, FinishedAt: &at, Status: "failed", ItemsNew: 17, CardsCreated: 23,
					Error: "old run error",
				},
				Warnings: []apiproto.WarningDTO{{Source: "codex-home", Kind: "format", Message: "old format warning", RaisedAt: at}},
			},
			{
				ID: 3, Name: "codex-work", Kind: "codex", Enabled: true, IntervalS: 900, DisabledByConfig: true,
				LastSync: &apiproto.SyncInfo{StartedAt: at}, Warnings: []apiproto.WarningDTO{},
			},
		},
		CollectorsOff: []apiproto.CollectorOff{
			{Kind: "codex", Sources: 2, Sessions: 12, Segments: 40, Cards: 31, Waiting: 3},
			{Kind: "cursor"},
		},
	}
	fb.OnStatus.V = apiproto.Status{State: "running"}
	return fb
}

// offBody logs in and returns the unescaped body of GET path.
func offBody(t *testing.T, fb Backend, path string) string {
	t.Helper()
	srv, client := newTestPanel(t, fb)
	login(t, srv, client)
	status, body := getBody(t, srv, client, path)
	if status != http.StatusOK {
		t.Fatalf("GET %s: status = %d, want 200", path, status)
	}
	return html.UnescapeString(body)
}

// mustNotShow fails for each text that the body holds.
func mustNotShow(t *testing.T, body string, texts ...string) {
	t.Helper()
	for _, s := range texts {
		if strings.Contains(body, s) {
			t.Errorf("page contains %q", s)
		}
	}
}

// mustCount fails when the body does not hold text exactly want times.
func mustCount(t *testing.T, body, text string, want int) {
	t.Helper()
	if got := strings.Count(body, text); got != want {
		t.Errorf("page holds %q %d times, want %d", text, got, want)
	}
}

func TestSourcesPageShowsOffCollectors(t *testing.T) {
	for _, path := range []string{"/sources", offListPath} {
		t.Run(path, func(t *testing.T) {
			body := offBody(t, offBackend(), path)
			// Two off sources and one off kind with no source.
			mustCount(t, body, offBadge, 3)
			// The counts belong to the kind, so they show once for two sources.
			mustCount(t, body, offStoredCodex, 1)
			mustContain(t, body, "cursor", "no source yet", "2026-03-10", "items 17", "cards 23")
			mustNotShow(t, body, "old run error", "old format warning", "state-fail", ">failed<", ">syncing<",
				`<span class="state state-none"></span>`)
			if n := len(syncButtons(body)); n != 1 {
				t.Errorf("page has %d Sync now buttons, want 1", n)
			}
			mustNotShow(t, body, `value="codex-home"`, `value="codex-work"`)
			// The counts row follows the last source of the kind.
			if strings.Index(body, offStoredCodex) < strings.Index(body, "codex-work") {
				t.Error("the stored counts come before the last source of the kind")
			}
			// The panel head counts the sources, not the extra rows.
			mustMatch(t, body, `<span class="mono muted">3</span>`)
		})
	}
}

func TestSummaryShowsOffCollectors(t *testing.T) {
	for _, path := range []string{"/", offSummaryPath} {
		t.Run(path, func(t *testing.T) {
			body := offBody(t, offBackend(), path)
			mustCount(t, body, offBadge, 3)
			mustCount(t, body, offStoredCodex, 1)
			mustContain(t, body, "cursor", "no source yet", "+17 items", "+23 cards")
			mustNotShow(t, body, "old run error", "old format warning", "state-fail", ">failed<")
		})
	}
	// The part has only the source list: no off source looks like it runs now.
	mustNotShow(t, offBody(t, offBackend(), offSummaryPath), ">running<", "Sync now")
}

func TestOffKindsWithoutAnySource(t *testing.T) {
	fb := newFakeBackend()
	fb.OnSources.V = apiproto.SourceList{CollectorsOff: []apiproto.CollectorOff{{Kind: "codex"}, {Kind: "cursor"}}}
	fb.OnStatus.V = apiproto.Status{State: "running"}
	for _, path := range []string{offListPath, offSummaryPath} {
		t.Run(path, func(t *testing.T) {
			body := offBody(t, fb, path)
			mustCount(t, body, offBadge, 2)
			mustContain(t, body, "codex", "cursor", "no source yet")
			mustNotShow(t, body, "No sources yet.", "stored for kind")
		})
	}
}

func TestOffKindTextIsEscaped(t *testing.T) {
	fb := newFakeBackend()
	fb.OnSources.V = apiproto.SourceList{
		Sources: []apiproto.Source{{ID: 1, Name: "a", Kind: "<b>one</b>", DisabledByConfig: true}},
		CollectorsOff: []apiproto.CollectorOff{
			{Kind: "<b>one</b>", Sources: 1},
			{Kind: "<i>two</i>"},
		},
	}
	fb.OnStatus.V = apiproto.Status{State: "running"}
	srv, client := newTestPanel(t, fb)
	login(t, srv, client)
	for _, path := range []string{offListPath, offSummaryPath} {
		_, body := getBody(t, srv, client, path)
		mustNotShow(t, body, "<b>one", "<i>two")
		mustContain(t, body, "&lt;b&gt;one", "&lt;i&gt;two")
	}
}

func TestPagesWithoutSwitchShowNoOffText(t *testing.T) {
	for _, path := range []string{offListPath, offSummaryPath} {
		t.Run(path, func(t *testing.T) {
			mustNotShow(t, offBody(t, sourcesBackend(), path), "disabled (config)", "stored for kind", "no source yet")
		})
	}
}

func TestStateOfDisabledByConfigIsNeutral(t *testing.T) {
	if got := stateOf(stateDisabledByConfig); got.Kind != "none" || got.Word != "disabled (config)" {
		t.Errorf("stateOf = %+v, want the neutral badge", got)
	}
}
