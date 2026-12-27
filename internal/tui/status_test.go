package tui

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/shod/memortex/pkg/apiproto"
)

// @created-by T029
//
// Tests of the status screen (spec US4 scenarios 1 to 5, FR-030 to FR-032,
// research R6). The expected texts follow the layout of feature 026
// (docs/design/tui-visual.md, Status):
//
//	● running   v0.3.1   up since 2026-11-08 09:30 (local time)   updated 3 s ago
//	cards          128
//	queue          ■■■■■ 5 pending   ■■ 2 processing   ■ 1 failed
//	carder         ◇ paused · budget — resumes 2026-11-09 00:00 (local time)
//	paused         yes | no  (the user pause flag)
//	api            ● on  127.0.0.1:47821
//	syncing        claude codex  (only while a sync runs)
//	Warnings N, then one ▲ line per warning; "Warnings 0" when there is none
//
// @modified-by T026

// statusAnswer builds a full Status answer. Times are UTC; the test location
// is Europe/Warsaw (+1 h in November).
//
// @created-by T029
func statusAnswer() apiproto.Status {
	resume := apiproto.Time{Time: time.Date(2026, 11, 8, 23, 0, 0, 0, time.UTC)}
	return apiproto.Status{
		State:      "running",
		Version:    "0.3.1",
		StartedAt:  apiproto.Time{Time: time.Date(2026, 11, 8, 8, 30, 0, 0, time.UTC)},
		CardsTotal: 128,
		Queue:      apiproto.StatusQueue{Pending: 5, Processing: 2, Failed: 1},
		Carder:     apiproto.CarderStatus{State: apiproto.CarderPausedBudget, ResumeAt: &resume},
		Paused:     false,
		API:        apiproto.APIStatus{State: apiproto.APIOn, Addr: testAddr},
		Warnings: []apiproto.WarningDTO{{
			Source: "claude", Kind: "format", Message: "unknown line type seen",
			RaisedAt: apiproto.Time{Time: time.Date(2026, 11, 8, 9, 0, 0, 0, time.UTC)},
		}},
	}
}

// statusBackend answers Status with the value that *answer points to now, so a
// test can change the daemon between two calls.
//
// @created-by T029
func statusBackend(answer *apiproto.Status) *fakeBackend {
	fb := runningBackend()
	fb.OnStatus = func(context.Context) (apiproto.Status, error) { return *answer, nil }
	return fb
}

// statusScreenModel connects the model and opens the status screen with key 3.
//
// @created-by T029
func statusScreenModel(t *testing.T, fb *fakeBackend) Model {
	t.Helper()
	m := connectedModel(t, fb)
	m, _ = send(m, key("3"))
	if m.screen != screenStatus {
		t.Fatalf("screen = %v, want the status screen", m.screen)
	}
	return m
}

// wantView fails when the view lacks one of the texts.
//
// @created-by T029
func wantView(t *testing.T, m Model, texts ...string) {
	t.Helper()
	v := viewText(m)
	for _, s := range texts {
		if !strings.Contains(v, s) {
			t.Errorf("view lacks %q:\n%s", s, v)
		}
	}
}

// dirtyTick sends one status tick and returns the model.
//
// @created-by T029
func dirtyTick(m Model) Model {
	m, _ = send(m, statusTickMsg{})
	return m
}

// TestStatusScreenShowsEveryField is US4 scenario 1 and FR-030.
func TestStatusScreenShowsEveryField(t *testing.T) {
	answer := statusAnswer()
	m := statusScreenModel(t, statusBackend(&answer))
	if m.status.last.CardsTotal != 128 {
		t.Fatalf("status.last.CardsTotal = %d, want 128 (onStatus must keep the answer)", m.status.last.CardsTotal)
	}
	wantView(t, m,
		"● running", "v0.3.1",
		"up since 2026-11-08 09:30",
		"cards          128",
		"5 pending", "2 processing", "1 failed",
		"◇ paused · budget", "resumes 2026-11-09 00:00",
		"paused         no",
		"● on  "+testAddr,
		"claude", "format", "unknown line type seen",
	)
}

// TestStatusStateLineShowsEdition checks the short edition after the version.
//
// @created-by T003
func TestStatusStateLineShowsEdition(t *testing.T) {
	cases := []struct {
		name, edition, version string
		want                   string
		absent                 []string
	}{
		{"enterprise", apiproto.EditionEnterprise, "9bd91e7", "v9bd91e7 EE", []string{"CE"}},
		{"community", apiproto.EditionCommunity, "9bd91e7", "v9bd91e7 CE", []string{"EE"}},
		{"empty edition", "", "9bd91e7", "v9bd91e7", []string{"CE", "EE"}},
		{"unknown edition", "gold", "9bd91e7", "v9bd91e7", []string{"CE", "EE", "gold"}},
		{"edition without version", apiproto.EditionEnterprise, "", "EE", []string{"CE"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			answer := statusAnswer()
			answer.Version, answer.Edition = tc.version, tc.edition
			m := statusScreenModel(t, statusBackend(&answer))
			wantView(t, m, tc.want)
			v := viewText(m)
			for _, s := range tc.absent {
				if strings.Contains(v, s) {
					t.Errorf("view contains %q, want none:\n%s", s, v)
				}
			}
		})
	}
}

func TestStatusScreenShowsUserPauseFlag(t *testing.T) {
	answer := statusAnswer()
	answer.Paused = true
	m := statusScreenModel(t, statusBackend(&answer))
	wantView(t, m, "paused         yes")
}

func TestStatusScreenShowsNoWarningsWhenThereAreNone(t *testing.T) {
	answer := statusAnswer()
	answer.Warnings = nil
	m := statusScreenModel(t, statusBackend(&answer))
	wantView(t, m, "Warnings 0")
}

func TestStatusScreenShowsAPIFailure(t *testing.T) {
	answer := statusAnswer()
	answer.API = apiproto.APIStatus{State: apiproto.APIFailed, Reason: "port_in_use"}
	m := statusScreenModel(t, statusBackend(&answer))
	wantView(t, m, "● failed", "port_in_use")
}

// TestStatusUpdatedAgoUsesTheClock checks "updated <n> s ago" with the fake clock.
func TestStatusUpdatedAgoUsesTheClock(t *testing.T) {
	answer := statusAnswer()
	m, _, clock := connTestModel(t, statusBackend(&answer))
	m, _ = send(m, runCmd(m.Init())...)
	m, _ = send(m, key("3"))
	wantView(t, m, "updated 0 s ago")
	if !m.status.updated.Equal(testNow) {
		t.Fatalf("status.updated = %v, want %v", m.status.updated, testNow)
	}
	clock.t = testNow.Add(3 * time.Second)
	wantView(t, m, "updated 3 s ago")
}

// TestStatusSyncSetFollowsEventsAtOnce is US4 scenario 2: the source joins and
// leaves the syncing set without a Status call.
func TestStatusSyncSetFollowsEventsAtOnce(t *testing.T) {
	answer := statusAnswer()
	fb := statusBackend(&answer)
	m := statusScreenModel(t, fb)
	before := len(fb.CallsOf("Status"))

	m, _ = send(m, eventMsg{event: testEvent(1, apiproto.EventSyncStarted, `{"source":"claude"}`)})
	if !m.status.syncing["claude"] {
		t.Fatalf("sync.started did not add claude: %v", m.status.syncing)
	}
	wantView(t, m, "syncing        claude")

	m, _ = send(m, eventMsg{event: testEvent(2, apiproto.EventSyncStarted, `{"source":"codex"}`)})
	if !m.status.syncing["claude"] || !m.status.syncing["codex"] {
		t.Fatalf("syncing = %v, want claude and codex", m.status.syncing)
	}

	m, _ = send(m, eventMsg{event: testEvent(3, apiproto.EventSyncFinished, `{"source":"claude"}`)})
	if m.status.syncing["claude"] || !m.status.syncing["codex"] {
		t.Fatalf("after sync.finished syncing = %v, want only codex", m.status.syncing)
	}
	if v := viewText(m); strings.Contains(v, "syncing        claude") {
		t.Fatalf("view still shows claude as syncing:\n%s", v)
	}
	if n := len(fb.CallsOf("Status")); n != before {
		t.Fatalf("the events made %d Status calls before any tick, want 0", n-before)
	}
}

// TestStatusEventsMakeOneCallAtTheNextTick checks R6: events set statusDirty
// and the next tick makes one call, also after five events in a row.
func TestStatusEventsMakeOneCallAtTheNextTick(t *testing.T) {
	answer := statusAnswer()
	fb := statusBackend(&answer)
	m := statusScreenModel(t, fb)
	before := len(fb.CallsOf("Status"))

	for i := uint64(1); i <= 5; i++ {
		m, _ = send(m, eventMsg{event: testEvent(i, apiproto.EventSegmentQueued, `{}`)})
	}
	if !m.statusDirty {
		t.Fatal("events did not set statusDirty")
	}
	if n := len(fb.CallsOf("Status")); n != before {
		t.Fatalf("Status called %d times before the tick, want 0", n-before)
	}
	m = dirtyTick(m)
	if n := len(fb.CallsOf("Status")); n != before+1 {
		t.Fatalf("Status calls after the tick = %d, want exactly 1", n-before)
	}
	_ = dirtyTick(m)
	if n := len(fb.CallsOf("Status")); n != before+1 {
		t.Fatalf("a clean tick called Status again (%d calls)", n-before)
	}
}

// TestStatusCardCreatedShowsNewCount is US4 scenario 2: the new counts.
func TestStatusCardCreatedShowsNewCount(t *testing.T) {
	answer := statusAnswer()
	m := statusScreenModel(t, statusBackend(&answer))
	answer.CardsTotal = 129
	answer.Queue.Pending = 4
	m, _ = send(m, eventMsg{event: testEvent(1, apiproto.EventCardCreated, `{"id":9}`)})
	m = dirtyTick(m)
	wantView(t, m, "cards          129", "4 pending")
}

// TestStatusBudgetExhaustedShowsPausedCarder is US4 scenario 3.
func TestStatusBudgetExhaustedShowsPausedCarder(t *testing.T) {
	answer := statusAnswer()
	answer.Carder = apiproto.CarderStatus{State: apiproto.CarderWorking}
	m := statusScreenModel(t, statusBackend(&answer))
	wantView(t, m, "carder         working")

	resume := apiproto.Time{Time: time.Date(2026, 11, 9, 5, 15, 0, 0, time.UTC)}
	answer.Carder = apiproto.CarderStatus{State: apiproto.CarderPausedBudget, ResumeAt: &resume}
	m, _ = send(m, eventMsg{event: testEvent(1, apiproto.EventBudgetExhausted, `{}`)})
	m = dirtyTick(m)
	if got := m.status.last.Carder.State; got != apiproto.CarderPausedBudget {
		t.Fatalf("status.last.Carder.State = %q, want paused_budget", got)
	}
	wantView(t, m, "◇ paused · budget", "resumes 2026-11-09 06:15")
}

// TestStatusWarningEventsShowTheWarning is US4 scenario 4.
func TestStatusWarningEventsShowTheWarning(t *testing.T) {
	for _, name := range []string{apiproto.EventFormatWarning, apiproto.EventRetentionWarning} {
		t.Run(name, func(t *testing.T) {
			kind := strings.TrimSuffix(name, ".warning")
			answer := statusAnswer()
			answer.Warnings = nil
			m := statusScreenModel(t, statusBackend(&answer))
			wantView(t, m, "Warnings 0")

			answer.Warnings = []apiproto.WarningDTO{{Source: "codex", Kind: kind, Message: "file is too old"}}
			m, _ = send(m, eventMsg{event: testEvent(1, name, `{"source":"codex"}`)})
			if len(m.status.last.Warnings) != 0 {
				t.Fatal("the warning showed up before the status call")
			}
			m = dirtyTick(m)
			wantView(t, m, "codex", kind, "file is too old")
		})
	}
}

// TestStatusLostStreamReadsStatusAgain is US4 scenario 5 on the status screen:
// the stream ends with an error, the daemon still answers, the screen reads
// the status and a new stream is opened.
func TestStatusLostStreamReadsStatusAgain(t *testing.T) {
	answer := statusAnswer()
	fb := statusBackend(&answer)
	m := statusScreenModel(t, fb)
	statusBefore := len(fb.CallsOf("Status"))
	eventsBefore := len(fb.CallsOf("Events"))

	answer.CardsTotal = 200
	// @modified-by T031: a stream that lives less than streamHealthyAfter is
	// reopened only after a delay (review-phase-4), and the test seam fires no
	// timer. Move the clock, so this stream counts as healthy and reopens at once.
	m.now = func() time.Time { return testNow.Add(streamHealthyAfter) }
	fb.Stream.End(errors.New("stream reset"))
	m, _ = send(m, runCmd(testWait(m.stream))...)
	m = dirtyTick(m)
	if n := len(fb.CallsOf("Status")); n <= statusBefore {
		t.Fatalf("Status calls = %d, want more than %d after the stream ended", n, statusBefore)
	}
	if n := len(fb.CallsOf("Events")); n <= eventsBefore {
		t.Fatalf("Events calls = %d, want more than %d (a new stream)", n, eventsBefore)
	}
	wantView(t, m, "cards          200")
}

// controlMethods are the Backend methods the status screen must never call.
// The fake backend has none of them, so the call log proves it (FR-032).
var controlMethods = []string{"Sync", "Pause", "Resume", "UpdateSettings"}

// TestStatusScreenKeysCallNoControlMethod presses every printable key on the
// status screen and checks the call log (FR-032).
//
// @modified-by T014
func TestStatusScreenKeysCallNoControlMethod(t *testing.T) {
	allowed := map[string]bool{
		"Status": true, "Search": true, "Cards": true, "Card": true,
		"Events": true, "Rediscover": true, "Projects": true,
	}
	answer := statusAnswer()
	fb := statusBackend(&answer)
	base := statusScreenModel(t, fb)
	for r := rune(0x20); r <= 0x7e; r++ {
		s := string(r)
		if r == ' ' {
			s = "space"
		}
		m := base
		m.screen = screenStatus
		send(m, key(s))
	}
	for _, c := range fb.Calls() {
		if !allowed[c.Method] {
			t.Errorf("the status screen called %s", c.Method)
		}
		for _, name := range controlMethods {
			if c.Method == name {
				t.Errorf("the status screen called the control method %s", name)
			}
		}
	}
}

// TestStatusPausedDaemonShowsPausedAndSearchWorks: a paused daemon shows
// "paused: yes" and the search screen still works (US4, FR-032).
func TestStatusPausedDaemonShowsPausedAndSearchWorks(t *testing.T) {
	answer := statusAnswer()
	answer.Paused = true
	answer.Carder = apiproto.CarderStatus{State: apiproto.CarderPausedUser}
	fb := statusBackend(&answer)
	fb.OnSearch = func(_ context.Context, p apiproto.SearchParams) (apiproto.SearchAnswer, error) {
		return apiproto.SearchAnswer{Query: p.Query, Hits: makeHits("found", 2)}, nil
	}
	m := statusScreenModel(t, fb)
	wantView(t, m, "paused         yes", "◇ paused · user")

	m, _ = send(m, key("1"))
	if m.screen != screenSearch {
		t.Fatalf("screen = %v, want search", m.screen)
	}
	m = doSearch(m, "sqlite")
	if n := len(fb.CallsOf("Search")); n != 1 {
		t.Fatalf("Search calls = %d, want 1", n)
	}
	if len(m.search.hits) != 2 {
		t.Fatalf("hits = %d, want 2", len(m.search.hits))
	}
	wantView(t, m, "found 01")
}

// TestStatusQuickCloseReadsStatusAtTheNextTick: a stream that closes before
// streamHealthyAfter is reopened only after a delay, but the status is read at
// the next tick, without a new stream.
//
// @created-by review-phase-6
func TestStatusQuickCloseReadsStatusAtTheNextTick(t *testing.T) {
	answer := statusAnswer()
	fb := statusBackend(&answer)
	m := statusScreenModel(t, fb) // the clock stays at testNow: a quick close
	statusBefore := len(fb.CallsOf("Status"))
	eventsBefore := len(fb.CallsOf("Events"))

	answer.CardsTotal = 200
	fb.Stream.End(errors.New("stream reset"))
	m, _ = send(m, runCmd(testWait(m.stream))...)
	if n := len(fb.CallsOf("Status")); n != statusBefore {
		t.Fatalf("Status calls before the tick = %d, want %d", n, statusBefore)
	}
	m = dirtyTick(m)
	if n := len(fb.CallsOf("Status")); n != statusBefore+1 {
		t.Fatalf("Status calls after the tick = %d, want %d", n, statusBefore+1)
	}
	if n := len(fb.CallsOf("Events")); n != eventsBefore {
		t.Fatalf("Events calls = %d, want %d (the reopen waits for its delay)", n, eventsBefore)
	}
	wantView(t, m, "cards          200")
}

// TestStatusReopenAppliesItsStatusAnswer: the Status call that a delayed reopen
// makes updates the screen, with no status tick (FR-040).
//
// @created-by review-phase-6
func TestStatusReopenAppliesItsStatusAnswer(t *testing.T) {
	answer := statusAnswer()
	fb := statusBackend(&answer)
	m := statusScreenModel(t, fb)
	rec := &tickRecorder{}
	m.tick = rec.tick

	fb.Stream.End(errors.New("stream reset"))
	m, _ = send(m, runCmd(testWait(m.stream))...)
	answer.CardsTotal = 300 // changes after the close, before the delayed reopen
	fb.Stream = newFakeStream()
	m, _ = send(m, rec.lastReopen(t))
	if m.stream == nil {
		t.Fatal("the reopen did not open a stream")
	}
	if got := m.status.last.CardsTotal; got != 300 {
		t.Fatalf("status.last.CardsTotal = %d, want 300 (the reopen answer)", got)
	}
	if m.statusDirty {
		t.Fatal("statusDirty is set after a reopen that carried a fresh status")
	}
	wantView(t, m, "cards          300")
}

// TestStatusLongLivedCloseReadsStatusOnce: after a long-lived stream closes,
// the reopen and the next tick make one Status call in total.
//
// @created-by review-phase-6
func TestStatusLongLivedCloseReadsStatusOnce(t *testing.T) {
	answer := statusAnswer()
	fb := statusBackend(&answer)
	m := statusScreenModel(t, fb)
	statusBefore := len(fb.CallsOf("Status"))

	answer.CardsTotal = 200
	m.now = func() time.Time { return testNow.Add(streamHealthyAfter) }
	old := fb.Stream
	fb.Stream = newFakeStream()
	old.End(errors.New("stream reset"))
	m, _ = send(m, runCmd(testWait(m.stream))...)
	m = dirtyTick(m)
	if n := len(fb.CallsOf("Status")); n != statusBefore+1 {
		t.Fatalf("Status calls for the reopen and the tick = %d, want 1", n-statusBefore)
	}
	wantView(t, m, "cards          200")
}

// TestStatusSyncingNamesAreOneLine: a source name with a newline stays on one
// line.
//
// @created-by review-phase-6
func TestStatusSyncingNamesAreOneLine(t *testing.T) {
	answer := statusAnswer()
	m := statusScreenModel(t, statusBackend(&answer))
	m.status.syncing = map[string]bool{"a\nb": true}
	wantView(t, m, "syncing        a b")
}

// exchangeAnswer builds an exchange block with one finished run and one warning.
//
// @created-by T058
// @spec FR-017
func exchangeAnswer() *apiproto.ExchangeStatus {
	finished := apiproto.Time{Time: time.Date(2026, 11, 13, 10, 15, 0, 0, time.UTC)}
	raised := apiproto.Time{Time: finished.Time}
	return &apiproto.ExchangeStatus{
		Enabled:  true,
		Instance: &apiproto.ExchangeInstance{ID: "01JXXXXXYYYYYYYYYYYYYYYYYY", Name: "home-pc"},
		LastRun: &apiproto.ExchangeLastRun{
			FinishedAt: finished, Status: "partial", Trigger: "timer",
			Export: apiproto.ExchangeExport{Written: 3, Updated: 1, Tombstones: 1},
			Import: apiproto.ExchangeImport{Imported: 50, Updated: 2, Deleted: 1, Unchanged: 940, Skipped: 4, Failed: 1},
		},
		Warnings: []apiproto.ExchangeWarning{{
			Folder: "cloudpc--01J0", Path: "cards/a.md", Kind: "partial", Message: "partial\nfile", RaisedAt: &raised,
		}},
	}
}

// TestStatusScreenShowsExchangeBlock checks the exchange block of the status
// screen: the header, the last run in local time, the counts and the warning.
//
// @created-by T058
// @spec FR-017
func TestStatusScreenShowsExchangeBlock(t *testing.T) {
	answer := statusAnswer()
	answer.Warnings = nil
	answer.Exchange = exchangeAnswer()
	m := goldenWindow(statusScreenModel(t, statusBackend(&answer)))
	wantView(t, m,
		"exchange       on (home-pc, 01JXXXXX…)",
		"last run: 2026-11-13 11:15 (timer), partial",
		"export: written 3, updated 1, tombstones 1",
		"import: imported 50, updated 2, deleted 1, unchanged 940, skipped 4",
		"warning: cloudpc--01J0/cards/a.md: partial file",
	)
}

// TestStatusScreenShowsExchangeOff checks the off line, and that an answer
// without an exchange object shows no exchange line.
//
// @created-by T058
// @spec FR-017
func TestStatusScreenShowsExchangeOff(t *testing.T) {
	answer := statusAnswer()
	answer.Exchange = &apiproto.ExchangeStatus{}
	m := goldenWindow(statusScreenModel(t, statusBackend(&answer)))
	wantView(t, m, "exchange       off (sync.dir is not set)")

	answer.Exchange = nil
	m = goldenWindow(statusScreenModel(t, statusBackend(&answer)))
	if v := viewText(m); strings.Contains(v, "exchange  ") {
		t.Errorf("view has an exchange line without the object:\n%s", v)
	}
}

// TestStatusScreenExchangeWithoutRun checks an enabled exchange with no run: the
// header and the export filter line.
//
// @created-by T058
// @modified-by T021
// @spec FR-017
func TestStatusScreenExchangeWithoutRun(t *testing.T) {
	ex := exchangeAnswer()
	ex.LastRun, ex.Warnings = nil, nil
	lines := exchangeLines(ex, func(apiproto.Time) string { return "" })
	if len(lines) != 2 || lines[0] != "exchange: on (home-pc, 01JXXXXX…)" || lines[1] != "  Export filter: all projects" {
		t.Errorf("lines = %q, want the header and the filter line", lines)
	}
}

// TestExchangeLinesExportFilter checks the export filter line: the slugs joined
// by a comma, "all projects" for an empty list, and no line when the exchange is off.
//
// @created-by T018
// @spec FR-017
func TestExchangeLinesExportFilter(t *testing.T) {
	local := func(apiproto.Time) string { return "" }
	hasLine := func(lines []string, want string) bool {
		for _, l := range lines {
			if strings.TrimSpace(l) == want {
				return true
			}
		}
		return false
	}
	tests := []struct {
		name     string
		enabled  bool
		projects []string
		want     string // empty means no filter line at all
	}{
		{"one slug", true, []string{"a"}, "Export filter: a"},
		{"several slugs", true, []string{"a", "b"}, "Export filter: a, b"},
		{"empty list", true, nil, "Export filter: all projects"},
		{"exchange off", false, []string{"a"}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ex := exchangeAnswer()
			ex.Enabled = tt.enabled
			ex.ExportProjects = tt.projects
			lines := exchangeLines(ex, local)
			if tt.want != "" {
				if !hasLine(lines, tt.want) {
					t.Errorf("lines = %q, want a line %q", lines, tt.want)
				}
				return
			}
			if text := strings.Join(lines, "\n"); strings.Contains(text, "Export filter") {
				t.Errorf("lines have a filter line while the exchange is off:\n%s", text)
			}
		})
	}
}

// qualityBuiltAt is 3 hours before testNow.
var qualityBuiltAt = testNow.Add(-3 * time.Hour)

// TestStatusScreenShowsQualityRow checks the quality row after mcp (T050, FR-008).
//
// @created-by T050
// @spec FR-008
func TestStatusScreenShowsQualityRow(t *testing.T) {
	cases := []struct {
		name string
		q    *apiproto.QualityStatus
		want []string
	}{
		{"built", &apiproto.QualityStatus{
			Status: "ok", BuiltAt: &apiproto.Time{Time: qualityBuiltAt}, ThinPct: 12, DupGroups: 3, Unused: 40, Wrong: 2,
		}, []string{"quality", "thin 12% · dup groups 3"}},
		{"never", &apiproto.QualityStatus{Status: "never"}, []string{"quality", "not built yet"}},
		{"failed", &apiproto.QualityStatus{Status: "failed", ErrorClass: "db_locked"}, []string{"quality", "last build failed (db_locked)"}},
		{"failed with counts", &apiproto.QualityStatus{
			Status: "failed", ErrorClass: "timeout", BuiltAt: &apiproto.Time{Time: qualityBuiltAt}, Wrong: 1,
		}, []string{"last build failed (timeout)", "thin 0%"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			answer := statusAnswer()
			answer.Quality = tc.q
			m := statusScreenModel(t, statusBackend(&answer))
			wantView(t, m, tc.want...)
			v := viewText(m)
			if strings.Index(v, "quality") < strings.Index(v, "mcp") {
				t.Errorf("the quality row is not after the mcp row:\n%s", v)
			}
		})
	}
}

// TestStatusScreenWithoutQualityHasNoRow checks that an old daemon shows no row.
//
// @created-by T050
func TestStatusScreenWithoutQualityHasNoRow(t *testing.T) {
	answer := statusAnswer()
	m := statusScreenModel(t, statusBackend(&answer))
	if v := viewText(m); strings.Contains(v, "quality") {
		t.Errorf("view shows a quality row without data:\n%s", v)
	}
}

// TestQualityTextMatchesTheCLIWording checks the full text without wrapping.
//
// @created-by T050
func TestQualityTextMatchesTheCLIWording(t *testing.T) {
	q := &apiproto.QualityStatus{Status: "ok", BuiltAt: &apiproto.Time{Time: qualityBuiltAt}, ThinPct: 12, DupGroups: 3, Unused: 40, Wrong: 2}
	want := "thin 12% · dup groups 3 · unused 40 · wrong 2 · built 3 h ago"
	if got := qualityText(q, testNow); got != want {
		t.Errorf("qualityText = %q, want %q", got, want)
	}
}
