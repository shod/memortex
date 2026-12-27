package search

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/shod/memortex/internal/store"
)

// Defaults for the search.* settings. They apply when a setting is missing or invalid.
const (
	defaultTopK         = 8
	defaultCandidates   = 50
	defaultHalfLifeDays = 120
	maxLimit            = 50
	defaultNamespace    = "personal"
)

// Setting keys and valid ranges (FR-018, FR-019).
const (
	keyTopK         = "search.top_k"
	keyCandidates   = "search.candidates"
	keyHalfLifeDays = "search.half_life_days"
)

// Searcher runs ranked card search over a store reader.
//
// @created-by T016
// @spec FR-009, FR-010, FR-011
type Searcher struct {
	store *store.Store
	now   func() time.Time
	log   *slog.Logger
	// candidates overrides the search.candidates setting when > 0 (internal test hook).
	candidates int
}

// Option configures a Searcher.
//
// @created-by T016
type Option func(*Searcher)

// WithClock sets the clock used for freshness.
//
// @created-by T016
func WithClock(now func() time.Time) Option {
	return func(s *Searcher) { s.now = now }
}

// WithLogger sets the logger.
//
// @created-by T016
func WithLogger(l *slog.Logger) Option {
	return func(s *Searcher) { s.log = l }
}

// withCandidates sets the BM25 candidate count (overrides search.candidates).
// Unexported test hook; T019 must use it as the LIMIT of store.SearchCandidates.
//
// @created-by T016
// @spec FR-011
func withCandidates(n int) Option {
	return func(s *Searcher) { s.candidates = n }
}

// Query is a search request.
//
// @created-by T016
// @modified-by T021
type Query struct {
	Text      string
	Namespace string // default "personal"
	Project   string // slug, optional
	Type      string // optional
	// Types limits results to cards of any of these types. Empty means no limit.
	//
	// @created-by T008
	Types []string
	// ExcludeProject drops cards of this project slug. Empty means no exclusion.
	//
	// @created-by T008
	ExcludeProject string
	// Scope limits results to "personal" or "team" cards. Empty and "all" mean no limit.
	// Any other value makes Search return ErrInvalidScope.
	//
	// @created-by T017
	// @modified-by T021
	Scope    string
	From, To time.Time
	Limit    int // 0 means the search.top_k setting
	// ExcludeStale drops cards of stale items (a deleted markdown file) before the limit.
	// The default (false) keeps them with a demoted score.
	//
	// @created-by T026
	ExcludeStale bool
}

// ErrInvalidScope is returned by Search when Query.Scope is not "", "all", "personal" or "team".
//
// @created-by T021
// @spec FR-023
var ErrInvalidScope = errors.New("search: invalid scope (want all, personal or team)")

// ValidScope reports whether s is a valid Query.Scope value.
//
// @created-by T021
// @spec FR-023
func ValidScope(s string) bool {
	switch s {
	case "", "all", "personal", "team":
		return true
	}
	return false
}

// Result is one ranked card.
//
// @created-by T016
type Result struct {
	CardID     int64
	Title      string
	Summary    string
	Type       string
	Project    string
	OccurredAt time.Time
	BM25       float64
	AgeDays    float64
	Score      float64
	// Useful and Wrong are the feedback counters of the card.
	//
	// @created-by T034
	// @modified-by T036
	Useful int
	Wrong  int
	// Scope is the scope of the card: "personal" or "team".
	//
	// @created-by T022
	Scope string
	// Path, Section and SourceName describe the origin of a markdown card: the relative file
	// path, the heading of the first segment of its batch and the source name. They are empty
	// for other cards.
	//
	// @created-by T021
	// @modified-by T022
	Path       string
	Section    string
	SourceName string
	// StaleSince is the UTC time when the file of the card went away. It is nil for an active
	// card. A pointer is used so that "not stale" is not a zero time.
	//
	// @created-by T026
	StaleSince *time.Time
}

// New creates a Searcher.
//
// @created-by T016
func New(r *store.Store, opts ...Option) *Searcher {
	s := &Searcher{store: r, now: time.Now, log: slog.Default()}
	for _, o := range opts {
		o(s)
	}
	return s
}

// Search returns ranked cards. It never returns an error because of q.Text.
// Errors are only store errors and context cancellation.
//
// @created-by T016
// @modified-by T019
// @modified-by T028
// @modified-by T031
// @modified-by T021
// @modified-by T022
// @modified-by T031
// @spec FR-009, FR-010, FR-011, FR-018, FR-019
func (s *Searcher) Search(ctx context.Context, q Query) ([]Result, error) {
	if !ValidScope(q.Scope) {
		return nil, fmt.Errorf("%w: %q", ErrInvalidScope, q.Scope)
	}
	match, ok := BuildMatch(q.Text)
	if !ok {
		return []Result{}, nil
	}
	if !q.From.IsZero() && !q.To.IsZero() && q.From.After(q.To) {
		return []Result{}, nil
	}
	// Settings are read on every call, so a change applies without reopening the store.
	limit := q.Limit
	if limit <= 0 {
		limit = readTopK(ctx, s.store)
	}
	if limit > maxLimit {
		limit = maxLimit
	}
	capN := s.candidates
	if capN <= 0 {
		capN = s.store.SettingInt(ctx, keyCandidates, defaultCandidates, 1, 500)
	}
	halfLife := float64(readHalfLifeDays(ctx, s.store))
	fbCfg := readFeedbackConfig(ctx, s.store)
	stalePct := readStalePct(ctx, s.store)

	ns := q.Namespace
	if ns == "" {
		ns = defaultNamespace
	}
	// All filters go to the store so they apply before the BM25 candidate cap.
	cands, err := s.store.SearchCandidates(ctx, store.CandidateQuery{
		Match:          match,
		Namespace:      ns,
		ProjectSlug:    q.Project,
		CardType:       q.Type,
		Types:          q.Types,
		ExcludeProject: q.ExcludeProject,
		Scope:          q.Scope,
		ExcludeStale:   q.ExcludeStale,
		From:           q.From,
		To:             q.To,
		Limit:          capN,
	})
	if err != nil {
		return nil, err
	}
	kept := cands

	now := s.now()
	sortCandidatesWith(kept, now, halfLife, fbCfg, stalePct)
	if len(kept) > limit {
		kept = kept[:limit]
	}

	// The markdown fields come from one query for the final top-K only, so the hot
	// candidate query stays unchanged.
	ids := make([]int64, 0, len(kept))
	for _, c := range kept {
		ids = append(ids, c.CardID)
	}
	md, err := s.store.MarkdownFieldsByID(ctx, ids)
	if err != nil {
		return nil, err
	}

	res := make([]Result, 0, len(kept))
	for _, c := range kept {
		age := now.Sub(c.OccurredAt).Hours() / 24
		if age < 0 {
			age = 0
		}
		res = append(res, Result{
			CardID:     c.CardID,
			Title:      c.Title,
			Summary:    c.Summary,
			Type:       c.Type,
			Project:    c.ProjectSlug,
			OccurredAt: c.OccurredAt,
			BM25:       c.BM25,
			AgeDays:    age,
			Score:      scoreWith(c, now, halfLife, fbCfg, stalePct),
			Useful:     c.Useful,
			Wrong:      c.Wrong,
			Scope:      c.Scope,
			StaleSince: c.StaleAt,
			Path:       md[c.CardID].Path,
			Section:    md[c.CardID].Section,
			SourceName: md[c.CardID].SourceName,
		})
	}
	s.log.DebugContext(ctx, "search", "match", match, "candidates", len(cands), "results", len(res))
	return res, nil
}
