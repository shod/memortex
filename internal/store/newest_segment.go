package store

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

// NewestSegmentEnd returns the end time of the newest segment that belongs to an
// enabled source. The bool is false when there is no such segment. It works on
// read-only stores. The doctor uses it to tell when the collector last saved a
// session: a sync that finds nothing new still finishes "ok", so the sync time
// alone cannot show this (research R7 of feature 029).
//
// @created-by fix-029-review
// @spec FR-010
func (s *Store) NewestSegmentEnd(ctx context.Context) (t time.Time, ok bool, err error) {
	var ended sql.NullString
	err = s.db.QueryRowContext(ctx,
		`SELECT MAX(g.ended_at) FROM segments g
		 JOIN items i ON i.id = g.item_id
		 JOIN sources src ON src.id = i.source_id
		 WHERE src.enabled = 1`).Scan(&ended)
	if err != nil {
		return t, false, fmt.Errorf("store: newest segment: %w", err)
	}
	if !ended.Valid {
		return t, false, nil
	}
	if err := parseTimes([]timePair{{&t, ended.String}}); err != nil {
		return t, false, err
	}
	return t, true, nil
}
