package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"
)

// ExportSnapshot is a consistent read of everything the Obsidian export needs.
//
// All rows come from one read transaction.
//
// @created-by T002
// @spec FR-001
type ExportSnapshot struct {
	Cards    []ExportCard
	Entities []Entity // only entities with at least one card
	Projects []ExportProject
}

// ExportCard is one card with its project, entities, links and source.
//
// @created-by T002
type ExportCard struct {
	Card      Card
	ProjectID *int64 // nil when the card has no project
	EntityIDs []int64
	Links     []ExportLink
	Source    SourceRef
}

// ExportLink is one card link seen from one of its two cards.
//
// @created-by T002
// @modified-by T019
type ExportLink struct {
	OtherID     int64
	OtherUID    string // uid of the other card
	OtherOrigin string // origin (instance id) of the other card
	Relation    string
	Outgoing    bool // true when this card is the source of the link
	Manual      bool // true when the link origin is "manual"
}

// ExportOptions selects what ExportSnapshot reads.
//
// @created-by T019
// @spec FR-005
type ExportOptions struct {
	// OwnOnly keeps only the cards whose origin is the own instance id. Entities
	// and projects are then those of these cards.
	OwnOnly bool

	// Projects lists the project slugs of the selected cards. Empty: no limit.
	// A card that is not selected keeps its row, without entity IDs and links.
	//
	// @created-by T001
	Projects []string

	// ExcludeSources lists the source names whose cards are never selected.
	// The limit applies also when Projects is empty.
	//
	// @created-by T001
	ExcludeSources []string
}

// ExportProject is a project that has at least one card.
//
// @created-by T002
type ExportProject struct {
	ID        int64
	Slug      string
	Name      string
	Namespace string
}

// withExtra is a scanner that appends extra destinations to every Scan call.
// It lets scanCard read a card row that has more columns than cardColumns.
//
// @created-by T003
type withExtra struct {
	r     scanner
	extra []any
}

// Scan implements scanner.
//
// @created-by T003
func (w withExtra) Scan(dest ...any) error {
	return w.r.Scan(append(dest, w.extra...)...)
}

// ExportSnapshot reads all cards, their entities, links and sources in one
// read transaction. It works on a ReadOnly store. Cards are sorted by ID.
// Entity IDs of a card are sorted; links keep the order (other ID, relation, direction).
//
// opts is optional; the zero options (or none) read every card. With OwnOnly only
// the cards of the own instance (the id from WithInstance) are read, and Entities
// and Projects are those of these cards. Every link carries the uid and origin of
// the other card and the Manual flag.
//
// Projects and ExcludeSources do not remove cards, entities or projects. They
// select the cards that get EntityIDs and Links; a selected card keeps its links
// to cards that are not selected. When the selected cards are fewer than half of
// the rows of the cards table, only the entity and link rows of the selected
// cards are read; otherwise the full tables are read, which is faster then. The
// result is the same in both cases.
//
// @created-by T002
// @modified-by T003
// @modified-by T019
// @modified-by T026
// @modified-by T002
// @modified-by phase-1-review
// @spec FR-001
func (s *Store) ExportSnapshot(ctx context.Context, opts ...ExportOptions) (ExportSnapshot, error) {
	var opt ExportOptions
	if len(opts) > 0 {
		opt = opts[0]
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return ExportSnapshot{}, fmt.Errorf("store: export snapshot: begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	snap := ExportSnapshot{Cards: []ExportCard{}, Entities: []Entity{}, Projects: []ExportProject{}}
	if snap.Cards, err = exportCards(ctx, tx, s.instanceID, opt.OwnOnly); err != nil {
		return ExportSnapshot{}, err
	}
	if snap.Projects, err = exportProjects(ctx, tx, s.instanceID, opt.OwnOnly); err != nil {
		return ExportSnapshot{}, err
	}
	index := selectedCards(snap.Cards, snap.Projects, opt)

	var total int
	if err = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM cards`).Scan(&total); err != nil {
		return ExportSnapshot{}, fmt.Errorf("store: export snapshot: count cards: %w", err)
	}
	// An empty ids means no limit: the entity and link queries read the full tables.
	var ids string
	if useSelectedCardQueries(len(index), total) {
		if ids, err = cardIDsJSON(index); err != nil {
			return ExportSnapshot{}, err
		}
	}
	if err = exportCardEntities(ctx, tx, index, ids); err != nil {
		return ExportSnapshot{}, err
	}
	if err = exportCardLinks(ctx, tx, index, ids); err != nil {
		return ExportSnapshot{}, err
	}
	if snap.Entities, err = exportEntities(ctx, tx, s.instanceID, opt.OwnOnly); err != nil {
		return ExportSnapshot{}, err
	}
	return snap, nil
}

// useSelectedCardQueries reports whether the entity and link rows are read with
// the queries of the selected cards: only when the selected cards are fewer than
// half of the rows of the cards table. With more, the full-table queries are
// faster.
//
// @created-by phase-1-review
func useSelectedCardQueries(selected, total int) bool {
	return selected*2 < total
}

// selectedCards indexes by ID the cards that opt selects: the source name is not
// in ExcludeSources and, when Projects is not empty, the project slug is listed.
// A card without a project is then not selected. The rules are those of the
// export filter of brain sync.
//
// @created-by T002
func selectedCards(cards []ExportCard, projects []ExportProject, opt ExportOptions) map[int64]*ExportCard {
	allowed := make(map[int64]bool, len(projects))
	for _, p := range projects {
		if slices.Contains(opt.Projects, p.Slug) {
			allowed[p.ID] = true
		}
	}
	index := make(map[int64]*ExportCard, len(cards))
	for i := range cards {
		c := &cards[i]
		inProjects := len(opt.Projects) == 0 || (c.ProjectID != nil && allowed[*c.ProjectID])
		if inProjects && !slices.Contains(opt.ExcludeSources, c.Source.SourceName) {
			index[c.Card.ID] = c
		}
	}
	return index
}

// cardIDsJSON returns the IDs of the indexed cards as one JSON array, sorted.
// No card gives "[]".
//
// @created-by T002
func cardIDsJSON(index map[int64]*ExportCard) (string, error) {
	list := make([]int64, 0, len(index))
	for id := range index {
		list = append(list, id)
	}
	slices.Sort(list)
	b, err := json.Marshal(list)
	if err != nil {
		return "", fmt.Errorf("store: export card ids: %w", err)
	}
	return string(b), nil
}

// ownOriginArgs returns the two arguments of the origin condition on the cards
// table: the first is a flag (1 filters), the second is the own instance id.
// Without ownOnly the condition is always true; with it only the cards of ownID stay.
//
// @created-by T026
func ownOriginArgs(ownID string, ownOnly bool) []any {
	if ownOnly {
		return []any{1, ownID}
	}
	return []any{0, ownID}
}

// exportCards reads the cards with their source record, sorted by ID. With ownOnly
// it keeps only the cards whose origin is ownID. Only cards of a core source kind appear: cards
// of a module kind (derived cards, old `case` cards) are local data and never leave the machine,
// also when the module is not in the build.
//
// @created-by T003
// @modified-by T026
// @modified-by T071
func exportCards(ctx context.Context, tx *sql.Tx, ownID string, ownOnly bool) ([]ExportCard, error) {
	kinds, err := json.Marshal(SourceKinds())
	if err != nil {
		return nil, fmt.Errorf("store: export cards: %w", err)
	}
	args := append(ownOriginArgs(ownID, ownOnly), string(kinds))
	rows, err := tx.QueryContext(ctx,
		`SELECT c.*, src.name, i.kind, i.external_id, COALESCE(i.title, ''), COALESCE(i.url, '')
		 FROM (SELECT `+cardColumns+` FROM cards WHERE (? = 0 OR COALESCE(origin, '') = ?)) AS c
		 JOIN items i ON i.id = c.item_id
		 JOIN sources src ON src.id = i.source_id
		 WHERE src.kind IN (SELECT value FROM json_each(?))
		 ORDER BY c.id`, args...)
	if err != nil {
		return nil, fmt.Errorf("store: export cards: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []ExportCard{}
	for rows.Next() {
		var ec ExportCard
		extra := withExtra{r: rows, extra: []any{
			&ec.Source.SourceName, &ec.Source.RecordKind, &ec.Source.RecordID,
			&ec.Source.RecordTitle, &ec.Source.Location,
		}}
		if ec.Card, err = scanCard(extra); err != nil {
			return nil, fmt.Errorf("store: export cards: %w", err)
		}
		ec.ProjectID = ec.Card.ProjectID
		ec.EntityIDs = []int64{}
		ec.Links = []ExportLink{}
		out = append(out, ec)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: export cards: %w", err)
	}
	return out, nil
}

// exportCardEntities fills EntityIDs of the indexed cards, sorted ascending. ids
// is the JSON array of their IDs; empty reads the full table.
//
// @created-by T003
// @modified-by T002
func exportCardEntities(ctx context.Context, tx *sql.Tx, index map[int64]*ExportCard, ids string) error {
	query := `SELECT card_id, entity_id FROM card_entities ORDER BY card_id, entity_id`
	var args []any
	if ids != "" {
		query = `SELECT card_id, entity_id FROM card_entities
		         WHERE card_id IN (SELECT value FROM json_each(?))
		         ORDER BY card_id, entity_id`
		args = []any{ids}
	}
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("store: export card entities: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var cardID, entityID int64
		if err := rows.Scan(&cardID, &entityID); err != nil {
			return fmt.Errorf("store: export card entities: %w", err)
		}
		if c := index[cardID]; c != nil {
			c.EntityIDs = append(c.EntityIDs, entityID)
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("store: export card entities: %w", err)
	}
	return nil
}

// allCardLinksQuery reads every card link with the identity of both cards.
//
// @created-by T002
const allCardLinksQuery = `SELECT l.src_card_id, l.dst_card_id, l.relation, l.origin = 'manual',
        COALESCE(sc.uid, ''), COALESCE(sc.origin, ''), COALESCE(dc.uid, ''), COALESCE(dc.origin, '')
 FROM card_links l
 JOIN cards sc ON sc.id = l.src_card_id
 JOIN cards dc ON dc.id = l.dst_card_id`

// selectedCardLinksQuery reads the links that touch a card of the JSON array ?1,
// each link one time: first by source card (primary key), then by destination card
// (idx_card_links_dst) without the links of the first part. CROSS JOIN keeps
// card_links as the outer table, so SQLite does not scan the cards.
//
// @created-by T002
const selectedCardLinksQuery = `SELECT l.src_card_id, l.dst_card_id, l.relation, l.origin = 'manual',
        COALESCE(sc.uid, ''), COALESCE(sc.origin, ''), COALESCE(dc.uid, ''), COALESCE(dc.origin, '')
 FROM card_links l
 CROSS JOIN cards sc ON sc.id = l.src_card_id
 CROSS JOIN cards dc ON dc.id = l.dst_card_id
 WHERE l.src_card_id IN (SELECT value FROM json_each(?1))
 UNION ALL
 SELECT l.src_card_id, l.dst_card_id, l.relation, l.origin = 'manual',
        COALESCE(sc.uid, ''), COALESCE(sc.origin, ''), COALESCE(dc.uid, ''), COALESCE(dc.origin, '')
 FROM card_links l
 CROSS JOIN cards sc ON sc.id = l.src_card_id
 CROSS JOIN cards dc ON dc.id = l.dst_card_id
 WHERE l.dst_card_id IN (SELECT value FROM json_each(?1))
   AND l.src_card_id NOT IN (SELECT value FROM json_each(?1))`

// exportCardLinks fills Links of the indexed cards, with the uid and origin of the
// other card and the Manual flag. A link between two indexed cards fills both. ids
// is the JSON array of their IDs; empty reads all links.
//
// @created-by T003
// @modified-by T026
// @modified-by T002
func exportCardLinks(ctx context.Context, tx *sql.Tx, index map[int64]*ExportCard, ids string) error {
	query := allCardLinksQuery
	var args []any
	if ids != "" {
		query = selectedCardLinksQuery
		args = []any{ids}
	}
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("store: export card links: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var src, dst int64
		var relation, srcUID, srcOrigin, dstUID, dstOrigin string
		var manual bool
		if err := rows.Scan(&src, &dst, &relation, &manual, &srcUID, &srcOrigin, &dstUID, &dstOrigin); err != nil {
			return fmt.Errorf("store: export card links: %w", err)
		}
		if c := index[src]; c != nil {
			c.Links = append(c.Links, ExportLink{
				OtherID: dst, OtherUID: dstUID, OtherOrigin: dstOrigin,
				Relation: relation, Outgoing: true, Manual: manual,
			})
		}
		if c := index[dst]; c != nil {
			c.Links = append(c.Links, ExportLink{
				OtherID: src, OtherUID: srcUID, OtherOrigin: srcOrigin,
				Relation: relation, Outgoing: false, Manual: manual,
			})
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("store: export card links: %w", err)
	}
	for _, c := range index {
		slices.SortFunc(c.Links, func(a, b ExportLink) int {
			switch {
			case a.OtherID != b.OtherID:
				return cmpInt64(a.OtherID, b.OtherID)
			case a.Relation != b.Relation:
				if a.Relation < b.Relation {
					return -1
				}
				return 1
			case a.Outgoing != b.Outgoing:
				if a.Outgoing {
					return -1
				}
				return 1
			}
			return 0
		})
	}
	return nil
}

// cmpInt64 compares two int64 values.
//
// @created-by T003
func cmpInt64(a, b int64) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

// exportEntities reads the entities that have at least one card. With ownOnly
// only the cards whose origin is ownID count.
//
// @created-by T003
// @modified-by T026
func exportEntities(ctx context.Context, tx *sql.Tx, ownID string, ownOnly bool) ([]Entity, error) {
	rows, err := tx.QueryContext(ctx,
		`SELECT id, kind, name, display_name FROM entities
		 WHERE id IN (SELECT entity_id FROM card_entities
		              WHERE card_id IN (SELECT id FROM cards WHERE (? = 0 OR COALESCE(origin, '') = ?)))
		 ORDER BY id`, ownOriginArgs(ownID, ownOnly)...)
	if err != nil {
		return nil, fmt.Errorf("store: export entities: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []Entity{}
	for rows.Next() {
		var e Entity
		if err := rows.Scan(&e.ID, &e.Kind, &e.Name, &e.DisplayName); err != nil {
			return nil, fmt.Errorf("store: export entities: %w", err)
		}
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: export entities: %w", err)
	}
	return out, nil
}

// exportProjects reads the projects that have at least one card. With ownOnly
// only the cards whose origin is ownID count.
//
// @created-by T003
// @modified-by T026
func exportProjects(ctx context.Context, tx *sql.Tx, ownID string, ownOnly bool) ([]ExportProject, error) {
	rows, err := tx.QueryContext(ctx,
		`SELECT id, slug, name, namespace FROM projects
		 WHERE id IN (SELECT project_id FROM cards WHERE project_id IS NOT NULL
		              AND (? = 0 OR COALESCE(origin, '') = ?))
		 ORDER BY id`, ownOriginArgs(ownID, ownOnly)...)
	if err != nil {
		return nil, fmt.Errorf("store: export projects: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []ExportProject{}
	for rows.Next() {
		var p ExportProject
		if err := rows.Scan(&p.ID, &p.Slug, &p.Name, &p.Namespace); err != nil {
			return nil, fmt.Errorf("store: export projects: %w", err)
		}
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: export projects: %w", err)
	}
	return out, nil
}
