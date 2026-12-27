package tray

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/shod/memortex/pkg/apiproto"
)

// @created-by T010
// @spec FR-006
// @spec FR-011

var stateT0 = time.Date(2026, 11, 8, 10, 0, 0, 0, time.UTC)

// ev builds an EventIn with a JSON data object.
func ev(name, data string) EventIn {
	return EventIn{Event: apiproto.Event{
		Name: name,
		Time: apiproto.Time{Time: stateT0},
		Data: json.RawMessage(data),
	}}
}

func wantReads(kinds ...CmdKind) []Cmd {
	var out []Cmd
	for _, k := range kinds {
		out = append(out, Cmd{Kind: k})
	}
	return out
}

type testErr string

func (e testErr) Error() string { return string(e) }

func TestReduceStatusRead(t *testing.T) {
	st := apiproto.Status{
		CardsTotal: 1312,
		Queue:      apiproto.StatusQueue{Pending: 3, Processing: 1},
		Carder:     apiproto.CarderStatus{State: apiproto.CarderPausedBudget, TodayUSD: 0.07},
		Paused:     true,
		Warnings: []apiproto.WarningDTO{
			{Source: "notes", Kind: "format", Message: "bad file", RaisedAt: apiproto.Time{Time: stateT0}},
		},
	}
	prev := State{CardsTotal: 5, Warnings: []Warning{{Source: "old", Kind: "retention"}}}
	got, cmds := Reduce(prev, StatusRead{Status: st, Now: stateT0})

	if got.CardsTotal != 1312 {
		t.Errorf("CardsTotal = %d, want 1312", got.CardsTotal)
	}
	if got.QueuePending != 4 {
		t.Errorf("QueuePending = %d, want 4 (pending + processing)", got.QueuePending)
	}
	if got.TodayUSD != 0.07 {
		t.Errorf("TodayUSD = %v, want 0.07", got.TodayUSD)
	}
	if got.CarderState != apiproto.CarderPausedBudget {
		t.Errorf("CarderState = %q", got.CarderState)
	}
	if !got.Paused {
		t.Error("Paused = false, want true")
	}
	wantW := []Warning{{Source: "notes", Kind: "format", Message: "bad file", RaisedAt: stateT0}}
	if !reflect.DeepEqual(got.Warnings, wantW) {
		t.Errorf("Warnings = %+v, want %+v (old ones replaced)", got.Warnings, wantW)
	}
	if !got.ReadAt.Equal(stateT0) {
		t.Errorf("ReadAt = %v, want %v", got.ReadAt, stateT0)
	}
	if len(cmds) != 0 {
		t.Errorf("cmds = %v, want none", cmds)
	}
}

func TestReduceStatusReadLogDir(t *testing.T) {
	// The log dir comes through StatusRead.LogDir or apiproto.Status.LogDir.
	got, _ := Reduce(State{}, StatusRead{LogDir: "/var/log/brain", Now: stateT0})
	if got.LogDir != "/var/log/brain" {
		t.Errorf("LogDir = %q, want /var/log/brain", got.LogDir)
	}
	t.Run("from apiproto.Status.LogDir", func(t *testing.T) {
		got, _ := Reduce(State{}, StatusRead{Status: apiproto.Status{LogDir: "/var/log/brain"}, Now: stateT0})
		if got.LogDir != "/var/log/brain" {
			t.Errorf("LogDir = %q, want /var/log/brain", got.LogDir)
		}
	})
}

// TestReduceStatusReadVersionEdition checks that a status read keeps the version and the edition,
// and that an old status without them clears the old values.
//
// @created-by T004
func TestReduceStatusReadVersionEdition(t *testing.T) {
	got, _ := Reduce(State{}, StatusRead{
		Status: apiproto.Status{Version: "9bd91e7", Edition: apiproto.EditionEnterprise}, Now: stateT0,
	})
	if got.Version != "9bd91e7" || got.Edition != apiproto.EditionEnterprise {
		t.Errorf("Version=%q Edition=%q, want 9bd91e7 / enterprise", got.Version, got.Edition)
	}
	got, _ = Reduce(got, StatusRead{Status: apiproto.Status{Version: "9bd91e7"}, Now: stateT0})
	if got.Edition != "" {
		t.Errorf("Edition = %q, want empty for a status without it", got.Edition)
	}
}

func TestReduceStatusReadClampsNegative(t *testing.T) {
	st := apiproto.Status{CardsTotal: -4, Queue: apiproto.StatusQueue{Pending: -2, Processing: 1}}
	got, _ := Reduce(State{}, StatusRead{Status: st, Now: stateT0})
	if got.CardsTotal != 0 {
		t.Errorf("CardsTotal = %d, want 0", got.CardsTotal)
	}
	if got.QueuePending != 0 {
		t.Errorf("QueuePending = %d, want 0", got.QueuePending)
	}
}

func TestReduceSourcesRead(t *testing.T) {
	fin := apiproto.Time{Time: stateT0}
	list := apiproto.SourceList{Sources: []apiproto.Source{
		{Name: "claude-code", LastSync: &apiproto.SyncInfo{StartedAt: fin}},             // running
		{Name: "notes", LastSync: &apiproto.SyncInfo{StartedAt: fin, FinishedAt: &fin}}, // done
		{Name: "new"}, // never synced
	}}
	prev := State{Running: map[string]bool{"stale": true}}
	got, cmds := Reduce(prev, SourcesRead{Sources: list})
	want := map[string]bool{"claude-code": true}
	if !reflect.DeepEqual(got.Running, want) {
		t.Errorf("Running = %v, want %v", got.Running, want)
	}
	if len(cmds) != 0 {
		t.Errorf("cmds = %v, want none", cmds)
	}
}

func TestReduceEvents(t *testing.T) {
	tests := []struct {
		name     string
		prev     State
		in       Input
		check    func(t *testing.T, got State)
		wantCmds []Cmd
	}{
		{
			name: "sync.started adds a source",
			prev: State{Running: map[string]bool{"a": true}},
			in:   ev(apiproto.EventSyncStarted, `{"source":"b","trigger":"timer"}`),
			check: func(t *testing.T, got State) {
				if !reflect.DeepEqual(got.Running, map[string]bool{"a": true, "b": true}) {
					t.Errorf("Running = %v", got.Running)
				}
			},
		},
		{
			name: "sync.started works on nil set",
			in:   ev(apiproto.EventSyncStarted, `{"source":"b"}`),
			check: func(t *testing.T, got State) {
				if !got.Running["b"] {
					t.Errorf("Running = %v", got.Running)
				}
			},
		},
		{
			name: "sync.finished removes a source",
			prev: State{Running: map[string]bool{"a": true, "b": true}},
			in:   ev(apiproto.EventSyncFinished, `{"source":"a","status":"ok"}`),
			check: func(t *testing.T, got State) {
				if !reflect.DeepEqual(got.Running, map[string]bool{"b": true}) {
					t.Errorf("Running = %v", got.Running)
				}
			},
			wantCmds: []Cmd{{Kind: CmdReadStatus, Throttled: true}}, // R5
		},
		{
			name: "card.created adds 1 and asks a throttled read",
			prev: State{CardsTotal: 10},
			in:   ev(apiproto.EventCardCreated, `{"card_id":11}`),
			check: func(t *testing.T, got State) {
				if got.CardsTotal != 11 {
					t.Errorf("CardsTotal = %d, want 11", got.CardsTotal)
				}
			},
			wantCmds: []Cmd{{Kind: CmdReadStatus, Throttled: true}},
		},
		{
			name:     "segment.queued asks for a read",
			in:       ev(apiproto.EventSegmentQueued, `{"source":"a","count":2}`),
			check:    func(t *testing.T, got State) {},
			wantCmds: wantReads(CmdReadStatus),
		},
		{
			name: "budget.exhausted usd sets paused_budget",
			in:   ev(apiproto.EventBudgetExhausted, `{"limit":"usd","resume_at":"2026-11-09T00:00:00Z"}`),
			check: func(t *testing.T, got State) {
				if got.CarderState != apiproto.CarderPausedBudget {
					t.Errorf("CarderState = %q, want paused_budget", got.CarderState)
				}
			},
		},
		{
			name: "budget.exhausted cards sets paused_limit",
			in:   ev(apiproto.EventBudgetExhausted, `{"limit":"cards","resume_at":"2026-11-09T00:00:00Z"}`),
			check: func(t *testing.T, got State) {
				if got.CarderState != apiproto.CarderPausedLimit {
					t.Errorf("CarderState = %q, want paused_limit", got.CarderState)
				}
			},
		},
		{
			name: "format.warning adds a warning",
			in:   ev(apiproto.EventFormatWarning, `{"source":"notes","message":"unknown format"}`),
			check: func(t *testing.T, got State) {
				want := []Warning{{Source: "notes", Kind: "format", Message: "unknown format", RaisedAt: stateT0}}
				if !reflect.DeepEqual(got.Warnings, want) {
					t.Errorf("Warnings = %+v, want %+v", got.Warnings, want)
				}
			},
		},
		{
			name: "retention.warning adds a warning after an old one",
			prev: State{Warnings: []Warning{{Source: "a", Kind: "format", Message: "x"}}},
			in:   ev(apiproto.EventRetentionWarning, `{"source":"claude-code","message":"files expire soon"}`),
			check: func(t *testing.T, got State) {
				if len(got.Warnings) != 2 {
					t.Fatalf("Warnings = %+v, want 2", got.Warnings)
				}
				w := got.Warnings[1]
				if w.Source != "claude-code" || w.Kind != "retention" || w.Message != "files expire soon" {
					t.Errorf("new warning = %+v", w)
				}
			},
		},
		{
			name:     "dropped asks for status and sources",
			in:       ev(apiproto.EventDropped, `{"missed":5}`),
			check:    func(t *testing.T, got State) {},
			wantCmds: wantReads(CmdReadStatus, CmdReadSources),
		},
		{
			name: "unknown fields are ignored",
			in:   ev(apiproto.EventSyncStarted, `{"source":"b","trigger":"timer","brand_new":[1,2]}`),
			check: func(t *testing.T, got State) {
				if !got.Running["b"] {
					t.Errorf("Running = %v", got.Running)
				}
			},
		},
		{
			name: "hello changes nothing",
			prev: State{CardsTotal: 3},
			in:   ev(apiproto.EventHello, `{}`),
			check: func(t *testing.T, got State) {
				if got.CardsTotal != 3 {
					t.Errorf("CardsTotal = %d", got.CardsTotal)
				}
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, cmds := Reduce(tc.prev, tc.in)
			tc.check(t, got)
			if !reflect.DeepEqual(cmds, tc.wantCmds) {
				t.Errorf("cmds = %+v, want %+v", cmds, tc.wantCmds)
			}
		})
	}
}

func TestReduceUnknownEventLeavesStateEqual(t *testing.T) {
	prev := State{
		CardsTotal: 2, QueuePending: 1, CarderState: "idle",
		Running:  map[string]bool{"a": true},
		Warnings: []Warning{{Source: "a", Kind: "format"}},
	}
	got, cmds := Reduce(prev, ev("something.new", `{"unknown":true}`))
	if !reflect.DeepEqual(got, prev) {
		t.Errorf("state changed:\n got %+v\nwant %+v", got, prev)
	}
	if len(cmds) != 0 {
		t.Errorf("cmds = %v, want none", cmds)
	}
}

func TestReduceConnChanged(t *testing.T) {
	t.Run("connected asks for status and sources", func(t *testing.T) {
		c := Conn{Phase: ConnConnected}
		got, cmds := Reduce(State{}, ConnChanged{Conn: c})
		if got.Conn != c {
			t.Errorf("Conn = %+v, want %+v", got.Conn, c)
		}
		if !reflect.DeepEqual(cmds, wantReads(CmdReadStatus, CmdReadSources)) {
			t.Errorf("cmds = %+v", cmds)
		}
	})
	t.Run("not connected only replaces Conn", func(t *testing.T) {
		c := Conn{Phase: ConnNotRunning, Attempt: 2, LastError: "dial failed"}
		got, cmds := Reduce(State{Conn: Conn{Phase: ConnConnected}}, ConnChanged{Conn: c})
		if got.Conn != c {
			t.Errorf("Conn = %+v, want %+v", got.Conn, c)
		}
		if len(cmds) != 0 {
			t.Errorf("cmds = %v, want none", cmds)
		}
	})
}

func TestReduceBusyAndActions(t *testing.T) {
	got, _ := Reduce(State{}, BusyChanged{Busy: BusyRestarting})
	if got.Busy != BusyRestarting {
		t.Errorf("Busy = %q", got.Busy)
	}
	got, _ = Reduce(State{}, ActionDone{Kind: "pause"})
	if !got.Paused {
		t.Error("pause success: Paused = false")
	}
	got, _ = Reduce(State{Paused: true}, ActionDone{Kind: "resume"})
	if got.Paused {
		t.Error("resume success: Paused = true")
	}
	got, _ = Reduce(State{}, ActionDone{Kind: "pause", Err: testErr("boom")})
	if got.Paused {
		t.Error("pause error: Paused = true, want unchanged")
	}
}

func TestReduceCountsNeverBelowZero(t *testing.T) {
	got, _ := Reduce(State{CardsTotal: -3}, ev(apiproto.EventCardCreated, `{}`))
	if got.CardsTotal < 0 {
		t.Errorf("CardsTotal = %d, want >= 0", got.CardsTotal)
	}
}
