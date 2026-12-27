package mcpserver

// ShortCard is a card in a list answer. The summary is cut at 400 runes.
//
// @created-by T009
// @spec FR-001
type ShortCard struct {
	ID      int64  `json:"id"`
	Title   string `json:"title"`
	Summary string `json:"summary"`
	Type    string `json:"type"`
	Project string `json:"project"` // slug, "" when the card has no project
	Date    string `json:"date"`    // YYYY-MM-DD in UTC
	// Scope is the scope of the card: "personal" or "team" (FR-002).
	//
	// @created-by T009
	Scope string `json:"scope"`
	// SupersededBy lists the newer cards that replace this card; ConflictsWith lists the
	// cards that contradict it. Ids are ascending; both are left out when empty (FR-009, FR-010).
	// FullCard embeds ShortCard, so get_card carries the same fields.
	//
	// @created-by T022
	SupersededBy  []int64 `json:"superseded_by,omitempty"`
	ConflictsWith []int64 `json:"conflicts_with,omitempty"`
	// Feedback holds the feedback marks of the card; it is left out when the card has none.
	//
	// @created-by T035
	Feedback *FeedbackMarks `json:"feedback,omitempty"`
	// Path, Section and Source describe a markdown card: the relative file path, the heading of
	// the segment and "markdown:<name>". They are left out for other cards.
	//
	// @created-by T021
	// @modified-by T022
	Path    string `json:"path,omitempty"`
	Section string `json:"section,omitempty"`
	Source  string `json:"source,omitempty"`
	// StaleSince is the UTC RFC 3339 time when the file of the card went away. It is left out
	// for an active card.
	//
	// @created-by T026
	StaleSince string `json:"stale_since,omitempty"`
}

// FeedbackMarks is the feedback counters of a card in tool answers.
//
// @created-by T035
type FeedbackMarks struct {
	Useful      int  `json:"useful"`
	Wrong       int  `json:"wrong"`
	MarkedWrong bool `json:"marked_wrong"`
}

// Atom is one exact fact stored on a card.
//
// @created-by T009
type Atom struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

// EntityRef is an entity linked to a card.
//
// @created-by T009
type EntityRef struct {
	Kind string `json:"kind"`
	Name string `json:"name"`
}

// SourceRef points to the record a card came from.
//
// @created-by T009
type SourceRef struct {
	Source      string `json:"source"`
	RecordKind  string `json:"record_kind"`
	RecordID    string `json:"record_id"`
	RecordTitle string `json:"record_title"`
	Location    string `json:"location"`
}

// FullCard is one card with everything get_card shows. Its summary is not cut.
//
// @created-by T009
// @modified-by T013
// @spec FR-002
type FullCard struct {
	ShortCard
	scopeFields
	Atoms      []Atom      `json:"atoms"`
	Keywords   string      `json:"keywords"`
	Importance int         `json:"importance"`
	Pinned     bool        `json:"pinned"`
	Entities   []EntityRef `json:"entities"`
	Related    []ShortCard `json:"related"`
	Source     SourceRef   `json:"source"`
	// Origin is set only for a card of another instance (FR-017); an own card has none.
	Origin *CardOrigin `json:"origin,omitempty"`
	// Frontmatter is the frontmatter object of a markdown card, with masked values. It is left
	// out for other cards.
	//
	// @created-by T038
	// @spec FR-022
	Frontmatter map[string]any `json:"frontmatter,omitempty"`
}

// CardOrigin names the instance that owns a foreign card.
//
// @created-by T044
// @spec FR-017
type CardOrigin struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// LatestCard is a card id and title in the about_me project summary.
//
// @created-by T009
type LatestCard struct {
	ID    int64  `json:"id"`
	Title string `json:"title"`
	// Scope is the scope of the card: "personal" or "team" (FR-002).
	//
	// @created-by T009
	Scope string `json:"scope"`
}

// ActiveProject is one project of the about_me answer.
//
// @created-by T009
// @spec FR-004
type ActiveProject struct {
	Slug     string       `json:"slug"`
	Name     string       `json:"name"`
	Cards30d int          `json:"cards_30d"`
	LastDate string       `json:"last_date"` // YYYY-MM-DD
	Latest   []LatestCard `json:"latest"`
}

// ProfileEntry is one profile section card.
//
// @created-by T009
type ProfileEntry struct {
	ID    int64  `json:"id"`
	Title string `json:"title"`
	Text  string `json:"text"`
}

// SearchAnswer is the structured output of the search tool.
//
// @created-by T009
// @modified-by T013
type SearchAnswer struct {
	scopeFields
	Query string      `json:"query"`
	Count int         `json:"count"`
	Cards []ShortCard `json:"cards"`
}

// RecentAnswer is the structured output of the recent tool.
//
// @created-by T009
// @modified-by T013
type RecentAnswer struct {
	scopeFields
	Days    int         `json:"days"`
	Project string      `json:"project"`
	Count   int         `json:"count"`
	Cards   []ShortCard `json:"cards"`
}

// AboutMeAnswer is the structured output of the about_me tool.
//
// @created-by T009
// @modified-by T013
type AboutMeAnswer struct {
	scopeFields
	ProfilePath string          `json:"profile_path"`
	Profile     []ProfileEntry  `json:"profile"`
	Projects    []ActiveProject `json:"projects"`
}

// ProjectRef is the project block of the get_project_summary answer.
//
// @created-by T012
// @modified-by T018
// @spec FR-011
type ProjectRef struct {
	Slug string `json:"slug"`
	Name string `json:"name"`
	Path string `json:"path"` // local folder, "" when unknown
}

// ProjectSummaryAnswer is the structured output of the get_project_summary tool.
//
// LastKnown is set only when LatestWork is empty.
//
// @created-by T012
// @modified-by T018, T013
// @spec FR-011
type ProjectSummaryAnswer struct {
	scopeFields
	Project       ProjectRef  `json:"project"`
	FirstActivity string      `json:"first_activity"` // YYYY-MM-DD in UTC
	LastActivity  string      `json:"last_activity"`  // YYYY-MM-DD in UTC
	Cards         int         `json:"cards"`
	Technologies  []string    `json:"technologies"`
	Agreements    []ShortCard `json:"agreements"`
	LatestWork    []ShortCard `json:"latest_work"`
	LastKnown     *ShortCard  `json:"last_known,omitempty"`
}

// ProjectGroup is the cards of one project in the find_similar_features answer.
//
// @created-by T014
// @modified-by T020
// @spec FR-030
type ProjectGroup struct {
	Project string      `json:"project"`
	Cards   []ShortCard `json:"cards"`
}

// SimilarAnswer is the structured output of the find_similar_features tool.
//
// Groups are ordered by their best card score.
//
// @created-by T014
// @modified-by T013
// @spec FR-030
type SimilarAnswer struct {
	scopeFields
	Query    string         `json:"query"`
	Excluded string         `json:"excluded"`
	Groups   []ProjectGroup `json:"groups"`
}

// DecisionItem is one decision in the get_decisions answer.
//
// Source is "session", "git", "outcome" or the raw source kind.
//
// @created-by T024
// @spec FR-021
type DecisionItem struct {
	CardID   int64    `json:"card_id"`
	Date     string   `json:"date"` // YYYY-MM-DD in UTC
	Project  string   `json:"project"`
	Text     string   `json:"text"`
	Reason   string   `json:"reason"`
	Rejected []string `json:"rejected"`
	Source   string   `json:"source"`
	// Scope is the scope of the card: "personal" or "team" (FR-002).
	//
	// @created-by T009
	Scope string `json:"scope"`
	// SupersededBy and ConflictsWith are the marks of the card (FR-009); both are left out when empty.
	//
	// @created-by T022
	SupersededBy  []int64 `json:"superseded_by,omitempty"`
	ConflictsWith []int64 `json:"conflicts_with,omitempty"`
	// Feedback holds the feedback marks of the card; it is left out when the card has none.
	//
	// @created-by T035
	Feedback *FeedbackMarks `json:"feedback,omitempty"`
}

// DecisionsAnswer is the structured output of the get_decisions tool.
//
// Items are ordered newest first.
//
// @created-by T024
// @modified-by T013
// @spec FR-021
type DecisionsAnswer struct {
	scopeFields
	Project string         `json:"project"`
	Module  string         `json:"module"`
	Items   []DecisionItem `json:"items"`
}
