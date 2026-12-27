package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"
)

// QualityFilter narrows a quality report. Empty fields mean "no filter".
//
// @created-by T013
type QualityFilter struct {
	// Project is a project slug.
	Project string
	// Namespace is a card namespace.
	Namespace string
}

// QualityCardInput is one card as the quality build reads it.
//
// @created-by T013
type QualityCardInput struct {
	ID        int64
	Project   string // project slug; empty when the card has no project
	Namespace string
	Title     string
	Summary   string
	Atoms     int
	Pinned    bool
}

// QualityRow is the build result of one card.
//
// @created-by T013
type QualityRow struct {
	CardID     int64
	Thin       bool
	ThinReason string
	DupGroup   int64 // 0 means no group
	DupScore   int
}

// QualityBuildInfo describes one finished build.
//
// @created-by T013
type QualityBuildInfo struct {
	BuiltAt      time.Time
	CardsChecked int
	DurationMS   int64
}

// QualityCounts is the count block of one card origin.
//
// @created-by T013
type QualityCounts struct {
	Total    int
	Thin     int
	DupCards int
	Unused   int
	Wrong    int
}

// QualityWorstCard is one card of the worst list.
//
// @created-by T013
type QualityWorstCard struct {
	ID      int64
	Title   string
	Project string
	Type    string
	Date    time.Time
	Origin  string
	Reasons []string
	Useful  int
	Wrong   int
}

// QualityDupCard is one card of a duplicate group.
//
// @created-by T013
type QualityDupCard struct {
	ID         int64
	Title      string
	Project    string
	Type       string
	Date       time.Time
	Supersedes int64 // id of the card this one supersedes; 0 when none
}

// QualityDupGroup is a group of near-duplicate cards.
//
// @created-by T013
type QualityDupGroup struct {
	Group int64
	Score int
	Cards []QualityDupCard
}

// Report is the quality report. It maps 1:1 onto apiproto.QualityReport.
//
// @created-by T013
type Report struct {
	BuiltAt    *time.Time
	Status     string
	Filter     QualityFilter
	Total      int
	NotChecked int
	Thin       int
	DupGroups  int
	DupCards   int
	Unused     int
	Useful     int
	Wrong      int
	UnusedDays int
	ByOrigin   map[string]QualityCounts
	Worst      []QualityWorstCard
	Groups     []QualityDupGroup
}

// QualitySummary is the data of the status line.
//
// @created-by T013
type QualitySummary struct {
	BuiltAt *time.Time
	Status  string
	// ErrorClass is the class of the last failed build; empty after a good build.
	ErrorClass string
	ThinPct    int
	DupGroups  int
	Unused     int
	Wrong      int
}

// qualityJoins is the FROM clause shared by the report queries. It joins a card to its source,
// project, last quality row, usage row and feedback counts. Usage and counts join on cards.uid,
// so orphan rows are never counted.
//
// @created-by T017
const qualityJoins = ` FROM cards c
	JOIN items i ON i.id = c.item_id
	JOIN sources src ON src.id = i.source_id
	LEFT JOIN projects p ON p.id = c.project_id
	LEFT JOIN card_quality q ON q.card_id = c.id
	LEFT JOIN card_usage u ON u.card_uid = c.uid
	LEFT JOIN card_feedback_counts f ON f.card_uid = c.uid`

// SQL expressions of the report. qualityUnusedExpr holds one placeholder: the cutoff time text.
//
// @created-by T017
const (
	qualityOriginExpr = `CASE WHEN c.sync_hash IS NOT NULL THEN 'imported'
		WHEN src.kind IN ('manual', 'outcome') THEN 'own' ELSE 'llm' END`
	qualityUnusedExpr = `(c.occurred_at < ? AND (u.card_uid IS NULL OR u.returns + u.opens = 0))`
	qualityWrongExpr  = `(COALESCE(f.wrong, 0) > COALESCE(f.useful, 0))`
	qualityUsefulExpr = `(COALESCE(f.useful, 0) > COALESCE(f.wrong, 0))`
	qualityThinExpr   = `(COALESCE(q.thin, 0) = 1)`
)

// Defaults of the report settings.
//
// @created-by T017
const (
	defaultUnusedDays = 30
	defaultWorstLimit = 20
)

// qualityWhere builds the WHERE clause and arguments of a filter. Only fixed SQL is built;
// the values go in as arguments.
//
// @created-by T017
func qualityWhere(f QualityFilter) (string, []any) {
	var conds []string
	var args []any
	if f.Project != "" {
		conds = append(conds, "p.slug = ?")
		args = append(args, f.Project)
	}
	if f.Namespace != "" {
		conds = append(conds, "c.namespace = ?")
		args = append(args, f.Namespace)
	}
	if len(conds) == 0 {
		return "", nil
	}
	return " WHERE " + strings.Join(conds, " AND "), args
}

// andWhere appends one condition to a WHERE clause that may be empty.
//
// @created-by T017
func andWhere(where, cond string) string {
	if where == "" {
		return " WHERE " + cond
	}
	return where + " AND " + cond
}

// qualitySQL joins fixed SQL parts into one query. The parts are constants and where clauses
// built by qualityWhere; no value is ever part of the text.
//
// @created-by T017
func qualitySQL(parts ...string) string {
	return strings.Join(parts, "")
}

// unusedCutoff returns the occurred_at text before which a card without usage counts as unused.
//
// @created-by T017
func unusedCutoff(days int) string {
	return formatTime(time.Now().Add(-time.Duration(days) * 24 * time.Hour))
}

// QualityInput returns up to limit cards with id greater than afterID, ordered by id.
// A caller pages by passing the last id of the previous page.
//
// @created-by T013
// @modified-by T017
// @spec FR-001
func (s *Store) QualityInput(ctx context.Context, afterID int64, limit int) ([]QualityCardInput, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT c.id, COALESCE(p.slug, ''), c.namespace, c.title, c.summary,
			CASE WHEN json_valid(c.atoms_json) THEN COALESCE(json_array_length(c.atoms_json), 0) ELSE 0 END,
			c.pinned
		 FROM cards c LEFT JOIN projects p ON p.id = c.project_id
		 WHERE c.id > ? ORDER BY c.id LIMIT ?`, afterID, limit)
	if err != nil {
		return nil, fmt.Errorf("store: quality input: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []QualityCardInput
	for rows.Next() {
		var in QualityCardInput
		var pinned int
		if err := rows.Scan(&in.ID, &in.Project, &in.Namespace, &in.Title, &in.Summary, &in.Atoms, &pinned); err != nil {
			return nil, fmt.Errorf("store: scan quality input: %w", err)
		}
		in.Pinned = pinned != 0
		out = append(out, in)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: quality input rows: %w", err)
	}
	return out, nil
}

// SaveQuality replaces all card_quality rows, deletes orphan feedback and usage rows and
// updates quality_state in one transaction.
//
// @created-by T013
// @modified-by T017
// @spec FR-001, FR-029
func (s *Store) SaveQuality(ctx context.Context, rows []QualityRow, info QualityBuildInfo) error {
	if s.mode == ReadOnly {
		return ErrReadOnly
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: begin save quality: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx, `DELETE FROM card_quality`); err != nil {
		return fmt.Errorf("store: clear card_quality: %w", err)
	}
	// A card deleted after QualityInput (batch re-process, tombstone import) is skipped, so
	// one vanished card does not fail the whole build.
	stmt, err := tx.PrepareContext(ctx,
		`INSERT INTO card_quality(card_id, thin, thin_reason, dup_group, dup_score)
		 SELECT ?, ?, ?, ?, ? WHERE EXISTS (SELECT 1 FROM cards WHERE id = ?)`)
	if err != nil {
		return fmt.Errorf("store: prepare card_quality insert: %w", err)
	}
	defer func() { _ = stmt.Close() }()
	for _, r := range rows {
		var group, score any
		if r.DupGroup != 0 {
			group, score = r.DupGroup, r.DupScore
		}
		if _, err := stmt.ExecContext(ctx, r.CardID, boolToInt(r.Thin), r.ThinReason, group, score, r.CardID); err != nil {
			return fmt.Errorf("store: insert card_quality for card %d: %w", r.CardID, err)
		}
	}
	for _, q := range []string{
		`DELETE FROM card_feedback WHERE NOT EXISTS (SELECT 1 FROM cards c WHERE c.uid = card_feedback.card_uid)`,
		`DELETE FROM card_feedback_counts WHERE NOT EXISTS (SELECT 1 FROM cards c WHERE c.uid = card_feedback_counts.card_uid)`,
		`DELETE FROM card_usage WHERE NOT EXISTS (SELECT 1 FROM cards c WHERE c.uid = card_usage.card_uid)`,
	} {
		if _, err := tx.ExecContext(ctx, q); err != nil {
			return fmt.Errorf("store: delete orphan rows: %w", err)
		}
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE quality_state SET built_at = ?, cards_checked = ?, duration_ms = ?,
			status = 'ok', error_class = '' WHERE id = 1`,
		formatTime(info.BuiltAt), info.CardsChecked, info.DurationMS); err != nil {
		return fmt.Errorf("store: update quality_state: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: commit save quality: %w", err)
	}
	return nil
}

// SaveQualityFailure keeps the old card_quality rows and marks quality_state as failed with
// the error class.
//
// @created-by T013
// @modified-by T017
// @spec FR-001
func (s *Store) SaveQualityFailure(ctx context.Context, errClass string) error {
	if s.mode == ReadOnly {
		return ErrReadOnly
	}
	if _, err := s.db.ExecContext(ctx,
		`UPDATE quality_state SET status = 'failed', error_class = ? WHERE id = 1`, errClass); err != nil {
		return fmt.Errorf("store: save quality failure: %w", err)
	}
	return nil
}

// qualityState reads the status and build time of the last build.
//
// @created-by T017
func (s *Store) qualityState(ctx context.Context) (string, *time.Time, string, error) {
	var status, errClass string
	var built sql.NullString
	err := s.db.QueryRowContext(ctx, `SELECT status, built_at, error_class FROM quality_state WHERE id = 1`).
		Scan(&status, &built, &errClass)
	if errors.Is(err, sql.ErrNoRows) {
		return "never", nil, "", nil
	}
	if err != nil {
		return "", nil, "", fmt.Errorf("store: read quality_state: %w", err)
	}
	at, err := parseOptTime(built)
	if err != nil {
		return "", nil, "", err
	}
	return status, at, errClass, nil
}

// qualityTotals holds the counts of the cards of one filter.
//
// @created-by T017
type qualityTotals struct {
	byOrigin   map[string]QualityCounts
	notChecked int
	useful     int
	dupGroups  int
}

// qualityCountsSQL counts the cards per origin. Without a filter it reads the columns of a card
// from idx_cards_counts only. A new card column here needs a place in that index.
func qualityCountsSQL(where string) string {
	return qualitySQL(`SELECT `, qualityOriginExpr, ` AS org, COUNT(*),
			COALESCE(SUM(q.card_id IS NULL), 0), COALESCE(SUM(`, qualityThinExpr, `), 0),
			COALESCE(SUM(q.dup_group IS NOT NULL), 0), COALESCE(SUM(`, qualityUnusedExpr, `), 0),
			COALESCE(SUM(`, qualityWrongExpr, `), 0), COALESCE(SUM(`, qualityUsefulExpr, `), 0)`,
		qualityJoins, where, ` GROUP BY org`)
}

// qualityGroupsSQL counts the groups of duplicate cards.
func qualityGroupsSQL(where string) string {
	return qualitySQL(`SELECT COUNT(DISTINCT q.dup_group)`, qualityJoins, where)
}

// qualityAggregate counts the cards of a filter, grouped by origin, with two aggregate queries.
//
// @created-by T017
func (s *Store) qualityAggregate(ctx context.Context, f QualityFilter, cutoff string) (qualityTotals, error) {
	where, fargs := qualityWhere(f)
	t := qualityTotals{byOrigin: map[string]QualityCounts{}}
	args := append([]any{cutoff}, fargs...)
	rows, err := s.db.QueryContext(ctx, qualityCountsSQL(where), args...)
	if err != nil {
		return t, fmt.Errorf("store: quality counts: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var origin string
		var c QualityCounts
		var notChecked, useful int
		if err := rows.Scan(&origin, &c.Total, &notChecked, &c.Thin, &c.DupCards, &c.Unused, &c.Wrong, &useful); err != nil {
			return t, fmt.Errorf("store: scan quality counts: %w", err)
		}
		t.byOrigin[origin] = c
		t.notChecked += notChecked
		t.useful += useful
	}
	if err := rows.Err(); err != nil {
		return t, fmt.Errorf("store: quality counts rows: %w", err)
	}
	if err := s.db.QueryRowContext(ctx, qualityGroupsSQL(where), fargs...).Scan(&t.dupGroups); err != nil {
		return t, fmt.Errorf("store: quality dup groups: %w", err)
	}
	return t, nil
}

// QualityReport builds the quality report for the filter. A card without a card_quality row
// counts as not checked. An unknown project gives zero counts.
//
// @created-by T013
// @modified-by T017
// @spec FR-008
func (s *Store) QualityReport(ctx context.Context, filter QualityFilter) (Report, error) {
	days := s.SettingInt(ctx, "quality.unused_days", defaultUnusedDays, 1, 3650)
	limit := s.SettingInt(ctx, "quality.worst_limit", defaultWorstLimit, 1, 200)
	cutoff := unusedCutoff(days)

	status, built, _, err := s.qualityState(ctx)
	if err != nil {
		return Report{}, err
	}
	agg, err := s.qualityAggregate(ctx, filter, cutoff)
	if err != nil {
		return Report{}, err
	}
	r := Report{
		BuiltAt: built, Status: status, Filter: filter, UnusedDays: days,
		NotChecked: agg.notChecked, Useful: agg.useful, DupGroups: agg.dupGroups,
		ByOrigin: map[string]QualityCounts{"llm": {}, "own": {}, "imported": {}},
	}
	for origin, c := range agg.byOrigin {
		r.ByOrigin[origin] = c
		r.Total += c.Total
		r.Thin += c.Thin
		r.DupCards += c.DupCards
		r.Unused += c.Unused
		r.Wrong += c.Wrong
	}
	if r.Total == 0 {
		return r, nil
	}
	if r.Worst, err = s.qualityWorst(ctx, filter, cutoff, limit); err != nil {
		return Report{}, err
	}
	if r.Groups, err = s.qualityGroups(ctx, filter); err != nil {
		return Report{}, err
	}
	return r, nil
}

// qualityWorst returns the worst cards: wrong first, then thin, then unused, newest first.
//
// @created-by T017
func (s *Store) qualityWorst(ctx context.Context, f QualityFilter, cutoff string, limit int) ([]QualityWorstCard, error) {
	where, fargs := qualityWhere(f)
	where = andWhere(where, `(`+qualityWrongExpr+` OR `+qualityThinExpr+` OR `+qualityUnusedExpr+`)`)
	// Placeholder order: unused in the select list, the filter, unused in the condition, limit.
	args := append([]any{cutoff}, fargs...)
	args = append(args, cutoff, limit)
	query := qualitySQL(`SELECT c.id, c.title, COALESCE(p.slug, ''), c.card_type, c.occurred_at, `, qualityOriginExpr, `,
			`, qualityWrongExpr, `, `, qualityThinExpr, `, `, qualityUnusedExpr, `,
			COALESCE(f.useful, 0), COALESCE(f.wrong, 0)`, qualityJoins, where,
		` ORDER BY CASE WHEN `, qualityWrongExpr, ` THEN 0 WHEN `, qualityThinExpr, ` THEN 1 ELSE 2 END,
			c.occurred_at DESC, c.id DESC LIMIT ?`)
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("store: quality worst: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []QualityWorstCard
	for rows.Next() {
		var w QualityWorstCard
		var date string
		var wrong, thin, unused bool
		if err := rows.Scan(&w.ID, &w.Title, &w.Project, &w.Type, &date, &w.Origin,
			&wrong, &thin, &unused, &w.Useful, &w.Wrong); err != nil {
			return nil, fmt.Errorf("store: scan quality worst: %w", err)
		}
		if w.Date, err = time.Parse(time.RFC3339Nano, date); err != nil {
			return nil, fmt.Errorf("store: parse time %q: %w", date, err)
		}
		w.Date = w.Date.UTC()
		if wrong {
			w.Reasons = append(w.Reasons, "wrong")
		}
		if thin {
			w.Reasons = append(w.Reasons, "thin")
		}
		if unused {
			w.Reasons = append(w.Reasons, "unused")
		}
		out = append(out, w)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: quality worst rows: %w", err)
	}
	return out, nil
}

// qualityGroups returns the duplicate groups with their cards, ordered by group id and card id.
//
// @created-by T017
func (s *Store) qualityGroups(ctx context.Context, f QualityFilter) ([]QualityDupGroup, error) {
	where, fargs := qualityWhere(f)
	where = andWhere(where, "q.dup_group IS NOT NULL")
	query := qualitySQL(`SELECT q.dup_group, COALESCE(q.dup_score, 0), c.id, c.title, COALESCE(p.slug, ''), c.card_type, c.occurred_at,
			COALESCE((SELECT MIN(l.dst_card_id) FROM card_links l
				JOIN card_quality q2 ON q2.card_id = l.dst_card_id
				WHERE l.src_card_id = c.id AND l.relation = 'supersedes'
					AND l.dst_card_id <> c.id AND q2.dup_group = q.dup_group), 0)`,
		qualityJoins, where, ` ORDER BY q.dup_group, c.id`)
	rows, err := s.db.QueryContext(ctx, query, fargs...)
	if err != nil {
		return nil, fmt.Errorf("store: quality groups: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []QualityDupGroup
	for rows.Next() {
		var group int64
		var score int
		var c QualityDupCard
		var date string
		if err := rows.Scan(&group, &score, &c.ID, &c.Title, &c.Project, &c.Type, &date, &c.Supersedes); err != nil {
			return nil, fmt.Errorf("store: scan quality groups: %w", err)
		}
		if c.Date, err = time.Parse(time.RFC3339Nano, date); err != nil {
			return nil, fmt.Errorf("store: parse time %q: %w", date, err)
		}
		c.Date = c.Date.UTC()
		if n := len(out); n == 0 || out[n-1].Group != group {
			out = append(out, QualityDupGroup{Group: group, Score: score})
		}
		out[len(out)-1].Cards = append(out[len(out)-1].Cards, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: quality groups rows: %w", err)
	}
	return out, nil
}

// QualitySummary returns the status line data for all cards.
//
// @created-by T013
// @modified-by T017
// @spec FR-008
func (s *Store) QualitySummary(ctx context.Context) (QualitySummary, error) {
	days := s.SettingInt(ctx, "quality.unused_days", defaultUnusedDays, 1, 3650)
	status, built, errClass, err := s.qualityState(ctx)
	if err != nil {
		return QualitySummary{}, err
	}
	agg, err := s.qualityAggregate(ctx, QualityFilter{}, unusedCutoff(days))
	if err != nil {
		return QualitySummary{}, err
	}
	sum := QualitySummary{BuiltAt: built, Status: status, ErrorClass: errClass, DupGroups: agg.dupGroups}
	var total, thin int
	for _, c := range agg.byOrigin {
		total += c.Total
		thin += c.Thin
		sum.Unused += c.Unused
		sum.Wrong += c.Wrong
	}
	if total > 0 {
		sum.ThinPct = int(math.Round(float64(thin) * 100 / float64(total)))
	}
	return sum, nil
}
