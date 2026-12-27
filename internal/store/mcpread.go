package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// ShortCardRow is a card with its project slug, for list answers.
//
// @created-by T004
// @spec FR-001
type ShortCardRow struct {
	ID         int64
	Title      string
	Summary    string
	Type       string
	Project    string // slug, "" when none
	OccurredAt time.Time
	// Scope is the scope of the card: "personal" or "team".
	//
	// @created-by T009
	Scope string
}

// SourceRef points to the record a card came from.
//
// @created-by T004
type SourceRef struct {
	SourceName  string
	RecordKind  string
	RecordID    string // items.external_id
	RecordTitle string
	Location    string // items.url
}

// CardDetail is one card with everything get_card shows.
//
// @created-by T004
type CardDetail struct {
	Card     Card
	Project  string
	Scope    string         // scope of the card: personal | team
	Entities []Entity       // kind + display name
	Related  []ShortCardRow // up to relatedLimit, both link directions, weight desc, date desc
	Source   SourceRef
	Origin   CardOrigin // instance that owns the card (FR-017)
	// Frontmatter is the frontmatter object of the item of a markdown card, as stored in
	// items.meta_json (already masked by the collector). It is nil for any other card.
	//
	// @created-by T035
	// @spec FR-022
	Frontmatter map[string]any
}

// CardOrigin names the instance that owns a card. Own is true for a card of this
// instance. Name comes from sync_instances and is empty when unknown.
//
// @created-by T039
// @spec FR-017
type CardOrigin struct {
	ID   string
	Name string
	Own  bool
}

// ActiveProject is one row of the about_me project summary.
//
// @created-by T004
type ActiveProject struct {
	Slug, Name string
	Cards      int
	LastAt     time.Time
	Latest     []ShortCardRow // up to latestN, newest first
}

// shortCardColumns selects a ShortCardRow; the project slug comes from a LEFT JOIN on p.
//
// @created-by T005
const shortCardColumns = `c.id, c.title, c.summary, c.card_type, COALESCE(p.slug, ''), c.occurred_at, c.scope`

// selectShortCards is the SELECT and FROM part shared by the short card queries.
//
// @created-by T005
const selectShortCards = `SELECT ` + shortCardColumns + `
		 FROM cards c LEFT JOIN projects p ON p.id = c.project_id`

// scanShortCard reads one row selected with shortCardColumns.
//
// @created-by T005
func scanShortCard(r scanner) (ShortCardRow, error) {
	var (
		row      ShortCardRow
		occurred string
	)
	if err := r.Scan(&row.ID, &row.Title, &row.Summary, &row.Type, &row.Project, &occurred, &row.Scope); err != nil {
		return ShortCardRow{}, err
	}
	t, err := time.Parse(time.RFC3339Nano, occurred)
	if err != nil {
		return ShortCardRow{}, fmt.Errorf("store: parse card time %q: %w", occurred, err)
	}
	row.OccurredAt = t.UTC()
	return row, nil
}

// collectShortCards reads all rows selected with shortCardColumns and closes rows.
//
// @created-by T005
func collectShortCards(rows *sql.Rows) ([]ShortCardRow, error) {
	defer func() { _ = rows.Close() }()
	out := []ShortCardRow{}
	for rows.Next() {
		row, err := scanShortCard(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// readScope normalizes a scope argument for the SQL scope filter: "all" reads both
// scopes, like an empty scope.
//
// @created-by T008
func readScope(scope string) string {
	if scope == "all" {
		return ""
	}
	return scope
}

// RecentCards returns cards of the namespace with occurred_at >= since, newest first.
// projectSlug "" means all projects. An unknown slug gives an empty list.
//
// @created-by T004
// @modified-by T005, T007, T008
func (s *Store) RecentCards(ctx context.Context, ns, scope, projectSlug string, since time.Time, limit int) ([]ShortCardRow, error) {
	scope = readScope(scope)
	rows, err := s.db.QueryContext(ctx,
		`SELECT `+shortCardColumns+`
		 FROM cards c LEFT JOIN projects p ON p.id = c.project_id
		 WHERE c.namespace = ? AND c.occurred_at >= ? AND (? = '' OR p.slug = ?)
		   AND (? = '' OR c.scope = ?)
		 ORDER BY c.occurred_at DESC, c.id DESC
		 LIMIT ?`,
		ns, formatTime(since), projectSlug, projectSlug, scope, scope, limit)
	if err != nil {
		return nil, fmt.Errorf("store: recent cards: %w", err)
	}
	out, err := collectShortCards(rows)
	if err != nil {
		return nil, fmt.Errorf("store: recent cards: %w", err)
	}
	return out, nil
}

// ShortCardsByID returns the cards in the order of ids; missing ids are skipped.
//
// @created-by T004
// @modified-by T005, T007, T008
func (s *Store) ShortCardsByID(ctx context.Context, scope string, ids []int64) ([]ShortCardRow, error) {
	scope = readScope(scope)
	if len(ids) == 0 {
		return []ShortCardRow{}, nil
	}
	args := make([]any, 0, len(ids)+2)
	for _, id := range ids {
		args = append(args, id)
	}
	args = append(args, scope, scope)
	// Only placeholders are built dynamically; the ids go in as arguments.
	var q strings.Builder
	q.WriteString(selectShortCards)
	q.WriteString(" WHERE c.id IN (?")
	q.WriteString(strings.Repeat(",?", len(ids)-1))
	q.WriteString(") AND (? = '' OR c.scope = ?)")
	rows, err := s.db.QueryContext(ctx, q.String(), args...)
	if err != nil {
		return nil, fmt.Errorf("store: short cards by id: %w", err)
	}
	found, err := collectShortCards(rows)
	if err != nil {
		return nil, fmt.Errorf("store: short cards by id: %w", err)
	}
	byID := make(map[int64]ShortCardRow, len(found))
	for _, r := range found {
		byID[r.ID] = r
	}
	out := make([]ShortCardRow, 0, len(found))
	for _, id := range ids {
		if r, ok := byID[id]; ok {
			out = append(out, r)
		}
	}
	return out, nil
}

// CardDetail returns ErrNotFound for an unknown id.
//
// @created-by T004
// @modified-by T005, T007, T038, T008
func (s *Store) CardDetail(ctx context.Context, scope string, id int64, relatedLimit int) (CardDetail, error) {
	scope = readScope(scope)
	// A card outside the scope gives the same error as a missing card.
	var inScope int
	if err := s.db.QueryRowContext(ctx,
		`SELECT 1 FROM cards WHERE id = ? AND (? = '' OR scope = ?)`, id, scope, scope).Scan(&inScope); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return CardDetail{}, fmt.Errorf("%w: card %d", ErrNotFound, id)
		}
		return CardDetail{}, fmt.Errorf("store: card %d scope: %w", id, err)
	}
	card, err := s.GetCard(ctx, id)
	if err != nil {
		return CardDetail{}, err
	}
	d := CardDetail{Card: card, Entities: []Entity{}}
	if d.Origin, err = s.cardOrigin(ctx, id); err != nil {
		return CardDetail{}, err
	}

	// Project slug and the source record in one query.
	var title, url sql.NullString
	var meta string
	err = s.db.QueryRowContext(ctx,
		`SELECT COALESCE(p.slug, ''), c.scope, src.name, i.kind, i.external_id, i.title, i.url, COALESCE(i.meta_json, '')
		 FROM cards c
		 JOIN items i ON i.id = c.item_id
		 JOIN sources src ON src.id = i.source_id
		 LEFT JOIN projects p ON p.id = c.project_id
		 WHERE c.id = ?`, id).
		Scan(&d.Project, &d.Scope, &d.Source.SourceName, &d.Source.RecordKind, &d.Source.RecordID, &title, &url, &meta)
	if err != nil {
		return CardDetail{}, fmt.Errorf("store: card %d detail: %w", id, err)
	}
	d.Source.RecordTitle, d.Source.Location = title.String, url.String
	if d.Source.RecordKind == itemKindFile {
		d.Frontmatter = frontmatterOf(meta)
	}

	if d.Entities, err = s.cardEntities(ctx, id); err != nil {
		return CardDetail{}, err
	}

	// Links in both directions; a card linked twice keeps its best weight.
	rrows, err := s.db.QueryContext(ctx,
		`SELECT `+shortCardColumns+`
		 FROM (SELECT other, MAX(weight) AS weight FROM (
		           SELECT dst_card_id AS other, weight FROM card_links WHERE src_card_id = ?1
		           UNION ALL
		           SELECT src_card_id AS other, weight FROM card_links WHERE dst_card_id = ?1)
		       WHERE other <> ?1 GROUP BY other) l
		 JOIN cards c ON c.id = l.other
		 LEFT JOIN projects p ON p.id = c.project_id
		 WHERE (?3 = '' OR c.scope = ?3)
		 ORDER BY l.weight DESC, c.occurred_at DESC, c.id DESC
		 LIMIT ?2`, id, relatedLimit, scope)
	if err != nil {
		return CardDetail{}, fmt.Errorf("store: card %d related: %w", id, err)
	}
	if d.Related, err = collectShortCards(rrows); err != nil {
		return CardDetail{}, fmt.Errorf("store: card %d related: %w", id, err)
	}
	return d, nil
}

// cardOrigin returns the instance that owns the card. The name comes from a LEFT JOIN
// on sync_instances: it is empty for an own card (the own instance is not listed
// there) and for an unknown instance. A card without an origin counts as own.
//
// @created-by T044
// @spec FR-017
func (s *Store) cardOrigin(ctx context.Context, id int64) (CardOrigin, error) {
	var o CardOrigin
	err := s.db.QueryRowContext(ctx,
		`SELECT COALESCE(c.origin, ''), COALESCE(si.name, '')
		 FROM cards c LEFT JOIN sync_instances si ON si.id = c.origin
		 WHERE c.id = ?`, id).Scan(&o.ID, &o.Name)
	if errors.Is(err, sql.ErrNoRows) {
		return CardOrigin{}, ErrNotFound
	}
	if err != nil {
		return CardOrigin{}, fmt.Errorf("store: card %d origin: %w", id, err)
	}
	o.Own = o.ID == "" || o.ID == s.instanceID
	return o, nil
}

// cardEntities returns the entities linked to a card, ordered by kind and name.
//
// @created-by T005
func (s *Store) cardEntities(ctx context.Context, id int64) ([]Entity, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT e.id, e.kind, e.name, e.display_name
		 FROM card_entities ce JOIN entities e ON e.id = ce.entity_id
		 WHERE ce.card_id = ? ORDER BY e.kind, e.name`, id)
	if err != nil {
		return nil, fmt.Errorf("store: card %d entities: %w", id, err)
	}
	defer func() { _ = rows.Close() }()
	out := []Entity{}
	for rows.Next() {
		var e Entity
		if err := rows.Scan(&e.ID, &e.Kind, &e.Name, &e.DisplayName); err != nil {
			return nil, fmt.Errorf("store: card %d entities: %w", id, err)
		}
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: card %d entities: %w", id, err)
	}
	return out, nil
}

// ActiveProjects returns projects with cards of the namespace since `since`,
// newest LastAt first, at most maxProjects, each with up to latestN newest cards.
//
// @created-by T004
// @modified-by T005, T007, T008
func (s *Store) ActiveProjects(ctx context.Context, ns, scope string, since time.Time, maxProjects, latestN int) ([]ActiveProject, error) {
	scope = readScope(scope)
	rows, err := s.db.QueryContext(ctx,
		`WITH w AS (
		     SELECT c.id, c.title, c.summary, c.card_type, c.occurred_at, c.scope, c.project_id,
		            ROW_NUMBER() OVER (PARTITION BY c.project_id ORDER BY c.occurred_at DESC, c.id DESC) AS rn,
		            COUNT(*) OVER (PARTITION BY c.project_id) AS cnt
		     FROM cards c
		     WHERE c.namespace = ? AND c.occurred_at >= ? AND c.project_id IS NOT NULL
		       AND (? = '' OR c.scope = ?)),
		 top AS (
		     SELECT project_id FROM w WHERE rn = 1
		     ORDER BY occurred_at DESC, project_id LIMIT ?)
		 SELECT p.slug, p.name, w.cnt, w.id, w.title, w.summary, w.card_type, w.occurred_at, w.scope,
		        FIRST_VALUE(w.occurred_at) OVER (PARTITION BY w.project_id ORDER BY w.rn) AS last_at
		 FROM w JOIN top ON top.project_id = w.project_id
		 JOIN projects p ON p.id = w.project_id
		 WHERE w.rn <= ?
		 ORDER BY last_at DESC, w.project_id, w.rn`,
		ns, formatTime(since), scope, scope, maxProjects, latestN)
	if err != nil {
		return nil, fmt.Errorf("store: active projects: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []ActiveProject{}
	for rows.Next() {
		var (
			ap               ActiveProject
			card             ShortCardRow
			occurred, lastAt string
		)
		if err := rows.Scan(&ap.Slug, &ap.Name, &ap.Cards, &card.ID, &card.Title,
			&card.Summary, &card.Type, &occurred, &card.Scope, &lastAt); err != nil {
			return nil, fmt.Errorf("store: active projects: %w", err)
		}
		card.Project = ap.Slug
		t, err := time.Parse(time.RFC3339Nano, occurred)
		if err != nil {
			return nil, fmt.Errorf("store: parse card time %q: %w", occurred, err)
		}
		card.OccurredAt = t.UTC()
		if n := len(out); n > 0 && out[n-1].Slug == ap.Slug {
			out[n-1].Latest = append(out[n-1].Latest, card)
			continue
		}
		last, err := time.Parse(time.RFC3339Nano, lastAt)
		if err != nil {
			return nil, fmt.Errorf("store: parse card time %q: %w", lastAt, err)
		}
		ap.LastAt = last.UTC()
		ap.Latest = []ShortCardRow{card}
		out = append(out, ap)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: active projects: %w", err)
	}
	return out, nil
}
