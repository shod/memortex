package mcpserver

import (
	"context"
	"errors"
	"strings"
	"time"
)

// Daemon is the write path of the MCP server: the local memortex daemon API. The
// server never opens the store read-write; record_outcome goes through this
// interface only. T044 adapts the apiclient to it.
//
// ReportFailure sends a failed tool call to the daemon (POST /mcp/failures).
//
// @created-by T034
// @modified-by T047
// @spec FR-040
// @spec FR-052
type Daemon interface {
	RecordOutcome(ctx context.Context, in OutcomeInput) (OutcomeResult, error)
	// RecordNote saves one manual decision or note (POST /notes).
	RecordNote(ctx context.Context, in NoteInput) (NoteResult, error)
	// RateCard saves one card mark (POST /feedback).
	//
	// @created-by T025
	RateCard(ctx context.Context, in RateInput) (RateResult, error)
	// ReportFailure sends one failed tool call to the daemon. The middleware
	// calls it in the background with a 2 s timeout. It never carries the
	// tool arguments.
	ReportFailure(ctx context.Context, f Failure) error
	// ReportUsage sends the card ids that a successful tool call returned or
	// opened (POST /usage). The middleware calls it in the background with a
	// 2 s timeout and ignores the error.
	//
	// @created-by T041
	ReportUsage(ctx context.Context, in UsageReport) error
}

// UsageReport is one usage post: the tool name and the card ids that the call
// returned (search-like tools) or opened (get_card). It holds at most 50 ids.
// The type is local because mcpserver may not import apiproto.
//
// @created-by T041
// @spec FR-025
type UsageReport struct {
	Tool     string
	Returned []int64
	Opened   []int64
}

// NoteInput is the argument set of the record_note tool.
//
// @created-by T009
// @spec FR-001
type NoteInput struct {
	Text    string
	Type    string
	Reason  string
	Project string
	Tags    []string
}

// NoteResult is the daemon answer for a saved note.
//
// @created-by T009
// @spec FR-001
type NoteResult struct {
	CardID    int64
	Type      string
	Project   string
	Duplicate bool
}

// RateInput is the request of the rate_card tool to the daemon. The server sets
// Source ("agent") and Client (the MCP client name from initialize).
//
// @created-by T025
type RateInput struct {
	CardID  int64
	Verdict string
	Reason  string
	Source  string
	Client  string
}

// RateResult is the daemon answer for a card mark.
//
// @created-by T025
type RateResult struct {
	CardID    int64
	Duplicate bool
	Useful    int
	Wrong     int
}

// Failure is one failed MCP tool call: the tool name, the time and the error
// text. It never holds the tool arguments. The daemon masks and cuts the text.
//
// @created-by T047
// @spec FR-052
type Failure struct {
	Tool  string
	At    time.Time
	Error string
}

// OutcomeInput is the argument set of the record_outcome tool. The list items
// also accept a plain string (it becomes the main text of the item).
//
// @created-by T034
// @spec FR-040
type OutcomeInput struct {
	Project   string
	Summary   string
	Decisions []OutcomeDecision
	Rejected  []OutcomeRejected
	Problems  []OutcomeProblem
	Tags      []string
}

// OutcomeDecision is one decision of an outcome.
//
// @created-by T034
type OutcomeDecision struct {
	Text   string
	Reason string
}

// OutcomeRejected is one rejected option of an outcome.
//
// @created-by T034
type OutcomeRejected struct {
	Option string
	Reason string
}

// OutcomeProblem is one problem of an outcome with its fix.
//
// @created-by T034
type OutcomeProblem struct {
	Problem string
	Fix     string
}

// OutcomeResult is the daemon answer for a recorded outcome.
//
// @created-by T034
// @spec FR-040
type OutcomeResult struct {
	OutcomeCardID   int64
	DecisionCardIDs []int64
	Duplicate       bool
}

// FieldProblem is one invalid field named by the daemon (API 400).
//
// @created-by T034
type FieldProblem struct {
	Name    string
	Problem string
}

// ErrDaemonNotRunning means the daemon cannot be reached: no run.json, no API
// address or the connection was refused. The tool turns it into the text
// "the memortex daemon does not run; start it. The outcome was not saved".
//
// @created-by T034
var ErrDaemonNotRunning = errors.New("the memortex daemon does not run")

// DaemonError is an error answer of the daemon API. The tool reads it so:
//
//   - Code "bad_request" with Fields: invalid fields; text
//     "outcome not saved: <field>: <problem>; ...".
//   - Code "unavailable": the API failed or rejected the token (also HTTP 401);
//     Reason holds the short cause. Text "the memortex daemon API is not
//     available (<reason>); check memortex status. The outcome was not saved".
//   - Any other Code (for example "internal"): text "outcome not saved: the
//     memortex daemon answered <code>; check memortex status".
//
// T044 maps apiclient errors to these codes.
//
// @created-by T034
type DaemonError struct {
	Code   string
	Reason string
	Fields []FieldProblem
	// Message is the refusal text of the daemon for a case write (bad_request, not_found,
	// conflict, too_large, not_ready). It names ids and node ids only (feature 037).
	//
	// @created-by T016
	Message string
}

// Error implements error.
//
// @created-by T034
func (e *DaemonError) Error() string {
	var b strings.Builder
	b.WriteString("daemon error ")
	b.WriteString(e.Code)
	if e.Reason != "" {
		b.WriteString(": ")
		b.WriteString(e.Reason)
	}
	return b.String()
}

// WithDaemon sets the daemon that the record_outcome tool writes through.
//
// @created-by T034
func WithDaemon(d Daemon) Option {
	return func(s *Server) { s.daemon = d }
}
