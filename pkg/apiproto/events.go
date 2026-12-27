package apiproto

import "encoding/json"

// Event names of the /events stream (contracts/events.md).
//
// @created-by T004
// @spec FR-030
const (
	EventHello            = "hello"
	EventSyncStarted      = "sync.started"
	EventSyncFinished     = "sync.finished"
	EventSegmentQueued    = "segment.queued"
	EventCardCreated      = "card.created"
	EventBudgetExhausted  = "budget.exhausted"
	EventFormatWarning    = "format.warning"
	EventRetentionWarning = "retention.warning"
	EventDropped          = "dropped"
	// EventFeedbackRecorded and EventQualityBuilt are the 028 events.
	//
	// @created-by T007
	EventFeedbackRecorded = "feedback.recorded"
	EventQualityBuilt     = "quality.built"
)

// Event is one frame of the stream. Data is a JSON object whose fields
// depend on Name. Clients ignore unknown names and fields.
//
// @created-by T004
type Event struct {
	ID   uint64          `json:"id"`
	Name string          `json:"name"`
	Time Time            `json:"time"`
	Data json.RawMessage `json:"data"`
}
