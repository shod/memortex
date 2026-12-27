package apiproto

import (
	"bytes"
	"encoding/json"
	"time"
)

// Time is a timestamp on the wire: RFC 3339 with offset, always UTC (`Z`).
// It wraps time.Time so every producer gets the UTC form without care.
//
// @created-by T004
// @spec FR-001
type Time struct {
	time.Time
}

// MarshalJSON writes the time in UTC as RFC 3339.
//
// @created-by T004
func (t Time) MarshalJSON() ([]byte, error) {
	return json.Marshal(t.UTC().Format(time.RFC3339Nano))
}

// Edition values of Status.Edition.
//
// @created-by T001
const (
	// EditionCommunity is the Community Edition (CE).
	EditionCommunity = "community"
	// EditionEnterprise is the Enterprise Edition (EE).
	EditionEnterprise = "enterprise"
)

// EditionShort returns "CE" or "EE" for a known edition, or "" for any other value.
//
// @created-by T001
func EditionShort(edition string) string {
	switch edition {
	case EditionCommunity:
		return "CE"
	case EditionEnterprise:
		return "EE"
	}
	return ""
}

// EditionLabel returns the long edition name with the short form in brackets,
// or "" for an unknown value.
//
// @created-by T001
func EditionLabel(edition string) string {
	switch edition {
	case EditionCommunity:
		return "Community Edition (CE)"
	case EditionEnterprise:
		return "Enterprise Edition (EE)"
	}
	return ""
}

// Status is the answer of GET /status.
//
// @created-by T004
// @modified-by T020
// @spec FR-010
type Status struct {
	State   string `json:"state"` // "running"
	Version string `json:"version"`
	// Edition is the daemon edition: EditionCommunity or EditionEnterprise. An old
	// daemon leaves it out; clients then show no edition.
	//
	// @created-by T001
	Edition    string       `json:"edition,omitempty"`
	StartedAt  Time         `json:"started_at"`
	PID        int          `json:"pid"`
	CardsTotal int          `json:"cards_total"`
	Queue      StatusQueue  `json:"queue"`
	Carder     CarderStatus `json:"carder"`
	Paused     bool         `json:"paused"` // user pause is on
	API        APIStatus    `json:"api"`
	LastSyncAt *Time        `json:"last_sync_at,omitempty"`
	Warnings   []WarningDTO `json:"warnings"`
	// LogDir is the absolute path of the daemon log folder. It is left out when empty.
	//
	// @created-by T023
	// @spec FR-024
	LogDir string `json:"log_dir,omitempty"`
	// MCPFailures counts the failed MCP tool calls of the last 24 hours and
	// shows the last one (FR-052).
	//
	// @created-by T050
	// @spec FR-052
	MCPFailures MCPFailures `json:"mcp_failures"`
	// Exchange is the state of the card exchange through the sync folder. It is
	// left out when the source does not set it (FR-017, FR-020).
	//
	// @created-by T053
	// @spec FR-017
	Exchange *ExchangeStatus `json:"exchange,omitempty"`
	// Scope is the scope isolation block: the bundle state and the card counts per
	// scope. Old clients ignore it.
	//
	// @created-by T027
	// @spec FR-025
	Scope *ScopeStatus `json:"scope,omitempty"`
	// Profiles is the prompt profile block. It is left out when no bundle path is set
	// (intent SC-9). Old clients ignore it.
	//
	// @created-by T023
	// @spec FR-017
	Profiles *ProfilesStatus `json:"profiles,omitempty"`
	// Info holds the paths and settings of the running daemon. The daemon always
	// sets it. Old clients ignore it.
	//
	// @created-by T003
	Info *DaemonInfo `json:"info,omitempty"`
	// Quality is the card quality summary. Old daemons leave it out.
	//
	// @created-by T007
	Quality *QualityStatus `json:"quality,omitempty"`
	// Markdown lists the enabled markdown sources. It is left out when there is none.
	// Old clients ignore it.
	//
	// @created-by T045
	Markdown []MarkdownSourceStatus `json:"markdown,omitempty"`
	// Due is the due items summary. It is left out when no markdown source is enabled. Old
	// clients ignore it.
	//
	// @created-by T021
	// @spec FR-023
	Due *DueStatus `json:"due,omitempty"`
	// CollectorsOff has one entry per collector that is off in the config. It is left
	// out when no collector is off. Old clients ignore it.
	//
	// @created-by T020
	// @spec FR-009
	CollectorsOff []CollectorOff `json:"collectors_off,omitempty"`
	// Modules holds the status blocks of the modules, by module name. It is left out when no
	// module has a block. Old clients ignore it.
	//
	// @created-by T029
	Modules map[string]json.RawMessage `json:"modules,omitempty"`
}

// DueStatus is the due items summary of GET /status. Overdue is the count of the overdue notes
// of any scope; it equals counts.overdue of the list_due answer with days 0 and scope "all".
//
// @created-by T021
// @spec FR-023
type DueStatus struct {
	Overdue int `json:"overdue"`
}

// MarkdownSourceStatus is one markdown source in GET /status
// (specs/031-markdown-source/contracts/status-search-mcp.md). The root is masked.
//
// @created-by T045
// @modified-by T004
type MarkdownSourceStatus struct {
	Name string `json:"name"`
	Root string `json:"root"`
	// Scope is personal | team | mixed. It is mixed when the source has items of both scopes.
	Scope      string `json:"scope"`
	Files      int    `json:"files"`
	Skipped    int    `json:"skipped"`
	Errors     int    `json:"errors"`
	StaleCards int    `json:"stale_cards"`
	// LastCheckAt is the time of the last full check; nil before the first one.
	LastCheckAt *Time `json:"last_check_at,omitempty"`
	// Warnings are the active warnings of the source; masked, no file text.
	Warnings []MarkdownWarning `json:"warnings"`
}

// MarkdownWarning is one active warning of a markdown source.
//
// @created-by T045
type MarkdownWarning struct {
	Kind    string `json:"kind"`
	Message string `json:"message"`
}

// DaemonInfo is the info object of GET /status: where the daemon keeps its files and
// which main settings it runs with. No field holds the token value or file contents.
//
// @created-by T003
type DaemonInfo struct {
	// ConfigPath is the absolute path of the config file, as resolved.
	ConfigPath string `json:"config_path"`
	// ConfigExists tells whether the config file exists. The daemon checks it at each request.
	ConfigExists bool `json:"config_exists"`
	// DataDir is the data folder of the daemon.
	DataDir string `json:"data_dir"`
	// LogPath is the path of the daemon log file.
	LogPath string `json:"log_path"`
	// TokenPath is the path of the API token file (the path only, never the token).
	TokenPath string `json:"token_path"`
	// APIPort is the API port. It is 0 when the API is off.
	APIPort int `json:"api_port"`
	// InstanceName is the name of this instance. It is set also when the exchange is off.
	InstanceName string `json:"instance_name"`
	// SyncDir is the sync folder. It is omitted when empty (exchange off).
	SyncDir string `json:"sync_dir,omitempty"`
}

// MCPFailureReport is the body of POST /mcp/failures: one failed MCP tool call.
// The daemon masks Tool and Error and cuts them to 100 and 300 characters.
//
// @created-by T050
// @spec FR-052
type MCPFailureReport struct {
	Tool  string `json:"tool"`
	At    Time   `json:"at"`
	Error string `json:"error"`
}

// MCPFailures is the mcp_failures field of GET /status. Last is left out when
// no failure is stored, and Count24h is 0 then.
//
// @created-by T050
// @spec FR-052
type MCPFailures struct {
	Count24h int               `json:"count_24h"`
	Last     *MCPFailureReport `json:"last,omitempty"`
}

// StatusQueue holds the segment counts shown in Status.
//
// @created-by T004
type StatusQueue struct {
	Pending    int `json:"pending"`
	Processing int `json:"processing"`
	Failed     int `json:"failed"`
}

// Carder states reported in CarderStatus.State.
//
// @created-by T004
const (
	CarderIdle         = "idle"
	CarderWorking      = "working"
	CarderPausedBudget = "paused_budget"
	CarderPausedLimit  = "paused_limit"
	CarderPausedUser   = "paused_user"
	CarderNotReady     = "not_ready"
	// CarderStopped is written when the carder run ended with an error. The
	// daemon keeps running; a restart starts the carder again.
	CarderStopped = "stopped"
)

// CarderStatus describes what the carder does now and what it spent today.
//
// @created-by T004
type CarderStatus struct {
	State      string  `json:"state"`
	ResumeAt   *Time   `json:"resume_at,omitempty"`
	TodayCards int     `json:"today_cards"`
	TodayUSD   float64 `json:"today_usd"`
}

// API states reported in APIStatus.State.
//
// @created-by T004
const (
	APIOn     = "on"
	APIOff    = "off"
	APIFailed = "failed"
)

// APIStatus describes the API listener itself.
//
// @created-by T004
type APIStatus struct {
	State  string `json:"state"`
	Addr   string `json:"addr,omitempty"`
	Reason string `json:"reason,omitempty"` // port_in_use, listen_error, token_error
}

// WarningDTO is one active warning of a source.
//
// @created-by T004
type WarningDTO struct {
	Source   string `json:"source"`
	Kind     string `json:"kind"`
	Message  string `json:"message"`
	RaisedAt Time   `json:"raised_at"`
}

// ShortCard is a card in a list answer.
//
// @created-by T004
// @spec FR-001
type ShortCard struct {
	ID      int64  `json:"id"`
	Title   string `json:"title"`
	Summary string `json:"summary"`
	Type    string `json:"type"`
	Project string `json:"project"` // slug, "" when the card has no project
	Date    Time   `json:"date"`    // occurred_at
	// Feedback holds the marks of the card. It is left out when the card has none.
	// SearchHit and FullCard embed ShortCard, so they carry it too.
	//
	// @created-by T007
	Feedback *Feedback `json:"feedback,omitempty"`
	// Path and Section describe a markdown card: the relative file path and the heading of
	// the first segment of its batch. They are left out for other cards. FullCard carries them
	// too, because it embeds ShortCard.
	//
	// @created-by T022
	Path    string `json:"path,omitempty"`
	Section string `json:"section,omitempty"`
	// StaleSince is the UTC RFC 3339 time when the file of the card went away. It is left out
	// for an active card.
	//
	// @created-by T031
	StaleSince string `json:"stale_since,omitempty"`
}

// SearchHit is a ShortCard with its ranking numbers.
//
// @created-by T004
type SearchHit struct {
	ShortCard
	Score   float64 `json:"score"`
	BM25    float64 `json:"bm25"`
	AgeDays float64 `json:"age_days"`
	// SupersededBy and ConflictsWith are the contradiction marks (ids ascending).
	//
	// @created-by T023
	SupersededBy  []int64 `json:"superseded_by,omitempty"`
	ConflictsWith []int64 `json:"conflicts_with,omitempty"`
	// Source is "markdown:<name>" for a markdown card; it is left out for other cards.
	//
	// @created-by T022
	Source string `json:"source,omitempty"`
}

// SearchAnswer is the answer of GET /search.
//
// @created-by T004
type SearchAnswer struct {
	Query string      `json:"query"`
	Hits  []SearchHit `json:"hits"`
}

// CardPage is one page of GET /cards, newest first.
//
// @created-by T004
type CardPage struct {
	Cards      []ShortCard `json:"cards"`
	NextCursor string      `json:"next_cursor"` // "" on the last page
}

// Atom is one exact fact stored on a card.
//
// @created-by T004
type Atom struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

// EntityRef is an entity linked to a card.
//
// @created-by T004
type EntityRef struct {
	Kind string `json:"kind"`
	Name string `json:"name"`
}

// CardSource points to the record a card came from.
//
// @created-by T004
type CardSource struct {
	Name        string `json:"name"`
	RecordKind  string `json:"record_kind"`
	ExternalID  string `json:"external_id"`
	RecordTitle string `json:"record_title"`
	PathOrURL   string `json:"path_or_url"`
}

// CardOrigin is the instance that owns a card. Own is true for a card of this instance.
//
// @created-by T039
// @spec FR-017
type CardOrigin struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Own  bool   `json:"own"`
}

// FullCard is one card with everything. It mirrors the feature 006 get_card
// answer; the summary is not cut.
//
// @created-by T004
// @spec FR-001
type FullCard struct {
	ShortCard
	Atoms      []Atom      `json:"atoms"`
	Keywords   []string    `json:"keywords"`
	Importance int         `json:"importance"`
	Pinned     bool        `json:"pinned"`
	Entities   []EntityRef `json:"entities"`
	Related    []ShortCard `json:"related"`
	Source     CardSource  `json:"source"`
	Origin     CardOrigin  `json:"origin"`
	// SupersededBy and ConflictsWith are the contradiction marks (ids ascending).
	//
	// @created-by T023
	SupersededBy  []int64 `json:"superseded_by,omitempty"`
	ConflictsWith []int64 `json:"conflicts_with,omitempty"`
	// Frontmatter is the frontmatter object of a markdown card, with masked values. It is left
	// out for other cards.
	//
	// @created-by T038
	// @spec FR-022
	Frontmatter map[string]any `json:"frontmatter,omitempty"`
}

// Graph node kinds and the edge kind for card-entity links.
//
// @created-by T004
const (
	NodeCard     = "card"
	NodeEntity   = "entity"
	EdgeMentions = "mentions"
)

// GraphNode is a card or an entity. ID is "card:<n>" or "entity:<n>".
//
// @created-by T004
type GraphNode struct {
	ID    string `json:"id"`
	Kind  string `json:"kind"`
	Label string `json:"label"`
	Type  string `json:"type"`
}

// GraphEdge links two nodes. Kind is "mentions" for card-entity and the
// card_links kind for card-card.
//
// @created-by T004
type GraphEdge struct {
	From string `json:"from"`
	To   string `json:"to"`
	Kind string `json:"kind"`
}

// Graph is the answer of GET /graph.
//
// @created-by T004
type Graph struct {
	Nodes []GraphNode `json:"nodes"`
	Edges []GraphEdge `json:"edges"`
}

// SyncInfo is the last sync run of a source.
//
// @created-by T004
type SyncInfo struct {
	StartedAt    Time   `json:"started_at"`
	FinishedAt   *Time  `json:"finished_at,omitempty"`
	Status       string `json:"status"`
	ItemsNew     int    `json:"items_new"`
	SegmentsNew  int    `json:"segments_new"`
	CardsCreated int    `json:"cards_created"`
	ParseErrors  int    `json:"parse_errors"`
	Error        string `json:"error,omitempty"`
}

// Source is one collector source (SourceDTO in data-model.md).
//
// @created-by T004
// @modified-by T020
// @modified-by T002
type Source struct {
	ID        int64        `json:"id"`
	Name      string       `json:"name"`
	Kind      string       `json:"kind"`
	Enabled   bool         `json:"enabled"`
	IntervalS int          `json:"interval_s"`
	LastSync  *SyncInfo    `json:"last_sync,omitempty"`
	Warnings  []WarningDTO `json:"warnings"`
	// DisabledByConfig is true when the collector of the source kind is off in the
	// config. Enabled keeps the value of the stored row.
	//
	// @created-by T020
	// @spec FR-009
	DisabledByConfig bool `json:"disabled_by_config,omitempty"`
	// Internal is true when memortex itself writes the source on demand and the scheduler
	// never syncs it. IntervalS stays in the answer for old clients.
	//
	// @created-by T002
	// @spec tiny/261207-internal-sources
	Internal bool `json:"internal,omitempty"`
	// Cards is the number of cards of the source. Only an internal source has it.
	//
	// @created-by T002
	// @spec tiny/261207-internal-sources
	Cards int `json:"cards,omitempty"`
	// LastWriteAt is the time of the newest item write. Only an internal source has it.
	//
	// @created-by T002
	// @spec tiny/261207-internal-sources
	LastWriteAt *Time `json:"last_write_at,omitempty"`
}

// SourceList is the answer of GET /sources.
//
// @created-by T038
// @modified-by T020
// @spec FR-016
type SourceList struct {
	Sources []Source `json:"sources"`
	// CollectorsOff has one entry per collector that is off in the config. It is left
	// out when no collector is off.
	//
	// @created-by T020
	// @spec FR-009
	CollectorsOff []CollectorOff `json:"collectors_off,omitempty"`
}

// CollectorOff is the stored data of one collector that is off in the config. A
// kind with no source row has zero counts.
//
// @created-by T020
// @spec FR-009
type CollectorOff struct {
	Kind     string `json:"kind"`     // source kind
	Sources  int    `json:"sources"`  // source rows of this kind
	Sessions int    `json:"sessions"` // stored items of these sources
	Segments int    `json:"segments"` // stored segments of these items
	Cards    int    `json:"cards"`    // stored cards of these items
	// Waiting counts the segments that the card generator would take if the
	// collector were on.
	Waiting int `json:"waiting"`
}

// ProjectList is the answer of GET /projects.
//
// @created-by T004
// @spec FR-001
type ProjectList struct {
	Projects []string `json:"projects"`
}

// QueueCounts counts segments by state.
//
// @created-by T004
type QueueCounts struct {
	Open       int `json:"open"`
	Pending    int `json:"pending"`
	Processing int `json:"processing"`
	Carded     int `json:"carded"`
	Skipped    int `json:"skipped"`
	Failed     int `json:"failed"`
}

// FailedSegment is one failed segment in the queue summary.
//
// @created-by T004
type FailedSegment struct {
	SegmentID int64  `json:"segment_id"`
	Source    string `json:"source"`
	ItemTitle string `json:"item_title"`
	Attempts  int    `json:"attempts"`
	LastError string `json:"last_error"`
	UpdatedAt Time   `json:"updated_at"`
}

// QueueSummary is the answer of GET /queue.
//
// @created-by T004
type QueueSummary struct {
	Counts QueueCounts     `json:"counts"`
	Failed []FailedSegment `json:"failed"`
}

// CostDay is the spend of one local day (YYYY-MM-DD).
//
// @created-by T004
type CostDay struct {
	Day   string  `json:"day"`
	USD   float64 `json:"usd"`
	Cards int     `json:"cards"`
}

// CostMonth is the spend since FromDay.
//
// @created-by T004
type CostMonth struct {
	FromDay string  `json:"from_day"`
	USD     float64 `json:"usd"`
	Cards   int     `json:"cards"`
}

// CostLimits are the budget limits from the settings.
//
// @created-by T004
type CostLimits struct {
	DailyUSD   float64 `json:"daily_usd"`
	DailyCards int     `json:"daily_cards"`
}

// CostSummary is the answer of GET /costs. Days has 30 entries, oldest first,
// zero days included.
//
// @created-by T004
type CostSummary struct {
	Today  CostDay    `json:"today"`
	Month  CostMonth  `json:"month"`
	Limits CostLimits `json:"limits"`
	Days   []CostDay  `json:"days"`
}

// Setting is one setting with its limits (SettingDTO in data-model.md).
// Value, Default, Min, Max and Values depend on Type.
//
// @created-by T004
type Setting struct {
	Key     string `json:"key"`
	Type    string `json:"type"`
	Value   any    `json:"value"`
	Default any    `json:"default"`
	Min     any    `json:"min,omitempty"`
	Max     any    `json:"max,omitempty"`
	Values  []any  `json:"values,omitempty"`
	Label   string `json:"label"`
}

// SyncAnswer is the answer of POST /sync, /sync/pause and /sync/resume. Off
// names the requested sources that did not start because their collector is off
// in the config; it is left out when there is none.
//
// @created-by T004
// @modified-by T012
// @spec FR-008
type SyncAnswer struct {
	Started []string `json:"started"`
	Busy    []string `json:"busy"`
	Paused  bool     `json:"paused"`
	Off     []string `json:"off,omitempty"` // @created-by T012
}

// ShutdownAnswer is the answer of POST /shutdown.
//
// @created-by T021
// @spec FR-025
type ShutdownAnswer struct {
	Stopping bool `json:"stopping"`
}

// SearchParams are the inputs of the client Search call. From and To are
// local YYYY-MM-DD days. Limit 0 means the server default.
//
// @created-by T004
type SearchParams struct {
	Query   string
	Project string
	Type    string
	From    string
	To      string
	Limit   int
}

// CardParams are the inputs of the client Cards call. Cursor is the
// NextCursor of the previous page.
//
// @created-by T004
type CardParams struct {
	Project string
	Type    string
	From    string
	To      string
	Limit   int
	Cursor  string
}

// OutcomeDecision is one decision of an outcome (POST /outcomes).
//
// @created-by T032
// @spec FR-041
type OutcomeDecision struct {
	Text   string `json:"text"`
	Reason string `json:"reason,omitempty"`
}

// OutcomeRejected is one rejected option of an outcome.
//
// @created-by T032
// @spec FR-041
type OutcomeRejected struct {
	Option string `json:"option"`
	Reason string `json:"reason,omitempty"`
}

// OutcomeProblem is one problem of an outcome and its fix.
//
// @created-by T032
// @spec FR-041
type OutcomeProblem struct {
	Problem string `json:"problem"`
	Fix     string `json:"fix,omitempty"`
}

// isPlainString reports whether data is a JSON string.
func isPlainString(data []byte) bool {
	return bytes.HasPrefix(bytes.TrimSpace(data), []byte(`"`))
}

// UnmarshalJSON reads an object or a plain string as the text.
//
// @created-by T040
// @spec FR-041
func (d *OutcomeDecision) UnmarshalJSON(data []byte) error {
	if isPlainString(data) {
		*d = OutcomeDecision{}
		return json.Unmarshal(data, &d.Text)
	}
	type plain OutcomeDecision
	return json.Unmarshal(data, (*plain)(d))
}

// UnmarshalJSON reads an object or a plain string as the option.
//
// @created-by T040
// @spec FR-041
func (r *OutcomeRejected) UnmarshalJSON(data []byte) error {
	if isPlainString(data) {
		*r = OutcomeRejected{}
		return json.Unmarshal(data, &r.Option)
	}
	type plain OutcomeRejected
	return json.Unmarshal(data, (*plain)(r))
}

// UnmarshalJSON reads an object or a plain string as the problem text.
//
// @created-by T040
// @spec FR-041
func (p *OutcomeProblem) UnmarshalJSON(data []byte) error {
	if isPlainString(data) {
		*p = OutcomeProblem{}
		return json.Unmarshal(data, &p.Problem)
	}
	type plain OutcomeProblem
	return json.Unmarshal(data, (*plain)(p))
}

// OutcomeRequest is the body of POST /outcomes.
//
// @created-by T032
// @spec FR-041
type OutcomeRequest struct {
	Project   string            `json:"project"`
	Summary   string            `json:"summary"`
	Decisions []OutcomeDecision `json:"decisions,omitempty"`
	Rejected  []OutcomeRejected `json:"rejected,omitempty"`
	Problems  []OutcomeProblem  `json:"problems,omitempty"`
	Tags      []string          `json:"tags,omitempty"`
}

// OutcomeAnswer is the answer of POST /outcomes: 201 for a new outcome, 200 with
// Duplicate true for content that was stored before.
//
// @created-by T032
// @spec FR-044
type OutcomeAnswer struct {
	OutcomeCardID   int64   `json:"outcome_card_id"`
	DecisionCardIDs []int64 `json:"decision_card_ids"`
	Duplicate       bool    `json:"duplicate"`
}

// ExchangeExport holds the export counts of one exchange run.
//
// @created-by T053
// @spec FR-020
type ExchangeExport struct {
	Written    int `json:"written"`
	Updated    int `json:"updated"`
	Removed    int `json:"removed"`
	Tombstones int `json:"tombstones"`
	// Filtered is the number of card notes removed because the export filter
	// drops their live card.
	//
	// @created-by T006
	Filtered int `json:"filtered"`
}

// ExchangeImport holds the import counts of one exchange run.
//
// @created-by T053
// @spec FR-020
type ExchangeImport struct {
	Imported  int `json:"imported"`
	Updated   int `json:"updated"`
	Deleted   int `json:"deleted"`
	Unchanged int `json:"unchanged"`
	Skipped   int `json:"skipped"`
	Failed    int `json:"failed"`
}

// ExchangeWarning is a problem found in the sync folder. RaisedAt is set in
// GET /status and left out in the answer of POST /exchange.
//
// @created-by T053
// @spec FR-020
type ExchangeWarning struct {
	Folder   string `json:"folder"`
	Path     string `json:"path"`
	Kind     string `json:"kind"`
	Message  string `json:"message"`
	RaisedAt *Time  `json:"raised_at,omitempty"`
}

// Location names where the warning was raised: "folder/path", the folder alone
// or the path alone, and "sync folder" for a warning of the whole sync folder.
//
// @created-by T058
// @spec FR-021
func (w ExchangeWarning) Location() string {
	switch {
	case w.Folder != "" && w.Path != "":
		return w.Folder + "/" + w.Path
	case w.Folder != "":
		return w.Folder
	case w.Path != "":
		return w.Path
	default:
		return "sync folder"
	}
}

// ExchangeResult is the answer of POST /exchange (contracts/exchange-cli.md).
// Skipped is true when the run did nothing because the sync folder is not
// available (FR-022); the command then exits with code 1.
//
// @created-by T053
// @modified-by T058
// @spec FR-020
type ExchangeResult struct {
	Skipped    bool              `json:"skipped,omitempty"`
	Export     ExchangeExport    `json:"export"`
	Import     ExchangeImport    `json:"import"`
	DurationMS int64             `json:"duration_ms"`
	Warnings   []ExchangeWarning `json:"warnings"`
}

// ExchangeInstance names this instance in the sync folder.
//
// @created-by T053
// @spec FR-017
type ExchangeInstance struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// ExchangeLastRun is the last exchange run in GET /status.
//
// @created-by T053
// @spec FR-017
type ExchangeLastRun struct {
	FinishedAt Time           `json:"finished_at"`
	Status     string         `json:"status"`  // ok, partial, failed, skipped
	Trigger    string         `json:"trigger"` // start, timer, card, manual
	Export     ExchangeExport `json:"export"`
	Import     ExchangeImport `json:"import"`
}

// ExchangeStatus is the exchange object of GET /status. When Enabled is false,
// every other field is left out.
//
// @created-by T053
// @spec FR-017
type ExchangeStatus struct {
	Enabled  bool              `json:"enabled"`
	Instance *ExchangeInstance `json:"instance,omitempty"`
	LastRun  *ExchangeLastRun  `json:"last_run,omitempty"`
	Warnings []ExchangeWarning `json:"warnings,omitempty"`
	// WarningsTotal is the number of all warnings. Warnings holds only the newest
	// ones, so the views print "... and N more" when the total is larger.
	WarningsTotal int `json:"warnings_total,omitempty"`
	// ExportProjects is the active export filter; absent means all projects.
	// It is set only when Enabled is true.
	//
	// @created-by T006
	ExportProjects []string `json:"export_projects,omitempty"`
}

// MoreWarnings returns how many warnings are not in Warnings.
//
// @created-by T058
// @spec FR-021
func (e ExchangeStatus) MoreWarnings() int {
	return max(0, e.WarningsTotal-len(e.Warnings))
}

// NoteRequest is the body of POST /notes: one manual record. Type, Reason,
// Project and Tags are optional; the daemon uses the type "note" when Type is empty.
//
// @created-by T007
// @spec FR-004
type NoteRequest struct {
	Text    string   `json:"text"`
	Type    string   `json:"type,omitempty"`
	Reason  string   `json:"reason,omitempty"`
	Project string   `json:"project,omitempty"`
	Tags    []string `json:"tags,omitempty"`
}

// NoteAnswer is the answer of POST /notes: 201 for a new card, 200 with Duplicate
// true for the existing card of the same type, project and masked text.
//
// @created-by T007
// @spec FR-004
type NoteAnswer struct {
	CardID    int64  `json:"card_id"`
	Type      string `json:"type"`
	Project   string `json:"project"`
	Duplicate bool   `json:"duplicate"`
}

// RejectLinkRequest is the body of POST /links/reject: the two cards whose
// automatic contradiction links the user rejects. The order does not matter.
//
// @created-by T025
// @spec FR-011
type RejectLinkRequest struct {
	CardA int64 `json:"card_a"`
	CardB int64 `json:"card_b"`
}

// RejectLinkAnswer is the 200 answer of POST /links/reject. Removed is the
// number of deleted automatic links; it is at least 1 (0 gives 404).
//
// @created-by T025
// @spec FR-011
type RejectLinkAnswer struct {
	Removed int   `json:"removed"`
	CardA   int64 `json:"card_a"`
	CardB   int64 `json:"card_b"`
}

// Feedback is the mark counters of a card in read answers.
//
// @created-by T007
type Feedback struct {
	Useful      int  `json:"useful"`
	Wrong       int  `json:"wrong"`
	MarkedWrong bool `json:"marked_wrong"`
}

// FeedbackRequest is the body of POST /feedback.
//
// @created-by T007
type FeedbackRequest struct {
	CardID  int64  `json:"card_id"`
	Verdict string `json:"verdict"` // "useful" | "wrong"
	Reason  string `json:"reason,omitempty"`
	Source  string `json:"source"` // "agent" | "user"
	Client  string `json:"client,omitempty"`
}

// FeedbackAnswer is the answer of POST /feedback.
//
// @created-by T007
type FeedbackAnswer struct {
	CardID    int64 `json:"card_id"`
	Duplicate bool  `json:"duplicate"`
	Useful    int   `json:"useful"`
	Wrong     int   `json:"wrong"`
}

// UsageRequest is the body of POST /usage.
//
// @created-by T007
type UsageRequest struct {
	Tool     string  `json:"tool"`
	Returned []int64 `json:"returned"`
	Opened   []int64 `json:"opened"`
}

// QualityFilter is the filter of a quality report.
//
// @created-by T007
type QualityFilter struct {
	Project   string `json:"project"`
	Namespace string `json:"namespace"`
}

// QualityCounts is the count block of one card origin.
//
// @created-by T007
type QualityCounts struct {
	Total    int `json:"total"`
	Thin     int `json:"thin,omitempty"`
	DupCards int `json:"dup_cards,omitempty"`
	Unused   int `json:"unused,omitempty"`
	Wrong    int `json:"wrong,omitempty"`
}

// QualityWorstCard is one card of the worst list.
//
// @created-by T007
type QualityWorstCard struct {
	ID      int64    `json:"id"`
	Title   string   `json:"title"`
	Project string   `json:"project"`
	Type    string   `json:"type"`
	Date    Time     `json:"date"`
	Origin  string   `json:"origin"`
	Reasons []string `json:"reasons"`
	Useful  int      `json:"useful"`
	Wrong   int      `json:"wrong"`
}

// QualityDupCard is one card of a duplicate group.
//
// @created-by T007
type QualityDupCard struct {
	ID         int64  `json:"id"`
	Title      string `json:"title"`
	Project    string `json:"project"`
	Type       string `json:"type"`
	Date       Time   `json:"date"`
	Supersedes int64  `json:"supersedes,omitempty"`
}

// QualityDupGroup is a group of near-duplicate cards.
//
// @created-by T007
type QualityDupGroup struct {
	Group int64            `json:"group"`
	Score int              `json:"score"`
	Cards []QualityDupCard `json:"cards"`
}

// QualityReport is the answer of GET /quality.
//
// @created-by T007
type QualityReport struct {
	BuiltAt    *Time                    `json:"built_at,omitempty"` // nil before the first build
	Status     string                   `json:"status"`             // "never" | "ok" | "failed"
	Filter     QualityFilter            `json:"filter"`
	Total      int                      `json:"total"`
	NotChecked int                      `json:"not_checked"`
	Thin       int                      `json:"thin"`
	DupGroups  int                      `json:"dup_groups"`
	DupCards   int                      `json:"dup_cards"`
	Unused     int                      `json:"unused"`
	Useful     int                      `json:"useful"`
	Wrong      int                      `json:"wrong"`
	UnusedDays int                      `json:"unused_days"`
	ByOrigin   map[string]QualityCounts `json:"by_origin"`
	Worst      []QualityWorstCard       `json:"worst"`
	Groups     []QualityDupGroup        `json:"groups"`
}

// QualityRebuildAnswer is the answer of POST /quality/rebuild.
//
// @created-by T007
type QualityRebuildAnswer struct {
	Queued bool `json:"queued"`
}

// QualityStatus is the quality field of GET /status.
//
// @created-by T007
type QualityStatus struct {
	Status string `json:"status"`
	// ErrorClass is the class of the last failed build (status "failed"); never card text.
	ErrorClass string `json:"error_class,omitempty"`
	BuiltAt    *Time  `json:"built_at,omitempty"`
	ThinPct    int    `json:"thin_pct"`
	DupGroups  int    `json:"dup_groups"`
	Unused     int    `json:"unused"`
	Wrong      int    `json:"wrong"`
}

// ProbeAnswer is the answer of POST /doctor/probe (contracts/api.md). The probe runs one
// writer transaction that inserts a row, reads it back and rolls back. OK is true when all
// steps passed; then Steps lists them in order. When a step failed, FailedStep names it and
// Error holds a safe, redacted text.
//
// @created-by T013
// @spec FR-060
type ProbeAnswer struct {
	OK         bool     `json:"ok"`
	Steps      []string `json:"steps,omitempty"`
	FailedStep string   `json:"failed_step,omitempty"`
	Error      string   `json:"error,omitempty"`
}

// ScopeStatus is the scope block of GET /status and `status --json`
// (contracts/cli-status-search.md).
//
// @created-by T027
// @spec FR-025
type ScopeStatus struct {
	// BundleState is "none", "ok" or "invalid".
	BundleState string `json:"bundle_state"`
	// BundlePath is the bundle folder; empty when there is no bundle.
	BundlePath string `json:"bundle_path,omitempty"`
	// BundleID is the id of bundle.yaml; empty unless the state is "ok".
	BundleID string `json:"bundle_id,omitempty"`
	// Problems lists the bundle problems. It is an empty array, never null.
	Problems []ScopeProblem `json:"problems"`
	// LastOKReadAt is the last time the bundle was read with state ok; nil when never.
	LastOKReadAt *Time `json:"last_ok_read_at,omitempty"`
	// CheckedAt is the time of the last scope recompute; nil before the first one.
	CheckedAt *Time `json:"checked_at,omitempty"`
	// Cards counts the cards per scope.
	Cards ScopeCards `json:"cards"`
	// Mode is the instance mode: "normal" or "team-only".
	//
	// @created-by T041
	// @spec FR-031
	Mode string `json:"mode"`
	// Items counts the items per scope.
	//
	// @created-by T041
	// @spec FR-031
	Items ScopeCards `json:"items"`
	// Deletions7d is the number of scope_deletions rows of the last 7 days. It is set only in
	// team-only mode and is omitted otherwise.
	//
	// @created-by T043
	// @spec FR-033
	Deletions7d int `json:"deletions_7d,omitempty"`
}

// ScopeProblem is one bundle problem with its position in the file.
//
// @created-by T027
// @spec FR-025
type ScopeProblem struct {
	File    string `json:"file"`
	Line    int    `json:"line"`
	Column  int    `json:"column"`
	Message string `json:"message"`
}

// ProfilesStatus is the profiles block of GET /status and `status --json`
// (specs/032-bundles-and-profiles/contracts/status-output.md). Every text in it is redacted.
//
// @created-by T023
// @spec FR-017
type ProfilesStatus struct {
	// Packs lists the loaded packs; an empty array, never null.
	Packs []string `json:"packs"`
	// CustomTypes counts the card types that the bundle declares.
	CustomTypes int `json:"custom_types"`
	// Items lists the profiles sorted by id; an empty array, never null.
	Items []ProfileItem `json:"items"`
	// Problems lists the profile problems; an empty array, never null.
	Problems []ScopeProblem `json:"problems"`
	// RequeuedTotal counts the cards that a profile change sent to the queue again.
	RequeuedTotal int `json:"requeued_total"`
	// CheckedAt is the time of the last profile load; nil before the first one.
	CheckedAt *Time `json:"checked_at,omitempty"`
}

// ProfileItem is one profile in ProfilesStatus.
//
// @created-by T023
// @spec FR-017
type ProfileItem struct {
	ID      string `json:"id"`
	Version int    `json:"version"`
	// Layer is "builtin", "bundle", "user" or "pack:<name>".
	Layer string `json:"layer"`
	// State is "active" or "disabled".
	State string `json:"state"`
	// Drift is true when cards use an older version of the profile.
	Drift bool `json:"drift"`
}

// ScopeCards holds the number of cards per scope.
//
// @created-by T027
// @spec FR-025
type ScopeCards struct {
	Personal int `json:"personal"`
	Team     int `json:"team"`
}
