package store

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"
)

// ProjectSummaryRow is the read view behind get_project_summary.
//
// @created-by T011
// @spec FR-004
type ProjectSummaryRow struct {
	Project       Project
	FirstActivity time.Time
	LastActivity  time.Time
	Cards         int
	Technologies  []string       // top 10 tech entities by card count, ties by name
	Agreements    []ShortCardRow // pinned cards first, then the newest decision cards; max 7
	LatestWork    []ShortCardRow // newest cards of the last 30 days; max 7
	LastKnown     *ShortCardRow  // newest card when LatestWork is empty, else nil
}

const (
	summaryTechLimit  = 10
	summaryListLimit  = 7
	summaryLatestDays = 30
)

// ProjectBySlugFold finds a project by slug, ignoring case.
// It returns ErrNotFound when no project has the slug.
//
// @created-by T011
// @modified-by T016, T007, T008
// @spec FR-004
func (s *Store) ProjectBySlugFold(ctx context.Context, scope, slug string) (Project, error) {
	scope = readScope(scope)
	// With a scope, the project must have a card in that scope.
	p, err := scanProject(s.db.QueryRowContext(ctx,
		`SELECT `+projectColumns+` FROM projects
		 WHERE lower(slug) = lower(?)
		   AND (? = '' OR EXISTS (SELECT 1 FROM cards c WHERE c.project_id = projects.id AND c.scope = ?))
		 ORDER BY id LIMIT 1`, slug, scope, scope))
	if errors.Is(err, sql.ErrNoRows) {
		return Project{}, fmt.Errorf("%w: project %q", ErrNotFound, slug)
	}
	if err != nil {
		return Project{}, fmt.Errorf("store: project by slug %q: %w", slug, err)
	}
	return p, nil
}

// ProjectSummary builds the summary of one project in a namespace as of now.
// It returns ErrNotFound when the project does not exist in the namespace.
//
// @created-by T011
// @modified-by T016, T007, T008
// @spec FR-004
func (s *Store) ProjectSummary(ctx context.Context, ns, scope string, projectID int64, now time.Time) (ProjectSummaryRow, error) {
	scope = readScope(scope)
	p, err := scanProject(s.db.QueryRowContext(ctx,
		`SELECT `+projectColumns+` FROM projects WHERE id = ? AND namespace = ?
		 AND (? = '' OR EXISTS (SELECT 1 FROM cards c WHERE c.project_id = projects.id AND c.scope = ?))`,
		projectID, ns, scope, scope))
	if errors.Is(err, sql.ErrNoRows) {
		return ProjectSummaryRow{}, fmt.Errorf("%w: project %d", ErrNotFound, projectID)
	}
	if err != nil {
		return ProjectSummaryRow{}, fmt.Errorf("store: project %d summary: %w", projectID, err)
	}
	sum := ProjectSummaryRow{Project: p, Technologies: []string{}}

	var first, last sql.NullString
	if err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*), MIN(occurred_at), MAX(occurred_at)
		 FROM cards WHERE project_id = ? AND +namespace = ? AND (? = '' OR scope = ?)`,
		projectID, ns, scope, scope).
		Scan(&sum.Cards, &first, &last); err != nil {
		return ProjectSummaryRow{}, fmt.Errorf("store: project %d summary: %w", projectID, err)
	}
	if sum.Cards == 0 {
		sum.Agreements, sum.LatestWork = []ShortCardRow{}, []ShortCardRow{}
		return sum, nil
	}
	if sum.FirstActivity, err = parseSummaryTime(first.String); err != nil {
		return ProjectSummaryRow{}, err
	}
	if sum.LastActivity, err = parseSummaryTime(last.String); err != nil {
		return ProjectSummaryRow{}, err
	}

	if sum.Technologies, err = s.projectTechnologies(ctx, ns, scope, projectID); err != nil {
		return ProjectSummaryRow{}, err
	}

	rows, err := s.db.QueryContext(ctx,
		selectShortCards+`
		 WHERE c.project_id = ? AND +c.namespace = ? AND (c.pinned = 1 OR c.card_type = 'decision')
		   AND (? = '' OR c.scope = ?)
		 ORDER BY c.pinned DESC, c.occurred_at DESC, c.id DESC
		 LIMIT ?`, projectID, ns, scope, scope, summaryListLimit)
	if err != nil {
		return ProjectSummaryRow{}, fmt.Errorf("store: project %d agreements: %w", projectID, err)
	}
	if sum.Agreements, err = collectShortCards(rows); err != nil {
		return ProjectSummaryRow{}, fmt.Errorf("store: project %d agreements: %w", projectID, err)
	}

	since := now.AddDate(0, 0, -summaryLatestDays)
	rows, err = s.db.QueryContext(ctx,
		selectShortCards+`
		 WHERE c.project_id = ? AND +c.namespace = ? AND c.occurred_at >= ? AND c.occurred_at <= ?
		   AND (? = '' OR c.scope = ?)
		 ORDER BY c.occurred_at DESC, c.id DESC
		 LIMIT ?`, projectID, ns, formatTime(since), formatTime(now), scope, scope, summaryListLimit)
	if err != nil {
		return ProjectSummaryRow{}, fmt.Errorf("store: project %d latest work: %w", projectID, err)
	}
	if sum.LatestWork, err = collectShortCards(rows); err != nil {
		return ProjectSummaryRow{}, fmt.Errorf("store: project %d latest work: %w", projectID, err)
	}

	if len(sum.LatestWork) == 0 {
		rows, err = s.db.QueryContext(ctx,
			selectShortCards+`
			 WHERE c.project_id = ? AND +c.namespace = ? AND (? = '' OR c.scope = ?)
			 ORDER BY c.occurred_at DESC, c.id DESC
			 LIMIT 1`, projectID, ns, scope, scope)
		if err != nil {
			return ProjectSummaryRow{}, fmt.Errorf("store: project %d last known: %w", projectID, err)
		}
		newest, err := collectShortCards(rows)
		if err != nil {
			return ProjectSummaryRow{}, fmt.Errorf("store: project %d last known: %w", projectID, err)
		}
		if len(newest) > 0 {
			sum.LastKnown = &newest[0]
		}
	}
	return sum, nil
}

// projectTechnologies returns the top tech entity names by card count, ties by name.
//
// @created-by T016
// @spec FR-004
func (s *Store) projectTechnologies(ctx context.Context, ns, scope string, projectID int64) ([]string, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT e.name
		 FROM cards c
		 JOIN card_entities ce ON ce.card_id = c.id
		 JOIN entities e ON e.id = ce.entity_id AND e.kind = 'tech'
		 WHERE c.project_id = ? AND +c.namespace = ? AND (? = '' OR c.scope = ?)
		 GROUP BY e.id
		 ORDER BY COUNT(*) DESC, e.name
		 LIMIT ?`, projectID, ns, scope, scope, summaryTechLimit)
	if err != nil {
		return nil, fmt.Errorf("store: project %d technologies: %w", projectID, err)
	}
	defer func() { _ = rows.Close() }()
	out := []string{}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, fmt.Errorf("store: project %d technologies: %w", projectID, err)
		}
		out = append(out, name)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: project %d technologies: %w", projectID, err)
	}
	return out, nil
}

// parseSummaryTime parses a stored card time as UTC.
//
// @created-by T016
func parseSummaryTime(v string) (time.Time, error) {
	t, err := time.Parse(time.RFC3339Nano, v)
	if err != nil {
		return time.Time{}, fmt.Errorf("store: parse card time %q: %w", v, err)
	}
	return t.UTC(), nil
}

// DecisionRow is one decision of a project: a decision card or one decision atom of a card.
//
// @created-by T025
// @spec FR-022
type DecisionRow struct {
	ShortCardRow
	AtomIndex  int // position in atoms_json; -1 for a decision card
	Text       string
	Reason     string
	Rejected   []string
	SourceKind string
	Keywords   string
	Entities   []string
	AtomTexts  []string // texts of all atoms of the card, any type, in order
}

// Note: the project queries below write `+c.namespace = ?`. The unary plus keeps SQLite from
// choosing idx_cards_ns (every card is in one namespace, so it scans all cards) over
// idx_cards_project, which the planner did after migration 0005 widened the cards table.

// decisionFrom is the FROM part shared by both parts of the decision query.
//
// @created-by T025
const decisionFrom = `
		FROM cards c
		LEFT JOIN projects p ON p.id = c.project_id
		JOIN items i ON i.id = c.item_id
		JOIN sources s ON s.id = i.source_id`

// decisionSQL lists decision cards (one row each) and decision atoms of other cards.
// Cards with atoms_json that is not a JSON array give no atom rows.
//
// @created-by T025
const decisionSQL = `
	SELECT id, title, summary, card_type, slug, occurred_at, scope, kind, keywords, idx, text, atoms_json FROM (
		SELECT c.id AS id, c.title AS title, c.summary AS summary, c.card_type AS card_type,
		       COALESCE(p.slug, '') AS slug, c.occurred_at AS occurred_at, c.scope AS scope, s.kind AS kind,
		       c.keywords AS keywords, -1 AS idx, c.title AS text, c.atoms_json AS atoms_json` + decisionFrom + `
		WHERE c.project_id = ?1 AND +c.namespace = ?2 AND c.card_type = 'decision'
		  AND (?4 = '' OR c.scope = ?4)
		UNION ALL
		SELECT c.id, c.title, c.summary, c.card_type, COALESCE(p.slug, ''), c.occurred_at, c.scope, s.kind,
		       c.keywords, CAST(je.key AS INTEGER), COALESCE(CASE WHEN je.type = 'object' THEN json_extract(je.value, '$.text') END, ''), c.atoms_json` + decisionFrom + `,
		       json_each(CASE WHEN json_valid(c.atoms_json)
		                      THEN CASE WHEN json_type(c.atoms_json) = 'array' THEN c.atoms_json ELSE '[]' END
		                      ELSE '[]' END) je
		WHERE c.project_id = ?1 AND +c.namespace = ?2 AND c.card_type <> 'decision' AND (?4 = '' OR c.scope = ?4)
		  AND CASE WHEN je.type = 'object' THEN json_extract(je.value, '$.type') END = 'decision'
	)
	ORDER BY occurred_at DESC, id DESC, idx
	LIMIT ?3`

// DecisionRows returns the decision rows of a project, newest first, at most max rows.
// A decision card gives one row (AtomIndex -1, Text = title). A card of another type
// gives one row per decision atom. Reason is the first reason atom of the card;
// Rejected lists all rejected atoms of the card in order.
//
// @created-by T022
// @modified-by T025, T007, T008
// @spec FR-022
func (s *Store) DecisionRows(ctx context.Context, ns, scope string, projectID int64, max int) ([]DecisionRow, error) {
	rows, err := s.db.QueryContext(ctx, decisionSQL, projectID, ns, max, readScope(scope))
	if err != nil {
		return nil, fmt.Errorf("store: decision rows: %w", err)
	}
	defer func() { _ = rows.Close() }()

	out := []DecisionRow{}
	merged := map[int64]atomMerge{}
	for rows.Next() {
		var (
			r        DecisionRow
			occurred string
			atoms    string
		)
		if err := rows.Scan(&r.ID, &r.Title, &r.Summary, &r.Type, &r.Project, &occurred, &r.Scope,
			&r.SourceKind, &r.Keywords, &r.AtomIndex, &r.Text, &atoms); err != nil {
			return nil, fmt.Errorf("store: decision rows: %w", err)
		}
		if r.OccurredAt, err = parseSummaryTime(occurred); err != nil {
			return nil, err
		}
		m, ok := merged[r.ID]
		if !ok {
			m = mergeReasonRejected(atoms)
			merged[r.ID] = m
		}
		r.Reason = m.reason
		r.Rejected = slices.Clone(m.rejected)
		r.AtomTexts = slices.Clone(m.texts)
		r.Entities = []string{}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: decision rows: %w", err)
	}
	if len(out) == 0 {
		return out, nil
	}
	return out, s.fillDecisionEntities(ctx, out)
}

// atomMerge holds the reason and rejected texts of one card.
//
// @created-by T025
type atomMerge struct {
	reason   string
	rejected []string
	texts    []string
}

// mergeReasonRejected reads the first reason atom, all rejected atoms and all
// atom texts from atoms_json.
//
// @created-by T025
// @modified-by T027
func mergeReasonRejected(atomsJSON string) atomMerge {
	m := atomMerge{rejected: []string{}, texts: []string{}}
	var raw []json.RawMessage
	if json.Unmarshal([]byte(atomsJSON), &raw) != nil {
		return m
	}
	for _, el := range raw {
		// Non-object elements (strings, numbers, null) are skipped.
		var a struct {
			Type string `json:"type"`
			Text string `json:"text"`
		}
		if !bytes.HasPrefix(bytes.TrimSpace(el), []byte("{")) || json.Unmarshal(el, &a) != nil {
			continue
		}
		m.texts = append(m.texts, a.Text)
		switch a.Type {
		case "reason":
			if m.reason == "" {
				m.reason = a.Text
			}
		case "rejected":
			m.rejected = append(m.rejected, a.Text)
		}
	}
	return m
}

// fillDecisionEntities loads entity names of all rows in one query.
//
// @created-by T025
func (s *Store) fillDecisionEntities(ctx context.Context, out []DecisionRow) error {
	seen := map[int64]bool{}
	ids := []int64{}
	for _, r := range out {
		if !seen[r.ID] {
			seen[r.ID] = true
			ids = append(ids, r.ID)
		}
	}
	idsJSON, err := json.Marshal(ids)
	if err != nil {
		return fmt.Errorf("store: decision entities: %w", err)
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT ce.card_id, e.name
		 FROM card_entities ce JOIN entities e ON e.id = ce.entity_id
		 WHERE ce.card_id IN (SELECT value FROM json_each(?))
		 ORDER BY ce.card_id, e.name`, string(idsJSON))
	if err != nil {
		return fmt.Errorf("store: decision entities: %w", err)
	}
	defer func() { _ = rows.Close() }()
	names := map[int64][]string{}
	for rows.Next() {
		var id int64
		var name string
		if err := rows.Scan(&id, &name); err != nil {
			return fmt.Errorf("store: decision entities: %w", err)
		}
		names[id] = append(names[id], name)
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("store: decision entities: %w", err)
	}
	for i := range out {
		if n := names[out[i].ID]; n != nil {
			out[i].Entities = slices.Clone(n)
		}
	}
	return nil
}
