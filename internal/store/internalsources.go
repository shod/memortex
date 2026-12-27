package store

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"time"
)

// profileSourceName is the name of the manual source that the profile collector owns.
// It is a real scheduled collector, so it is not an internal source.
//
// @created-by T001
// @spec tiny/261207-internal-sources
const profileSourceName = "profile"

// SourceWrites is the write activity of one internal source.
//
// @created-by T001
// @spec tiny/261207-internal-sources
type SourceWrites struct {
	Cards       int        // number of cards whose item belongs to the source
	LastWriteAt *time.Time // newest items.updated_at of the source (UTC); nil when it has no item
}

// IsInternalSource reports whether a source is filled by the store itself, not by a
// scheduled collector: outcome and brain_sync sources, and manual sources other than
// the profile collector.
//
// @created-by T001
// @spec tiny/261207-internal-sources
func IsInternalSource(kind, name string) bool {
	switch kind {
	case "outcome", syncSourceKind:
		return true
	case "manual":
		return name != profileSourceName
	default:
		return false
	}
}

// IsInternalSourceOf is IsInternalSource with the source kinds of the registered derived kinds of
// the modules: a module fills such a source, so it is internal too.
func IsInternalSourceOf(kind, name string, derivedKinds []string) bool {
	return IsInternalSource(kind, name) || slices.Contains(derivedKinds, kind)
}

// internalSourceWritesQuery reads the card count and the newest item update of every source
// whose kind can be internal. The argument is a JSON list of the derived source kinds of the
// modules. The caller filters the rows with IsInternalSourceOf.
const internalSourceWritesQuery = `SELECT s.id, s.kind, s.name, COUNT(c.id), MAX(i.updated_at)
  FROM sources s
  LEFT JOIN items i ON i.source_id = s.id
  LEFT JOIN cards c ON c.item_id = i.id
 WHERE s.kind IN ('manual', 'outcome', 'brain_sync')
    OR s.kind IN (SELECT value FROM json_each(?))
 GROUP BY s.id, s.kind, s.name`

// InternalSourceWrites returns the write activity of every internal source, keyed by source
// id. A source without items has Cards 0 and a nil LastWriteAt. It only reads, so it works
// on a read-only store. The derived kinds are the source kinds that the modules registered; their
// sources count as internal.
//
// @created-by T001
// @spec tiny/261207-internal-sources
func (s *Store) InternalSourceWrites(ctx context.Context, derivedKinds ...string) (map[int64]SourceWrites, error) {
	kindsJSON, err := json.Marshal(append([]string{}, derivedKinds...))
	if err != nil {
		return nil, fmt.Errorf("store: encode derived kinds: %w", err)
	}
	rows, err := s.db.QueryContext(ctx, internalSourceWritesQuery, string(kindsJSON))
	if err != nil {
		return nil, fmt.Errorf("store: internal source writes: %w", err)
	}
	defer func() { _ = rows.Close() }()

	out := map[int64]SourceWrites{}
	for rows.Next() {
		var (
			id         int64
			kind, name string
			w          SourceWrites
			last       *string
		)
		if err := rows.Scan(&id, &kind, &name, &w.Cards, &last); err != nil {
			return nil, fmt.Errorf("store: scan internal source writes: %w", err)
		}
		if !IsInternalSourceOf(kind, name, derivedKinds) {
			continue
		}
		if last != nil {
			t, err := parseStoredTime(*last)
			if err != nil {
				return nil, err
			}
			w.LastWriteAt = &t
		}
		out[id] = w
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: read internal source writes: %w", err)
	}
	return out, nil
}
