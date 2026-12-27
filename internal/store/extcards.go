package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"unicode/utf8"
)

// Limits of ExtCardPage (contracts/extension-api.md section 4).
const (
	extCardPageMin = 1
	extCardPageMax = 500
)

// extSegmentTextLimit is the most bytes of segment text that a module card holds. extCardColumns
// holds the same number (65536) in SQL. The cut falls on a UTF-8 rune border.
//
// @created-by T013
const extSegmentTextLimit = 64 * 1024

// extEntitiesQuery reads the entity names of a list of cards. The card ids come as a JSON array,
// so the query stays constant (gosec G202).
//
// @created-by T013
const extEntitiesQuery = `SELECT ce.card_id, e.kind, e.name
FROM card_entities ce
JOIN entities e ON e.id = ce.entity_id
WHERE ce.card_id IN (SELECT value FROM json_each(?))
ORDER BY ce.card_id, e.kind, e.name`

// extCardColumns is the column list and the joins that every module card query shares.
// The columns are the columns of routerCardsQuery plus the item id. Segment text is cut in SQL at
// the byte limit, so a huge segment never leaves the database.
//
// @created-by T013
const extCardColumns = `SELECT c.id, c.item_id, COALESCE(c.segment_id, 0), s.kind, COALESCE(i.url, ''),
       COALESCE(i.title, ''), c.card_type, COALESCE(p.slug, ''), c.scope, c.title, c.summary,
       c.keywords, c.atoms_text,
       COALESCE(substr(CAST(g.text AS BLOB), 1, 65536), x''),
       COALESCE(g.started_at, ''), c.occurred_at, c.updated_at, c.created_at
FROM cards c
JOIN items i ON i.id = c.item_id
JOIN sources s ON s.id = i.source_id
LEFT JOIN projects p ON p.id = c.project_id
LEFT JOIN segments g ON g.id = c.segment_id
`

// extCardsByUpdatedQuery reads a page in (updated_at, id) order. The arguments are the cursor
// time, the cursor id, the excluded types as a JSON array, the scope filter flag (0 = no filter),
// the allowed scopes as a JSON array and the limit.
//
// @created-by T013
const extCardsByUpdatedQuery = extCardColumns + `WHERE (c.updated_at, c.id) > (?, ?)
  AND c.card_type NOT IN (SELECT value FROM json_each(?))
  AND (? = 0 OR c.scope IN (SELECT value FROM json_each(?)))
ORDER BY c.updated_at, c.id
LIMIT ?`

// extCardsByOccurredQuery reads a page in (occurred_at, id) order. The arguments are the cursor
// time, the cursor id, the upper-limit flag (0 = no limit), the limit time, the limit id, the
// excluded types as a JSON array, the scope filter flag, the allowed scopes as a JSON array and
// the page limit. The limit is on (updated_at, id), inclusive.
//
// @created-by T013
const extCardsByOccurredQuery = extCardColumns + `WHERE (c.occurred_at, c.id) > (?, ?)
  AND (? = 0 OR (c.updated_at, c.id) <= (?, ?))
  AND c.card_type NOT IN (SELECT value FROM json_each(?))
  AND (? = 0 OR c.scope IN (SELECT value FROM json_each(?)))
ORDER BY c.occurred_at, c.id
LIMIT ?`

// extCardsByIDsQuery reads the cards with the ids of a JSON array in (occurred_at, id) order.
//
// @created-by T013
const extCardsByIDsQuery = extCardColumns + `WHERE c.id IN (SELECT value FROM json_each(?))
  AND (? = 0 OR c.scope IN (SELECT value FROM json_each(?)))
ORDER BY c.occurred_at, c.id`

// extCardScopesQuery reads the scope of the cards with the ids of a JSON array.
//
// @created-by T013
const extCardScopesQuery = `SELECT id, scope FROM cards WHERE id IN (SELECT value FROM json_each(?))`

// ExtCardOrder is the sort order of ExtCardPage.
//
// @created-by T013
type ExtCardOrder int

const (
	// ExtCardByUpdated orders cards by (updated_at, id).
	ExtCardByUpdated ExtCardOrder = iota
	// ExtCardByOccurred orders cards by (occurred_at, id).
	ExtCardByOccurred
)

// ExtCardCursor is a position in a card list. Time is the stored text of updated_at or
// occurred_at, by the order of the query. The zero value means no position.
//
// @created-by T013
type ExtCardCursor struct {
	Time string
	ID   int64
}

// IsZero reports whether the cursor has no position.
//
// @created-by T013
func (c ExtCardCursor) IsZero() bool { return c.Time == "" && c.ID == 0 }

// ExtCardPageQuery selects one page of cards for a module.
//
// @created-by T013
type ExtCardPageQuery struct {
	Order ExtCardOrder
	// After is an exclusive start position, in the order of the query.
	After ExtCardCursor
	// UpTo is an inclusive (updated_at, id) limit; ExtCardByOccurred only. Zero means none.
	UpTo ExtCardCursor
	// ExcludeTypes lists card types to leave out.
	ExcludeTypes []string
	// Limit is the page size, 1..500.
	Limit int
	// Scopes lists the card scopes that may be read. Nil means no filter; an empty non-nil
	// list reads no card (fail closed).
	Scopes []string
}

// ExtCard is one card with the data that a module reads. All text is masked. It has the fields of
// RouterCard plus the item id. Unlike the router reads, it does not skip cards of the type case.
//
// @created-by T013
type ExtCard struct {
	CardID      int64
	ItemID      int64
	SegmentID   int64 // 0 when the card has no segment
	SourceKind  string
	ItemPath    string // items.url; empty when the item has no path
	ItemTitle   string
	Type        string
	Project     string // project slug; empty when the card has no project
	Scope       string
	Title       string
	Summary     string
	Keywords    string
	AtomsText   string
	SegmentText string // cut at 64 KiB on a rune border
	StartedAt   string // segment started_at; empty when the card has no segment
	OccurredAt  string
	UpdatedAt   string
	CreatedAt   string // cards.created_at
	// Entities holds the entity names by kind.
	Entities map[string][]string
}

// ExtCardPage returns one page of cards in the order of the query. With ExtCardByUpdated the
// order is (updated_at, id); with ExtCardByOccurred it is (occurred_at, id), optionally under an
// inclusive (updated_at, id) limit. A Limit outside 1..500 is an error. Entities are read with one
// more query for the whole page.
//
// @created-by T013
func (s *Store) ExtCardPage(ctx context.Context, q ExtCardPageQuery) ([]ExtCard, error) {
	if q.Limit < extCardPageMin || q.Limit > extCardPageMax {
		return nil, fmt.Errorf("store: card page limit %d is outside %d..%d", q.Limit, extCardPageMin, extCardPageMax)
	}
	exclude := q.ExcludeTypes
	if exclude == nil {
		exclude = []string{}
	}
	types, err := json.Marshal(exclude)
	if err != nil {
		return nil, errors.New("store: encode excluded card types")
	}
	filter, scopes, err := scopeFilterArgs(q.Scopes)
	if err != nil {
		return nil, err
	}
	switch q.Order {
	case ExtCardByUpdated:
		return s.queryExtCards(ctx, extCardsByUpdatedQuery, q.After.Time, q.After.ID, string(types),
			filter, scopes, q.Limit)
	case ExtCardByOccurred:
		return s.queryExtCards(ctx, extCardsByOccurredQuery, q.After.Time, q.After.ID,
			boolToInt(!q.UpTo.IsZero()), q.UpTo.Time, q.UpTo.ID, string(types), filter, scopes, q.Limit)
	default:
		return nil, fmt.Errorf("store: unknown card order %d", q.Order)
	}
}

// scopeFilterArgs returns the filter flag and the JSON list of allowed scopes for the card
// queries. Nil scopes mean no filter.
func scopeFilterArgs(scopes []string) (int, string, error) {
	if scopes == nil {
		return 0, "[]", nil
	}
	list, err := json.Marshal(scopes)
	if err != nil {
		return 0, "", errors.New("store: encode card scopes")
	}
	return 1, string(list), nil
}

// ExtCardsByIDs returns the cards with the ids in (occurred_at, id) order. An unknown id is
// skipped.
//
// @created-by T013
func (s *Store) ExtCardsByIDs(ctx context.Context, ids []int64) ([]ExtCard, error) {
	return s.ExtCardsByIDsInScopes(ctx, ids, nil)
}

// ExtCardsByIDsInScopes is ExtCardsByIDs that returns only cards whose scope is in scopes. Nil
// scopes mean no filter; an empty non-nil list reads no card (fail closed).
//
// @created-by T013
// @modified-by T020
func (s *Store) ExtCardsByIDsInScopes(ctx context.Context, ids []int64, scopes []string) ([]ExtCard, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	list, err := json.Marshal(ids)
	if err != nil {
		return nil, errors.New("store: encode card ids")
	}
	filter, allowed, err := scopeFilterArgs(scopes)
	if err != nil {
		return nil, err
	}
	return s.queryExtCards(ctx, extCardsByIDsQuery, string(list), filter, allowed)
}

// CardScopes returns the scope of each card id. An id that does not exist, or a card whose scope
// is not team, gets personal (fail closed).
//
// @created-by T013
func (s *Store) CardScopes(ctx context.Context, ids []int64) (map[int64]string, error) {
	out := make(map[int64]string, len(ids))
	for _, id := range ids {
		out[id] = "personal"
	}
	if len(ids) == 0 {
		return out, nil
	}
	list, err := json.Marshal(ids)
	if err != nil {
		return nil, errors.New("store: encode card ids")
	}
	rows, err := s.readDB().QueryContext(ctx, extCardScopesQuery, string(list))
	if err != nil {
		return nil, fmt.Errorf("store: card scopes: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id int64
		var scope string
		if err := rows.Scan(&id, &scope); err != nil {
			return nil, fmt.Errorf("store: scan card scope: %w", err)
		}
		if scope == "team" {
			out[id] = "team"
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: read card scopes: %w", err)
	}
	return out, nil
}

// queryExtCards runs a query with the columns of extCardColumns, scans the cards and adds their
// entities with one more query.
//
// @created-by T013
func (s *Store) queryExtCards(ctx context.Context, query string, args ...any) ([]ExtCard, error) {
	rows, err := s.readDB().QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("store: ext cards: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var cards []ExtCard
	for rows.Next() {
		var c ExtCard
		var text []byte
		if err := rows.Scan(&c.CardID, &c.ItemID, &c.SegmentID, &c.SourceKind, &c.ItemPath, &c.ItemTitle,
			&c.Type, &c.Project, &c.Scope, &c.Title, &c.Summary, &c.Keywords, &c.AtomsText,
			&text, &c.StartedAt, &c.OccurredAt, &c.UpdatedAt, &c.CreatedAt); err != nil {
			return nil, fmt.Errorf("store: scan ext card: %w", err)
		}
		c.SegmentText = cutUTF8(text, extSegmentTextLimit)
		c.Entities = map[string][]string{}
		cards = append(cards, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: read ext cards: %w", err)
	}
	if err := rows.Close(); err != nil {
		return nil, fmt.Errorf("store: close ext cards: %w", err)
	}
	return cards, s.fillExtEntities(ctx, cards)
}

// fillExtEntities adds the entity names of every card in one query.
//
// @created-by T013
func (s *Store) fillExtEntities(ctx context.Context, cards []ExtCard) error {
	if len(cards) == 0 {
		return nil
	}
	index := make(map[int64]int, len(cards))
	ids := make([]int64, 0, len(cards))
	for i, c := range cards {
		index[c.CardID] = i
		ids = append(ids, c.CardID)
	}
	payload, err := json.Marshal(ids)
	if err != nil {
		return errors.New("store: encode ext card ids")
	}
	rows, err := s.readDB().QueryContext(ctx, extEntitiesQuery, string(payload))
	if err != nil {
		return fmt.Errorf("store: ext entities: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var cardID int64
		var kind, name string
		if err := rows.Scan(&cardID, &kind, &name); err != nil {
			return fmt.Errorf("store: scan ext entity: %w", err)
		}
		if i, ok := index[cardID]; ok {
			cards[i].Entities[kind] = append(cards[i].Entities[kind], name)
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("store: read ext entities: %w", err)
	}
	return nil
}

// cutUTF8 returns b as a string of at most limit bytes, cut on a UTF-8 rune border.
//
// @created-by T013
func cutUTF8(b []byte, limit int) string {
	if len(b) > limit {
		b = b[:limit]
	}
	// An incomplete rune at the end (from the byte cut) is dropped.
	for len(b) > 0 {
		r, size := utf8.DecodeLastRune(b)
		if r != utf8.RuneError || size != 1 {
			break
		}
		b = b[:len(b)-1]
	}
	return string(b)
}
