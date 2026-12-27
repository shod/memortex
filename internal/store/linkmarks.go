package store

import (
	"context"
	"fmt"
	"slices"
	"strings"
)

// Marks lists the contradiction marks of one card. Both slices are sorted ascending.
//
// @created-by T006
type Marks struct {
	// SupersededBy holds the cards that supersede this card.
	SupersededBy []int64
	// ConflictsWith holds the cards that conflict with this card.
	ConflictsWith []int64
}

// LinkMarks returns the marks of the given cards in one query. A card without marks is
// absent from the map. Links with other relations (for example related) are ignored.
//
// @created-by T006
// @modified-by T007, T008
func (s *Store) LinkMarks(ctx context.Context, scope string, ids []int64) (map[int64]Marks, error) {
	scope = readScope(scope)
	out := make(map[int64]Marks)
	if len(ids) == 0 {
		return out, nil
	}
	ph := strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")
	args := make([]any, 0, 2*len(ids)+4)
	for range 2 {
		for _, id := range ids {
			args = append(args, id)
		}
		args = append(args, scope, scope)
	}
	// Only placeholders are built dynamically; the ids go in as arguments.
	var q strings.Builder
	// The linked card must be in the scope; a link to a hidden card is dropped.
	q.WriteString(`SELECT l.dst_card_id, l.src_card_id, l.relation FROM card_links l
		 JOIN cards o ON o.id = l.src_card_id
		 WHERE l.relation = 'supersedes' AND l.dst_card_id IN (`)
	q.WriteString(ph)
	q.WriteString(`) AND (? = '' OR o.scope = ?) UNION ALL
		SELECT l.src_card_id, l.dst_card_id, l.relation FROM card_links l
		 JOIN cards o ON o.id = l.dst_card_id
		 WHERE l.relation = 'conflicts' AND l.src_card_id IN (`)
	q.WriteString(ph)
	q.WriteString(") AND (? = '' OR o.scope = ?)")
	rows, err := s.db.QueryContext(ctx, q.String(), args...)
	if err != nil {
		return nil, fmt.Errorf("store: link marks: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var card, other int64
		var relation string
		if err := rows.Scan(&card, &other, &relation); err != nil {
			return nil, fmt.Errorf("store: scan link mark: %w", err)
		}
		m := out[card]
		if relation == "supersedes" {
			m.SupersededBy = append(m.SupersededBy, other)
		} else {
			m.ConflictsWith = append(m.ConflictsWith, other)
		}
		out[card] = m
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: link marks rows: %w", err)
	}
	for id, m := range out {
		slices.Sort(m.SupersededBy)
		slices.Sort(m.ConflictsWith)
		out[id] = m
	}
	return out, nil
}
