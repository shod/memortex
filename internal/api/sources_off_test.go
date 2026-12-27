package api

import (
	"net/http"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/internal/store/storetest"
	"github.com/shod/memortex/pkg/apiproto"
)

// sourcesOffEnv is an overview environment with a codex source and a manual
// source. Each one has a failed last sync run and an active warning. The codex
// source also has one item with one pending segment.
//
// @created-by T022
// @spec 042-agent-collector-switch/FR-009
type sourcesOffEnv struct {
	*overviewEnv
	codex, manual int64
	finished      time.Time
}

// newSourcesOffEnv seeds the store. The server of the embedded environment has
// no off kind; use withOff for a server with switches.
//
// @created-by T022
func newSourcesOffEnv(t *testing.T) *sourcesOffEnv {
	t.Helper()
	st, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "brain.sqlite"), store.ReadWrite, storetest.WithInstance())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	e := &sourcesOffEnv{
		overviewEnv: &overviewEnv{st: st, h: New(Deps{Store: st}, testOptions()...).Handler()},
		finished:    time.Date(2026, 11, 8, 10, 30, 0, 0, time.UTC),
	}
	e.codex = e.source(t, "codex", "codex", true, 900)
	e.manual = e.source(t, "manual", "notes", true, 60)
	for _, id := range []int64{e.codex, e.manual} {
		e.syncRun(t, id, e.finished, store.SyncRun{
			Status: "failed", ItemsNew: 4, SegmentsNew: 7, CardsCreated: 3, ParseErrors: 1, Error: "root is missing",
		})
		if err := e.st.RaiseWarning(t.Context(), store.SourceWarning{SourceID: id, Kind: "format", Message: "unknown line format"}); err != nil {
			t.Fatalf("RaiseWarning: %v", err)
		}
	}
	e.segment(t, e.codex, "one", "pending", 0, "")
	return e
}

// withOff replaces the server with one that has the given off kinds.
//
// @created-by T022
func (e *sourcesOffEnv) withOff(kinds ...string) {
	e.h = New(Deps{Store: e.st, OffKinds: kinds}, testOptions()...).Handler()
}

// TestSourcesOffCountsHiddenInTeamOnly checks FR-025 for the block collectors_off: in team-only
// mode with an allowlist state that is not ok, the stored counts are zero. The off kinds and the
// number of their sources stay, as the sources themselves stay in the list.
//
// @spec FR-025
// @spec 042-agent-collector-switch/FR-009
func TestSourcesOffCountsHiddenInTeamOnly(t *testing.T) {
	hidden := apiproto.CollectorOff{Kind: "codex", Sources: 1}
	full := apiproto.CollectorOff{Kind: "codex", Sources: 1, Sessions: 1, Segments: 1, Waiting: 1}
	cases := []struct {
		name     string
		state    string // "" leaves the fresh store (state none)
		teamOnly bool
		want     apiproto.CollectorOff
	}{
		{"team-only none", "", true, hidden},
		{"team-only invalid", "invalid", true, hidden},
		{"team-only ok", "ok", true, full},
		{"normal none", "", false, full},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e := newSourcesOffEnv(t)
			if tc.state != "" {
				if _, err := e.st.ApplyScope(t.Context(), store.ScopeInput{BundleState: tc.state}); err != nil {
					t.Fatalf("ApplyScope: %v", err)
				}
			}
			e.h = New(Deps{Store: e.st, OffKinds: []string{"codex"}},
				append(testOptions(), WithTeamOnly(tc.teamOnly))...).Handler()

			got := decodeJSON[apiproto.SourceList](t, e.get(t, "/sources")).CollectorsOff
			if want := []apiproto.CollectorOff{tc.want}; !slices.Equal(got, want) {
				t.Errorf("collectors_off = %+v, want %+v", got, want)
			}
		})
	}
}

// TestSourcesOffSource checks that a source of an off kind is marked, has no
// warning, no status and no error of the last sync, and keeps the times, the
// counters and the stored enabled value. Other sources do not change.
//
// @created-by T022
// @spec 042-agent-collector-switch/FR-009
func TestSourcesOffSource(t *testing.T) {
	e := newSourcesOffEnv(t)
	e.withOff("codex")

	rec := e.get(t, "/sources")
	list := decodeJSON[apiproto.SourceList](t, rec)

	off := sourceByName(t, list, "codex")
	if !off.DisabledByConfig || !off.Enabled || off.IntervalS != 900 {
		t.Errorf("codex = %+v, want disabled_by_config with the stored enabled value and interval", off)
	}
	if off.Warnings == nil || len(off.Warnings) != 0 {
		t.Errorf("codex warnings = %#v, want an empty non-nil list", off.Warnings)
	}
	ls := off.LastSync
	if ls == nil {
		t.Fatal("codex has no last_sync, want the times and counters of the stored run")
	}
	if ls.Status != "" || ls.Error != "" {
		t.Errorf("codex last_sync status = %q, error = %q, want both empty", ls.Status, ls.Error)
	}
	if ls.StartedAt.IsZero() || ls.FinishedAt == nil || !ls.FinishedAt.Equal(e.finished) {
		t.Errorf("codex last_sync times = %v, %v, want a start time and %v", ls.StartedAt, ls.FinishedAt, e.finished)
	}
	if ls.ItemsNew != 4 || ls.SegmentsNew != 7 || ls.CardsCreated != 3 || ls.ParseErrors != 1 {
		t.Errorf("codex last_sync = %+v, want the stored counters", ls)
	}
	if !strings.Contains(rec.Body.String(), `"warnings":[]`) {
		t.Errorf("body = %s, want an empty warning list", rec.Body.String())
	}

	on := sourceByName(t, list, "notes")
	if on.DisabledByConfig || len(on.Warnings) != 1 {
		t.Errorf("notes = %+v, want an unchanged source with its warning", on)
	}
	if on.LastSync == nil || on.LastSync.Status != "failed" || on.LastSync.Error != "root is missing" {
		t.Errorf("notes last_sync = %+v, want the stored status and error", on.LastSync)
	}

	want := []apiproto.CollectorOff{{Kind: "codex", Sources: 1, Sessions: 1, Segments: 1, Cards: 0, Waiting: 1}}
	if !slices.Equal(list.CollectorsOff, want) {
		t.Errorf("collectors_off = %+v, want %+v", list.CollectorsOff, want)
	}

	// No stored row changed: a server without the switch shows everything again.
	e.h = New(Deps{Store: e.st}, testOptions()...).Handler()
	again := sourceByName(t, decodeJSON[apiproto.SourceList](t, e.get(t, "/sources")), "codex")
	if len(again.Warnings) != 1 || again.LastSync == nil || again.LastSync.Status != "failed" || again.LastSync.Error == "" {
		t.Errorf("codex without the switch = %+v, want the stored warning, status and error", again)
	}
}

// TestSourcesOffKindWithoutSource checks that an off kind with no source row has
// an entry with zero counts, in the order of the off kinds, also on an empty store.
//
// @created-by T022
// @spec 042-agent-collector-switch/FR-009
func TestSourcesOffKindWithoutSource(t *testing.T) {
	e := newOverviewEnv(t, time.Date(2026, 11, 8, 12, 0, 0, 0, time.UTC), time.UTC)
	e.h = New(Deps{Store: e.st, OffKinds: []string{"claude_code", "cursor"}}, testOptions()...).Handler()

	list := decodeJSON[apiproto.SourceList](t, e.get(t, "/sources"))
	if list.Sources == nil || len(list.Sources) != 0 {
		t.Errorf("sources = %#v, want an empty non-nil list", list.Sources)
	}
	want := []apiproto.CollectorOff{{Kind: "claude_code"}, {Kind: "cursor"}}
	if !slices.Equal(list.CollectorsOff, want) {
		t.Errorf("collectors_off = %+v, want %+v", list.CollectorsOff, want)
	}
}

// TestSourcesOffCountsError checks that a store that cannot be read gives the
// fixed internal error and no partial list.
//
// @created-by T022
// @spec 042-agent-collector-switch/FR-009
func TestSourcesOffCountsError(t *testing.T) {
	e := newSourcesOffEnv(t)
	e.withOff("codex")
	if err := e.st.Close(); err != nil {
		t.Fatalf("close store: %v", err)
	}
	rec := do(t, e.h, http.MethodGet, "/sources")
	if rec.Code != http.StatusInternalServerError || strings.Contains(rec.Body.String(), "collectors_off") {
		t.Errorf("GET /sources on a closed store = %d %q, want 500 without a list", rec.Code, rec.Body.String())
	}
}

// jsonTime matches one RFC 3339 time value of an answer.
var jsonTime = regexp.MustCompile(`"\d{4}-\d{2}-\d{2}T[^"]*"`)

// TestSourcesNoSwitchKeepsOldForm checks that with all switches on the JSON of
// GET /sources is the same as before the switches existed: no disabled_by_config
// and no collectors_off. Only the time values are replaced before the compare.
// The manual source "notes" is an internal source, so it carries "internal": true.
//
// @created-by T022
// @modified-by T002
// @spec 042-agent-collector-switch/SC-005
// @spec tiny/261207-internal-sources
func TestSourcesNoSwitchKeepsOldForm(t *testing.T) {
	const run = `"last_sync":{"started_at":"T","finished_at":"T","status":"failed",` +
		`"items_new":4,"segments_new":7,"cards_created":3,"parse_errors":1,"error":"root is missing"}`
	warning := func(source string) string {
		return `"warnings":[{"source":"` + source + `","kind":"format","message":"unknown line format","raised_at":"T"}]`
	}
	for name, kinds := range map[string][]string{"nil": nil, "empty": {}} {
		t.Run(name, func(t *testing.T) {
			e := newSourcesOffEnv(t)
			e.withOff(kinds...)

			got := jsonTime.ReplaceAllString(strings.TrimSpace(e.get(t, "/sources").Body.String()), `"T"`)
			want := `{"sources":[` +
				`{"id":` + strconv.FormatInt(e.codex, 10) + `,"name":"codex","kind":"codex","enabled":true,"interval_s":900,` +
				run + `,` + warning("codex") + `},` +
				`{"id":` + strconv.FormatInt(e.manual, 10) + `,"name":"notes","kind":"manual","enabled":true,"interval_s":60,` +
				run + `,` + warning("notes") + `,"internal":true}]}`
			if got != want {
				t.Errorf("GET /sources without a switch:\n got %s\nwant %s", got, want)
			}
		})
	}
}
