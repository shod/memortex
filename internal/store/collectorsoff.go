package store

import (
	"context"
	"encoding/json"
	"fmt"
)

// CollectorCount holds the stored data of all sources of one source kind.
//
// @created-by T018
// @spec FR-009
type CollectorCount struct {
	Kind     string // source kind
	Sources  int    // source rows of this kind
	Sessions int    // stored items of these sources
	Segments int    // stored segments of these items
	Cards    int    // stored cards of these items
	// Waiting counts the segments that the card generator would take if the switch
	// of the kind were on: pending segments and failed segments with a next attempt.
	Waiting int
}

// collectorCountsQuery gives one row per element of its parameter, a JSON array of
// source kinds, in the order of the array. Each count has its own subquery, so the
// segments and the cards of one item do not multiply each other. It is one
// statement, so all counts come from the same state of the database.
//
// @created-by T019
// @spec FR-009
const collectorCountsQuery = `SELECT k.value,
	(SELECT COUNT(*) FROM sources src WHERE src.kind = k.value),
	(SELECT COUNT(*) FROM sources src
		JOIN items i ON i.source_id = src.id
		WHERE src.kind = k.value),
	(SELECT COUNT(*) FROM sources src
		JOIN items i ON i.source_id = src.id
		JOIN segments g ON g.item_id = i.id
		WHERE src.kind = k.value),
	(SELECT COUNT(*) FROM sources src
		JOIN items i ON i.source_id = src.id
		JOIN cards c ON c.item_id = i.id
		WHERE src.kind = k.value),
	(SELECT COUNT(*) FROM sources src
		JOIN items i ON i.source_id = src.id
		JOIN segments g ON g.item_id = i.id
		WHERE src.kind = k.value
		  AND (g.status = 'pending' OR (g.status = 'failed' AND g.next_attempt_at IS NOT NULL)))
	FROM json_each(?) k
	ORDER BY k.key`

// CollectorCounts returns one entry per requested kind, in the order of kinds. A
// kind with no source gets an entry with zero counts. Without kinds it returns no
// entry. It only reads, so it also works on a ReadOnly store.
//
// @created-by T018
// @modified-by T019
// @spec FR-009
func (s *Store) CollectorCounts(ctx context.Context, kinds []string) ([]CollectorCount, error) {
	if len(kinds) == 0 {
		return nil, nil
	}
	kindsJSON, err := json.Marshal(kinds)
	if err != nil {
		return nil, fmt.Errorf("store: encode source kinds: %w", err)
	}
	rows, err := s.db.QueryContext(ctx, collectorCountsQuery, string(kindsJSON))
	if err != nil {
		return nil, fmt.Errorf("store: collector counts: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := make([]CollectorCount, 0, len(kinds))
	for rows.Next() {
		var c CollectorCount
		if err := rows.Scan(&c.Kind, &c.Sources, &c.Sessions, &c.Segments, &c.Cards, &c.Waiting); err != nil {
			return nil, fmt.Errorf("store: scan collector counts: %w", err)
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: collector counts: %w", err)
	}
	return out, nil
}
