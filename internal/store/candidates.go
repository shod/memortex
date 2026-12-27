package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// CandidateQuery selects BM25 candidates for ranking.
//
// Empty ProjectSlug, empty CardType and zero From/To mean "no filter". The filters are
// combined with AND and apply before Limit; From and To are inclusive.
//
// Types keeps only cards whose type is in the list (empty means no filter). It combines
// with CardType by AND. ExcludeProject drops every card of the project with that slug,
// compared case-insensitively; an unknown slug drops nothing.
//
// @created-by T015
// @modified-by T027
// @modified-by T006
// @modified-by T021
// @spec FR-009, FR-010
type CandidateQuery struct {
	Match       string // FTS5 MATCH expression
	Namespace   string
	ProjectSlug string
	CardType    string
	From, To    time.Time
	Limit       int

	// Types is a multi-type filter: only these card types match.
	//
	// @created-by T006
	Types []string
	// ExcludeProject is a project slug whose cards are dropped (case-insensitive).
	//
	// @created-by T006
	ExcludeProject string

	// Scope keeps only cards with this scope ("personal" or "team"). Empty and "all" mean no
	// filter. It applies in the hits CTE, before the candidate limit (research R11).
	//
	// @created-by T021
	Scope string

	// ExcludeStale drops the cards of stale items (items.stale_at is set). It applies in the
	// hits CTE, before the candidate limit (research R13).
	//
	// @created-by T031
	ExcludeStale bool
}

// Candidate is a raw BM25 hit with the fields the ranker needs.
//
// @created-by T015
// @spec FR-009, FR-010
type Candidate struct {
	CardID      int64
	Title       string
	Summary     string
	Type        string
	ProjectSlug string
	OccurredAt  time.Time
	Importance  int // 1..3
	Pinned      bool
	BM25        float64 // positive, larger is better
	// Useful and Wrong are the feedback counters of the card (research R5).
	// They come from card_feedback_counts (0 when the card has no feedback).
	// @created-by T033
	// @modified-by T036
	Useful int
	Wrong  int
	// Scope is the scope of the card: "personal" or "team".
	//
	// @created-by T022
	Scope string
	// StaleAt is items.stale_at of the card: the time when the file went away. It is nil for
	// an active card.
	//
	// @created-by T031
	StaleAt *time.Time
}

// typesPlaceholderMarker is replaced in candidatesSQL by the optional card_type IN clause.
// The clause holds only "?" placeholders; the type values are always bound as arguments.
//
// @created-by T007
const typesPlaceholderMarker = "\n      /*TYPES*/"

// candidatesSQL is the hits CTE of docs/design/search.sql joined to cards and projects.
// bm25() is negative in SQLite (lower is better), so it is negated for a positive score.
//
// @modified-by T007
// @modified-by T021
// @modified-by T022
// @modified-by T031
const candidatesSQL = `
WITH hits AS (
    SELECT c.id,
           -bm25(cards_fts, 5.0, 4.0, 3.0, 2.0, 1.0) AS bm25_score
    FROM cards_fts
    JOIN cards c ON c.id = cards_fts.rowid
    WHERE cards_fts MATCH ?
      AND c.namespace = ?
      AND (? = '' OR c.scope = ?)
      AND (? = '' OR c.project_id IN (SELECT id FROM projects WHERE slug = ?))
      AND (? = '' OR c.card_type = ?)` + typesPlaceholderMarker + `
      AND (? = '' OR c.project_id IS NULL
           OR c.project_id NOT IN (SELECT id FROM projects WHERE slug = ? COLLATE NOCASE))
      AND (? = '' OR c.occurred_at >= ?)
      AND (? = '' OR c.occurred_at <= ?)
      AND (? = 0 OR NOT EXISTS (SELECT 1 FROM items si WHERE si.id = c.item_id AND si.stale_at IS NOT NULL))
    ORDER BY bm25(cards_fts, 5.0, 4.0, 3.0, 2.0, 1.0)
    LIMIT ?
)
SELECT c.id, c.title, c.summary, c.card_type, COALESCE(p.slug, ''),
       c.occurred_at, c.importance, c.pinned, h.bm25_score,
       COALESCE(fc.useful, 0), COALESCE(fc.wrong, 0), c.scope, it.stale_at
FROM hits h
JOIN cards c ON c.id = h.id
LEFT JOIN items it ON it.id = c.item_id
LEFT JOIN projects p ON p.id = c.project_id
LEFT JOIN card_feedback_counts fc ON fc.card_uid = c.uid
ORDER BY h.bm25_score DESC, c.id`

// buildCandidatesQuery returns the SQL and the arguments in placeholder order. The optional
// card_type IN list is built from "?" placeholders only, never from the values.
//
// @created-by T007
// @modified-by T021
// @modified-by T031
func buildCandidatesQuery(q CandidateQuery, ns, from, to string) (string, []any) {
	typesClause := ""
	scope := q.Scope
	if scope == "all" {
		scope = ""
	}
	args := []any{q.Match, ns, scope, scope, q.ProjectSlug, q.ProjectSlug, q.CardType, q.CardType}
	if len(q.Types) > 0 {
		marks := strings.TrimSuffix(strings.Repeat("?,", len(q.Types)), ",")
		typesClause = "\n      AND c.card_type IN (" + marks + ")"
		for _, t := range q.Types {
			args = append(args, t)
		}
	}
	args = append(args, q.ExcludeProject, q.ExcludeProject, from, from, to, to, boolToInt(q.ExcludeStale), q.Limit)
	return strings.Replace(candidatesSQL, typesPlaceholderMarker, typesClause, 1), args
}

// SearchCandidates runs the BM25 part of the search query and returns at most q.Limit
// raw candidates (positive BM25), best first. internal/search ranks them.
// An empty Namespace means the default "personal" namespace.
//
// @created-by T016
// @modified-by T017
// @modified-by T027
// @modified-by T007
// @modified-by T031
// @spec FR-009, FR-011
func (s *Store) SearchCandidates(ctx context.Context, q CandidateQuery) ([]Candidate, error) {
	if q.Match == "" {
		return nil, errors.New("store: search candidates: empty match expression")
	}
	if q.Limit <= 0 {
		return nil, fmt.Errorf("store: search candidates: limit %d is not positive", q.Limit)
	}
	ns := q.Namespace
	if ns == "" {
		ns = defaultNamespace
	}
	var from, to string
	if !q.From.IsZero() {
		from = formatTime(q.From)
	}
	if !q.To.IsZero() {
		to = formatTime(q.To)
	}
	query, args := buildCandidatesQuery(q, ns, from, to)
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("store: search candidates: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []Candidate
	for rows.Next() {
		var (
			c        Candidate
			pinned   int
			occurred string
			staleAt  sql.NullString
		)
		if err := rows.Scan(&c.CardID, &c.Title, &c.Summary, &c.Type, &c.ProjectSlug,
			&occurred, &c.Importance, &pinned, &c.BM25, &c.Useful, &c.Wrong, &c.Scope, &staleAt); err != nil {
			return nil, fmt.Errorf("store: search candidates: %w", err)
		}
		t, perr := time.Parse(time.RFC3339Nano, occurred)
		if perr != nil {
			return nil, fmt.Errorf("store: parse card time %q: %w", occurred, perr)
		}
		c.OccurredAt = t.UTC()
		c.Pinned = pinned != 0
		if staleAt.Valid {
			st, serr := time.Parse(time.RFC3339Nano, staleAt.String)
			if serr != nil {
				return nil, fmt.Errorf("store: parse stale_at %q: %w", staleAt.String, serr)
			}
			st = st.UTC()
			c.StaleAt = &st
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: search candidates: %w", err)
	}
	return out, nil
}

// MarkdownFields describe the origin of a markdown card.
//
// @created-by T022
// @spec FR-014
type MarkdownFields struct {
	Path       string // items.url: the relative file path
	Section    string // heading of the first segment (lowest seq) of the card batch
	SourceName string // sources.name, for example "markdown:notes"
	// StaleAt is items.stale_at: when the file went away. nil means the file is active.
	//
	// @created-by T031
	StaleAt *time.Time
}

// MarkdownFieldsByID returns the markdown fields of the cards that belong to a markdown
// source. Other cards and unknown ids are absent from the map. One query serves all ids, so
// callers fetch the fields for the final top-K only and the BM25 candidate query stays lean.
//
// @created-by T022
// @modified-by T031
// @spec FR-014
func (s *Store) MarkdownFieldsByID(ctx context.Context, ids []int64) (map[int64]MarkdownFields, error) {
	out := make(map[int64]MarkdownFields)
	if len(ids) == 0 {
		return out, nil
	}
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	// Only "?" placeholders are built dynamically; the ids go in as arguments.
	var q strings.Builder
	q.WriteString(`SELECT c.id, COALESCE(i.url, ''), src.name, i.stale_at,
		       COALESCE((SELECT json_extract(g.stats_json, '$.heading')
		                 FROM segments g
		                 WHERE g.batch_id = c.batch_id AND g.kind = 'doc'
		                 ORDER BY g.seq LIMIT 1), '')
		FROM cards c
		JOIN items i ON i.id = c.item_id
		JOIN sources src ON src.id = i.source_id
		WHERE src.kind = 'markdown' AND c.id IN (?`)
	q.WriteString(strings.Repeat(",?", len(ids)-1))
	q.WriteString(")")
	rows, err := s.db.QueryContext(ctx, q.String(), args...)
	if err != nil {
		return nil, fmt.Errorf("store: markdown fields: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var (
			id      int64
			f       MarkdownFields
			staleAt sql.NullString
		)
		if err := rows.Scan(&id, &f.Path, &f.SourceName, &staleAt, &f.Section); err != nil {
			return nil, fmt.Errorf("store: markdown fields: %w", err)
		}
		if staleAt.Valid {
			t, perr := time.Parse(time.RFC3339Nano, staleAt.String)
			if perr != nil {
				return nil, fmt.Errorf("store: parse stale_at %q: %w", staleAt.String, perr)
			}
			t = t.UTC()
			f.StaleAt = &t
		}
		out[id] = f
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: markdown fields: %w", err)
	}
	return out, nil
}
