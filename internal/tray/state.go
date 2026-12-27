package tray

import (
	"encoding/json"
	"time"

	"github.com/shod/memortex/pkg/apiproto"
)

// ConnPhase is the phase of the daemon connection (data-model.md, Conn).
//
// @created-by T010
// @spec FR-004
type ConnPhase string

// Connection phases.
//
// @created-by T010
const (
	ConnConnected  ConnPhase = "connected"
	ConnConnecting ConnPhase = "connecting"
	ConnNotRunning ConnPhase = "not_running"
	ConnRefused    ConnPhase = "refused"
)

// Conn is the connection state (data-model.md, Conn).
//
// @created-by T010
// @spec FR-004
type Conn struct {
	Phase     ConnPhase
	NextRetry time.Time
	Attempt   int
	LastError string
}

// Busy tells that the controller runs a long action (data-model.md, State).
//
// @created-by T010
type Busy string

// Busy values.
//
// @created-by T010
const (
	BusyNone       Busy = "none"
	BusyRestarting Busy = "restarting"
	BusyStarting   Busy = "starting"
)

// Warning is one active warning shown in the tooltip (R5).
//
// @created-by T010
// @spec FR-011
type Warning struct {
	Source   string
	Kind     string
	Message  string
	RaisedAt time.Time
}

// State is the tray state (data-model.md, State). It lives in memory only.
//
// @created-by T010
// @spec FR-010
type State struct {
	Conn         Conn
	CardsTotal   int
	QueuePending int // pending + processing
	TodayUSD     float64
	CarderState  string
	Paused       bool
	Running      map[string]bool // source names with a sync in progress (R4)
	Warnings     []Warning
	// Version is the daemon version of the last GET /status; empty when the status has none.
	//
	// @created-by T004
	Version string
	// Edition is the daemon edition of the last GET /status ("community", "enterprise");
	// empty for an old daemon that does not report it.
	//
	// @created-by T004
	Edition string
	// MCPFailures is the mcp_failures field of the last GET /status (T057).
	// A status without the field gives the zero value: count 0.
	MCPFailures apiproto.MCPFailures
	// Scope is the scope block of the last GET /status; nil when the status has none
	// or the daemon is not available.
	//
	// @created-by T042
	// @modified-by T044
	// @spec FR-031
	Scope  *apiproto.ScopeStatus
	LogDir string
	Busy   Busy
	ReadAt time.Time
}

// Input is anything that changes State. Variants: StatusRead, SourcesRead,
// EventIn, ConnChanged, BusyChanged, ActionDone.
//
// @created-by T010
type Input interface{ isInput() }

// StatusRead carries a fresh GET /status answer. Now is the read time.
//
// @created-by T010
type StatusRead struct {
	Status apiproto.Status
	LogDir string // until apiproto.Status.LogDir exists (T023)
	Now    time.Time
}

// SourcesRead carries a fresh GET /sources answer.
//
// @created-by T010
type SourcesRead struct{ Sources apiproto.SourceList }

// EventIn carries one event of the /events stream.
//
// @created-by T010
type EventIn struct{ Event apiproto.Event }

// ConnChanged carries a new connection state.
//
// @created-by T010
type ConnChanged struct{ Conn Conn }

// BusyChanged carries a new busy value.
//
// @created-by T010
type BusyChanged struct{ Busy Busy }

// ActionDone reports the end of a menu action.
//
// @created-by T010
type ActionDone struct {
	Kind string // "pause" or "resume"
	Err  error
}

func (StatusRead) isInput()  {}
func (SourcesRead) isInput() {}
func (EventIn) isInput()     {}
func (ConnChanged) isInput() {}
func (BusyChanged) isInput() {}
func (ActionDone) isInput()  {}

// CmdKind names a follow-up command for the controller.
//
// @created-by T010
type CmdKind string

// Follow-up commands.
//
// @created-by T010
const (
	CmdReadStatus  CmdKind = "read_status"
	CmdReadSources CmdKind = "read_sources"
)

// Cmd is a follow-up command returned by Reduce. Throttled means the
// controller may merge it with other reads (at most one per second, R5).
//
// @created-by T010
type Cmd struct {
	Kind      CmdKind
	Throttled bool
}

// Reduce applies one input to the state and returns the new state and the
// follow-up commands. It is pure: maps and slices of the old state are never
// changed, they are copied first.
//
// @created-by T010
// @modified-by T014
// @spec FR-006
// @spec FR-011
func Reduce(s State, in Input) (State, []Cmd) {
	switch v := in.(type) {
	case StatusRead:
		return reduceStatus(s, v), nil
	case SourcesRead:
		running := map[string]bool{}
		for _, src := range v.Sources.Sources {
			if src.LastSync != nil && src.LastSync.FinishedAt == nil {
				running[src.Name] = true
			}
		}
		s.Running = running
		return s, nil
	case EventIn:
		return reduceEvent(s, v.Event)
	case ConnChanged:
		s.Conn = v.Conn
		if v.Conn.Phase == ConnConnected {
			return s, []Cmd{{Kind: CmdReadStatus}, {Kind: CmdReadSources}}
		}
		// The old scope counts are not true without a daemon.
		s.Scope = nil
		return s, nil
	case BusyChanged:
		s.Busy = v.Busy
		return s, nil
	case ActionDone:
		if v.Err == nil {
			switch v.Kind {
			case "pause":
				s.Paused = true
			case "resume":
				s.Paused = false
			}
		}
		return s, nil
	}
	return s, nil
}

// reduceStatus replaces the fields that come from GET /status.
//
// @created-by T014
// @modified-by T031
// @modified-by T057
// @modified-by T044
// @modified-by T004
func reduceStatus(s State, v StatusRead) State {
	st := v.Status
	s.CardsTotal = max(st.CardsTotal, 0)
	s.QueuePending = max(st.Queue.Pending+st.Queue.Processing, 0)
	s.TodayUSD = st.Carder.TodayUSD
	s.CarderState = st.Carder.State
	s.Paused = st.Paused
	s.Version = st.Version
	s.Edition = st.Edition
	s.MCPFailures = copyMCPFailures(st.MCPFailures)
	s.Scope = copyScope(st.Scope)
	s.Warnings = nil
	for _, w := range st.Warnings {
		s.Warnings = append(s.Warnings, Warning{
			Source: w.Source, Kind: w.Kind, Message: w.Message, RaisedAt: w.RaisedAt.Time,
		})
	}
	switch {
	case st.LogDir != "":
		s.LogDir = st.LogDir
	case v.LogDir != "":
		s.LogDir = v.LogDir
	}
	s.ReadAt = v.Now
	return s
}

// copyMCPFailures returns a copy that shares no pointer with the input.
//
// @created-by T057
// @spec FR-052
func copyMCPFailures(f apiproto.MCPFailures) apiproto.MCPFailures {
	if f.Last != nil {
		last := *f.Last
		f.Last = &last
	}
	return f
}

// copyScope returns a copy that shares no pointer with the input.
//
// @created-by T044
// @spec FR-031
func copyScope(sc *apiproto.ScopeStatus) *apiproto.ScopeStatus {
	if sc == nil {
		return nil
	}
	out := *sc
	if sc.LastOKReadAt != nil {
		t := *sc.LastOKReadAt
		out.LastOKReadAt = &t
	}
	if sc.CheckedAt != nil {
		t := *sc.CheckedAt
		out.CheckedAt = &t
	}
	out.Problems = nil // the tray never shows problem text
	return &out
}

// eventData holds the event fields the tray reads. Other fields are ignored.
//
// @created-by T014
type eventData struct {
	Source  string `json:"source"`
	Message string `json:"message"`
	Limit   string `json:"limit"`
}

// reduceEvent applies one /events frame (R4, R5). Unknown names change nothing.
//
// @created-by T014
func reduceEvent(s State, e apiproto.Event) (State, []Cmd) {
	var d eventData
	if len(e.Data) > 0 {
		// A broken payload leaves d empty; the event name still counts.
		_ = json.Unmarshal(e.Data, &d)
	}
	switch e.Name {
	case apiproto.EventSyncStarted:
		if d.Source != "" {
			s.Running = copyRunning(s.Running)
			s.Running[d.Source] = true
		}
	case apiproto.EventSyncFinished:
		if d.Source != "" {
			s.Running = copyRunning(s.Running)
			delete(s.Running, d.Source)
		}
		return s, []Cmd{{Kind: CmdReadStatus, Throttled: true}}
	case apiproto.EventSegmentQueued:
		return s, []Cmd{{Kind: CmdReadStatus}}
	case apiproto.EventCardCreated:
		s.CardsTotal = max(s.CardsTotal+1, 0)
		return s, []Cmd{{Kind: CmdReadStatus, Throttled: true}}
	case apiproto.EventBudgetExhausted:
		switch d.Limit {
		case "usd":
			s.CarderState = apiproto.CarderPausedBudget
		case "cards":
			s.CarderState = apiproto.CarderPausedLimit
		}
	case apiproto.EventFormatWarning:
		s.Warnings = appendWarning(s.Warnings, "format", d, e.Time.Time)
	case apiproto.EventRetentionWarning:
		s.Warnings = appendWarning(s.Warnings, "retention", d, e.Time.Time)
	case apiproto.EventDropped:
		return s, []Cmd{{Kind: CmdReadStatus}, {Kind: CmdReadSources}}
	}
	return s, nil
}

// copyRunning returns a copy of the set that is safe to change.
//
// @created-by T014
func copyRunning(m map[string]bool) map[string]bool {
	out := make(map[string]bool, len(m)+1)
	for k, v := range m {
		out[k] = v
	}
	return out
}

// appendWarning returns a new slice with one more warning.
//
// @created-by T014
func appendWarning(ws []Warning, kind string, d eventData, at time.Time) []Warning {
	out := make([]Warning, 0, len(ws)+1)
	out = append(out, ws...)
	return append(out, Warning{Source: d.Source, Kind: kind, Message: d.Message, RaisedAt: at})
}
