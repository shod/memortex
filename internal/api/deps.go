package api

import (
	"context"
	"errors"

	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/pkg/apiproto"
)

// StatusSource builds the answer of GET /status. The daemon implements it from
// the same store data as `memortex status --json` (FR-010).
//
// @created-by T005
// @spec FR-010
type StatusSource interface {
	Status(ctx context.Context) (apiproto.Status, error)
}

// ErrUnknownSource is returned by Syncer.Sync when the named source does not
// exist. The handler answers it with 404 not_found.
//
// @created-by T048
// @spec FR-020
var ErrUnknownSource = errors.New("api: unknown source")

// ErrPaused is returned by Syncer.Sync when the user pause is on. The handler
// answers it with 409 paused.
//
// @created-by T048
// @spec FR-021
var ErrPaused = errors.New("api: syncs are paused")

// Syncer starts manual syncs. An empty source means all sources. It returns the
// sources that started, the sources that were already running (FR-020) and the
// sources that did not start because their collector is off in the config. It
// returns ErrUnknownSource for an unknown name and ErrPaused while the pause is on.
//
// @created-by T005
// @modified-by T048
// @modified-by T012
// @spec FR-020
// @spec FR-008
type Syncer interface {
	Sync(ctx context.Context, source string) (started, busy, off []string, err error)
}

// Pauser reads and changes the user pause (FR-021).
//
// @created-by T005
// @spec FR-021
type Pauser interface {
	Paused() bool
	SetPaused(ctx context.Context, paused bool) error
}

// SettingsWriter writes the settings of PATCH /settings in one transaction. The
// daemon implements it with its read-write store, while Deps.Store stays a
// read-only handle (FR-019, FR-023).
//
// @created-by T057
// @spec FR-023
type SettingsWriter interface {
	SetSettings(ctx context.Context, values map[string]string) error
}

// Stopper starts the clean stop of the daemon, like the first stop signal. The
// call returns at once and a second call changes nothing (FR-025).
//
// @created-by T021
// @spec FR-025
type Stopper interface {
	RequestStop(reason string)
}

// ErrExchangeOff is returned by ExchangeRunner.Exchange when sync.dir is not
// set. The handler answers it with 409 exchange_off.
//
// @created-by T053
// @spec FR-020
var ErrExchangeOff = errors.New("api: exchange is off")

// ErrExchangeBusy is returned by ExchangeRunner.Exchange while another run is
// in progress. The handler answers it with 409 busy.
//
// @created-by T053
// @spec FR-020
var ErrExchangeBusy = errors.New("api: exchange is busy")

// ExchangeRunner runs one export and one import now for POST /exchange.
//
// @created-by T053
// @spec FR-020
type ExchangeRunner interface {
	Exchange(ctx context.Context) (apiproto.ExchangeResult, error)
}

// Deps holds what the daemon injects into the server. The server never imports
// the packages that implement these interfaces.
//
// @created-by T005
// @modified-by T057, T021, T008, T014, T024, T032, T022, T003, T013
type Deps struct {
	// OffKinds are the source kinds whose collector is off in the config. GET
	// /sources marks the sources of these kinds and lists their stored counts. It
	// is empty when all collectors are on.
	//
	// @created-by T022
	// @spec 042-agent-collector-switch/FR-009
	OffKinds []string
	// DerivedKinds are the source kinds that the modules registered as derived kinds. GET
	// /sources marks a source of such a kind as internal, like the module status does.
	DerivedKinds []string
	Status       StatusSource
	Syncer       Syncer
	Pauser       Pauser
	// Settings writes the settings of PATCH /settings. Without it, PATCH answers
	// 503 unavailable. Reads of /settings use Store.
	//
	// @created-by T057
	Settings SettingsWriter
	// Store is the card store of the read handlers (search, cards, graph).
	//
	// @created-by T018
	Store *store.Store
	// Events is the hub that feeds GET /events. T031 reads it.
	//
	// @created-by T024
	Events *Hub
	// Version is the daemon version sent in the "hello" frame of /events.
	//
	// @created-by T024
	Version string
	// Stopper starts the clean stop for POST /shutdown. Without it, the route
	// answers 503 unavailable.
	//
	// @created-by T021
	// @spec FR-025
	Stopper Stopper
	// Outcomes stores the outcomes of POST /outcomes. Without it, the route
	// answers 503 unavailable.
	//
	// @created-by T032
	// @spec FR-041
	Outcomes OutcomeRecorder
	// MCPFailures stores the reports of POST /mcp/failures. Without it, the
	// route answers 503 unavailable.
	//
	// @created-by T050
	// @spec FR-052
	MCPFailures MCPFailureRecorder
	// Exchange runs POST /exchange. Without it, the route answers 503 unavailable.
	//
	// @created-by T053
	// @spec FR-020
	Exchange ExchangeRunner
	// Notes stores the records of POST /notes. Without it, the route answers
	// 503 unavailable.
	//
	// @created-by T008
	// @spec FR-004
	Notes NoteRecorder
	// Links rejects automatic contradiction links for POST /links/reject. Without
	// it, the route answers 503 unavailable.
	//
	// @created-by T025
	// @spec FR-011
	Links LinkRejecter
	// Quality queues a quality build for POST /quality/rebuild. Without it, the
	// route answers 503 unavailable. GET /quality reads Store.
	//
	// @created-by T014
	Quality QualityRebuilder
	// Feedback stores the marks of POST /feedback. Without it, the route
	// answers 503 unavailable.
	//
	// @created-by T024
	// @spec FR-010
	Feedback FeedbackRecorder
	// Usage records which cards a search returned or opened for POST /usage.
	// Without it, the route answers 503 unavailable.
	//
	// @created-by T040
	// @spec FR-005
	Usage UsageRecorder
	// Probe runs the write probe of POST /doctor/probe. The daemon injects its
	// read-write store. Without it, the route answers 503 unavailable.
	//
	// @created-by T013
	// @spec FR-060
	Probe WriteProber
}

// WriteProber runs one writer transaction that inserts a probe row, reads it back and
// rolls back, so no row stays. It returns the steps that passed, in order. When a step
// fails, it returns the steps before it and a *store.ProbeError that names the failed step
// and holds a safe text. *store.Store implements it.
//
// @created-by T013
// @spec FR-060
type WriteProber interface {
	WriteProbe(ctx context.Context) (steps []string, err error)
}

// UsageRecorder stores the card ids of one POST /usage call. Unknown ids are
// skipped without an error. The request holds ids only, no text.
//
// @created-by T040
// @spec FR-005
type UsageRecorder interface {
	RecordUsage(ctx context.Context, req apiproto.UsageRequest) error
}

// FeedbackRecorder validates, masks and stores one card mark for POST /feedback,
// then publishes feedback.recorded when a mark was stored. It returns the card id,
// the counters after the call and whether the mark was a repeat. When the input is
// not valid it returns one problem per bad field and stores nothing; the handler
// answers these with 400. An error that wraps store.ErrNotFound gives 404
// card_not_found. Any other error gives 500.
//
// @created-by T024
// @spec FR-010
type FeedbackRecorder interface {
	RecordFeedback(ctx context.Context, req apiproto.FeedbackRequest) (apiproto.FeedbackAnswer, []apiproto.FieldProblem, error)
}

// QualityRebuilder queues one card quality build. It returns at once; the
// runner builds as soon as possible. A request during a build queues one more
// build, so the call never fails with busy.
//
// @created-by T014
type QualityRebuilder interface {
	RequestRebuild()
}

// MCPFailureRecorder stores one failed MCP tool call for POST /mcp/failures.
// The handler checks that tool and error are not empty before the call. The
// implementation masks the texts, cuts them and deletes rows older than 7 days.
// Any error gives 500.
//
// @created-by T050
// @spec FR-052
type MCPFailureRecorder interface {
	RecordMCPFailure(ctx context.Context, report apiproto.MCPFailureReport) error
}

// OutcomeRecorder validates, masks and stores one outcome for POST /outcomes.
// It returns the card ids and whether the content was stored before. When the
// input is not valid it returns one problem per bad field and stores nothing;
// the handler answers these with 400 bad_request. Any other error gives 500.
//
// @created-by T032
// @spec FR-041
type OutcomeRecorder interface {
	RecordOutcome(ctx context.Context, req apiproto.OutcomeRequest) (apiproto.OutcomeAnswer, []apiproto.FieldProblem, error)
}

// NoteRecorder validates, masks and stores one manual record for POST /notes. It
// returns the card id and whether the content was stored before. When the input
// is not valid it returns one problem per bad field and stores nothing; the
// handler answers these with 400 bad_request. Any other error gives 500.
//
// @created-by T008
// @spec FR-004
type NoteRecorder interface {
	RecordNote(ctx context.Context, req apiproto.NoteRequest) (apiproto.NoteAnswer, []apiproto.FieldProblem, error)
}

// LinkRejecter removes the automatic supersedes and conflicts links between two
// cards and marks the pair as rejected, so the detection does not create the
// links again. It returns the number of removed links; 0 means there was no
// automatic link and nothing changed. A missing card gives store.ErrNotFound.
//
// @created-by T025
// @spec FR-011
type LinkRejecter interface {
	RejectLink(ctx context.Context, a, b int64) (int, error)
}
