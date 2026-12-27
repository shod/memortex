package store

import (
	"context"
	"encoding/json"
	"fmt"
	"time"
)

// Facts about markdown notes that the due-items feature relies on (research R1-R3).
// They were checked in the code for task T001.
//
//   - (a) A markdown note is an `items` row with `kind = 'file'` that belongs to a source with
//     `kind = 'markdown'`. ApplyDocUpdate (docs.go) writes the item with Kind "file", and the
//     markdown collector registers its sources with the kind "markdown".
//   - (b) `items.occurred_at` changes only in ApplyDocUpdate, when the new file bytes arrive
//     (the collector passes the file mtime as DocUpdate.OccurredAt). touchFile
//     (internal/collector/markdown/changes.go) only updates the size and mtime of the file row
//     when the hash is equal. MoveDoc (docs.go) updates source_id, url, stale_at and repo_id of
//     the item, and never occurred_at.
//   - (c) YAML timestamps stay text. nodeValue (internal/collector/markdown/frontmatter.go)
//     returns the raw node text for a `!!timestamp` scalar, so the stored value is a string, not
//     a parsed time.
//   - (d) The masked frontmatter is stored under the key `frontmatter` of `items.meta_json`
//     (frontmatterMeta in the same file). A file with a broken frontmatter has the key
//     `frontmatter_error` instead.
//
// @created-by T001

// DueNote is one active markdown note with its frontmatter, as DueNotes returns it.
//
// @created-by T005
type DueNote struct {
	ItemID int64
	Title  string
	// Path is items.url, the relative file path.
	Path string
	// Source is the name of the markdown source.
	Source string
	// Scope is "personal" or "team".
	Scope string
	// ChangedAt is items.occurred_at in UTC.
	ChangedAt time.Time
	// Frontmatter is the decoded meta_json "frontmatter" object.
	Frontmatter map[string]any
	// CardID is the smallest card id of the item, or 0 when the note has no card yet.
	CardID int64
}

// dueNotesSQL selects the active file items of enabled markdown sources. The scope filter is in
// SQL: the first argument is "" for no filter. The card id is the smallest card id of the item.
const dueNotesSQL = `
SELECT i.id, i.title, COALESCE(i.url, ''), s.name, i.scope, i.occurred_at, i.meta_json,
       COALESCE((SELECT MIN(c.id) FROM cards c WHERE c.item_id = i.id), 0)
FROM items i
JOIN sources s ON s.id = i.source_id
WHERE i.kind = 'file'
  AND s.kind = 'markdown'
  AND s.enabled = 1
  AND i.stale_at IS NULL
  AND (? = '' OR i.scope = ?)
ORDER BY i.id`

// DueNotes returns the active markdown notes that have a frontmatter object. The scope is
// "personal", "team" or "all"; any other value is an error. A row with a broken meta_json is
// skipped, not fatal. The method reads only and never writes.
//
// @created-by T005
// @modified-by T006
func (s *Store) DueNotes(ctx context.Context, scope string) ([]DueNote, error) {
	filter := scope
	switch scope {
	case "personal", "team":
	case "all":
		filter = ""
	default:
		return nil, fmt.Errorf("store: due notes: unknown scope %q", scope)
	}

	rows, err := s.db.QueryContext(ctx, dueNotesSQL, filter, filter)
	if err != nil {
		return nil, fmt.Errorf("store: query due notes: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []DueNote
	for rows.Next() {
		var n DueNote
		var occurred, meta string
		if err := rows.Scan(&n.ItemID, &n.Title, &n.Path, &n.Source, &n.Scope, &occurred, &meta, &n.CardID); err != nil {
			return nil, fmt.Errorf("store: scan due note: %w", err)
		}
		var m struct {
			Frontmatter map[string]any `json:"frontmatter"`
		}
		if err := json.Unmarshal([]byte(meta), &m); err != nil || m.Frontmatter == nil {
			continue // a broken meta_json, or a note without a frontmatter object
		}
		t, err := time.Parse(time.RFC3339Nano, occurred)
		if err != nil {
			return nil, fmt.Errorf("store: parse occurred_at of item %d: %w", n.ItemID, err)
		}
		n.ChangedAt = t.UTC()
		n.Frontmatter = m.Frontmatter
		out = append(out, n)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: read due notes: %w", err)
	}
	return out, nil
}
