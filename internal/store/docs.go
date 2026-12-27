package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"strings"
	"time"
	"unicode/utf8"
)

// DocPart is one section of a markdown file. It becomes one segment of kind doc.
//
// @created-by T008
// @spec FR-006
type DocPart struct {
	Text    string
	Heading string // the heading path of the section
	Part    int    // 1-based number of the part inside its section
	Parts   int    // number of parts of the section
}

// DocUpdate is the result of reading one markdown file: the item, the file facts and the
// parts. ApplyDocUpdate stores all of it in one transaction.
//
// @created-by T008
// @spec FR-006
type DocUpdate struct {
	SourceID int64
	// ExternalID is the stored id of a known file. An empty value means a new file: the store
	// makes "md:" + a new uid and returns it in DocUpdateResult.ExternalID.
	ExternalID string
	Path       string
	Title      string
	MetaJSON   string
	OccurredAt time.Time
	File       SourceFile
	// RepoRoot and Origin describe the repository of the file. Both are redacted and may be empty.
	RepoRoot string
	Origin   string
	Parts    []DocPart
}

// DocUpdateResult tells what ApplyDocUpdate did.
//
// @created-by T008
// @spec FR-006
type DocUpdateResult struct {
	ItemID     int64
	ExternalID string
	Created    bool
	// NewRepoFact is true when the write inserted a new scope_repos row. The scope runner needs a
	// wake only for such a fact.
	NewRepoFact  bool
	Kept         int // segments that stayed as they were
	Added        int // new pending segments
	Deleted      int // segments that were removed
	CardsDeleted int // cards removed with the batches of the deleted segments
}

// ApplyDocUpdate stores one markdown file update in one writer transaction. It keeps the
// segments whose text did not change and replaces the others: a removed segment takes the
// cards of its batch with it (the FTS rows follow by trigger), and each new part becomes a
// pending doc segment with the next free seq. The update also clears items.stale_at, sets the
// repository of the item and upserts the source file with its hash.
//
// @created-by T008
// @modified-by T009, T018, T042
// @spec FR-006
func (s *Store) ApplyDocUpdate(ctx context.Context, u DocUpdate) (DocUpdateResult, error) {
	return s.applyDocUpdate(ctx, u, "")
}

// ApplyDocUpdateAdmitted is ApplyDocUpdate for a source that the team-only scope gate admitted.
// In the same transaction it sets scope team, with the reason (the allowlist rule), on the
// repository and the folder row of the item, and then on the item, its segments and its cards,
// so a personal row never exists. A repository or folder row that changes from personal to team
// also gets a scope_changes row. The reason must not be empty.
//
// @created-by T028
// @spec FR-019
func (s *Store) ApplyDocUpdateAdmitted(ctx context.Context, u DocUpdate, reason string) (DocUpdateResult, error) {
	if strings.TrimSpace(reason) == "" {
		return DocUpdateResult{}, fmt.Errorf("%w: an admitted write needs a scope reason", ErrInvalidSource)
	}
	return s.applyDocUpdate(ctx, u, reason)
}

// applyDocUpdate is the shared body of ApplyDocUpdate and ApplyDocUpdateAdmitted. A non-empty
// admitReason makes the write admit the source as team.
//
// @modified-by T028
func (s *Store) applyDocUpdate(ctx context.Context, u DocUpdate, admitReason string) (DocUpdateResult, error) {
	if s.mode == ReadOnly {
		return DocUpdateResult{}, ErrReadOnly
	}
	if strings.TrimSpace(u.File.Path) == "" {
		return DocUpdateResult{}, fmt.Errorf("%w: empty source file path", ErrInvalidSource)
	}
	if u.File.State == "" {
		u.File.State = "active"
	}
	if !sourceFileStates[u.File.State] {
		return DocUpdateResult{}, fmt.Errorf("%w: unknown source file state %q", ErrInvalidSource, u.File.State)
	}
	var res DocUpdateResult
	externalID := u.ExternalID
	if externalID == "" {
		if s.newUID == nil {
			return DocUpdateResult{}, fmt.Errorf("store: ApplyDocUpdate: no uid generator for a new file")
		}
		externalID = "md:" + s.newUID()
		res.Created = true
	}
	res.ExternalID = externalID
	item := Item{
		SourceID: u.SourceID, ExternalID: externalID, Kind: "file", Title: u.Title, URL: u.Path,
		MetaJSON: u.MetaJSON, OccurredAt: u.OccurredAt,
	}
	if err := validateItem(&item); err != nil {
		return DocUpdateResult{}, err
	}
	// Build the new segments first: a blank part is rejected before any write.
	type newPart struct {
		seg  Segment
		used bool
	}
	parts := make([]newPart, len(u.Parts))
	for i, p := range u.Parts {
		if strings.TrimSpace(p.Text) == "" {
			return DocUpdateResult{}, fmt.Errorf("%w: part %d of %q is blank", ErrInvalidSegment, i+1, u.Path)
		}
		stats, err := json.Marshal(struct {
			Heading string `json:"heading"`
			Part    int    `json:"part"`
			Parts   int    `json:"parts"`
		}{p.Heading, p.Part, p.Parts})
		if err != nil {
			return DocUpdateResult{}, fmt.Errorf("store: encode stats of part %d: %w", i+1, err)
		}
		sum := sha256.Sum256([]byte(p.Text))
		g := Segment{
			Kind: "doc", Text: p.Text, StatsJSON: string(stats), ContentHash: hex.EncodeToString(sum[:]),
			StartedAt: u.OccurredAt, EndedAt: u.OccurredAt, Status: "pending",
		}
		if err := validateSegment(&g); err != nil {
			return DocUpdateResult{}, err
		}
		parts[i] = newPart{seg: g}
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return DocUpdateResult{}, fmt.Errorf("store: begin doc update: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var created bool
	if res.ItemID, created, err = upsertItemTx(ctx, tx, item); err != nil {
		return DocUpdateResult{}, err
	}
	res.Created = created
	if _, err := tx.ExecContext(ctx, `UPDATE items SET stale_at = NULL WHERE id = ?`, res.ItemID); err != nil {
		return DocUpdateResult{}, fmt.Errorf("store: clear stale_at of item %d: %w", res.ItemID, err)
	}
	if u.RepoRoot != "" {
		repoID, fresh, err := s.upsertScopeRepoNewTx(ctx, tx, u.RepoRoot, u.Origin)
		if err != nil {
			return DocUpdateResult{}, err
		}
		res.NewRepoFact = fresh
		if _, err := tx.ExecContext(ctx, `UPDATE items SET repo_id = ? WHERE id = ?`, repoID, res.ItemID); err != nil {
			return DocUpdateResult{}, fmt.Errorf("store: set repository of item %d: %w", res.ItemID, err)
		}
	}

	if err := setItemFolderTx(ctx, tx, res.ItemID, u.SourceID); err != nil {
		return DocUpdateResult{}, err
	}

	old, maxSeq, err := listDocSegmentsTx(ctx, tx, res.ItemID)
	if err != nil {
		return DocUpdateResult{}, err
	}

	// Match each old segment to one unused new part with the same hash; equal texts match once each.
	for _, o := range old {
		matched := -1
		for i := range parts {
			if !parts[i].used && parts[i].seg.ContentHash == o.hash {
				matched = i
				break
			}
		}
		if matched >= 0 {
			parts[matched].used = true
			res.Kept++
			if _, err := tx.ExecContext(ctx, `UPDATE segments SET stats_json = ? WHERE id = ? AND stats_json <> ?`,
				parts[matched].seg.StatsJSON, o.id, parts[matched].seg.StatsJSON); err != nil {
				return DocUpdateResult{}, fmt.Errorf("store: update stats of segment %d: %w", o.id, err)
			}
			continue
		}
		if o.batchID.Valid {
			r, err := tx.ExecContext(ctx, `DELETE FROM cards WHERE item_id = ? AND batch_id = ?`, res.ItemID, o.batchID.Int64)
			if err != nil {
				return DocUpdateResult{}, fmt.Errorf("store: delete cards of batch %d: %w", o.batchID.Int64, err)
			}
			n, err := r.RowsAffected()
			if err != nil {
				return DocUpdateResult{}, fmt.Errorf("store: delete cards of batch %d: %w", o.batchID.Int64, err)
			}
			res.CardsDeleted += int(n)
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM segments WHERE id = ?`, o.id); err != nil {
			return DocUpdateResult{}, fmt.Errorf("store: delete segment %d: %w", o.id, err)
		}
		res.Deleted++
	}
	for i := range parts {
		if parts[i].used {
			continue
		}
		maxSeq++
		g := parts[i].seg
		g.ItemID, g.Seq = res.ItemID, maxSeq
		if _, err := insertSegmentTx(ctx, tx, g); err != nil {
			return DocUpdateResult{}, err
		}
		res.Added++
	}

	if admitReason != "" {
		if err := s.admitSourceTx(ctx, tx, res.ItemID, admitReason, true); err != nil {
			return DocUpdateResult{}, err
		}
	}

	u.File.SourceID = u.SourceID
	u.File.ItemID = &res.ItemID
	if err := upsertFileTx(ctx, tx, u.File); err != nil {
		return DocUpdateResult{}, err
	}
	if err := tx.Commit(); err != nil {
		return DocUpdateResult{}, fmt.Errorf("store: commit doc update: %w", err)
	}
	return res, nil
}

// admitSourceTx sets scope team and the reason on the repository and the folder row of the item,
// writes a scope_changes row for each row that was not team before, and then recomputes the scope
// of the item and its segments, cards, entities and links with the shared expressions. A row that is
// already team keeps its stored rule and reason. With
// forceItem the item is team whatever the rows say (a session without a repository row); the
// segments, cards, entities and links follow it.
//
// @created-by T028
// @modified-by T029
// @spec FR-019
func (s *Store) admitSourceTx(ctx context.Context, tx *sql.Tx, itemID int64, reason string, forceItem bool) error {
	at := s.scopeStamp()
	// One constant query set per kind: no SQL is built by concatenation.
	targets := []struct {
		kind, read, update string
	}{
		{
			"repo",
			`SELECT x.id, x.scope, COALESCE(x.origin, x.root_path) FROM scope_repos x
			 WHERE x.id = (SELECT repo_id FROM items WHERE id = ?)`,
			`UPDATE scope_repos SET scope = 'team', reason = ?, checked_at = ? WHERE id = ?`,
		},
		{
			"folder",
			`SELECT x.id, x.scope, x.root_path FROM scope_folders x
			 WHERE x.id = (SELECT folder_id FROM items WHERE id = ?)`,
			`UPDATE scope_folders SET scope = 'team', reason = ?, checked_at = ? WHERE id = ?`,
		},
	}
	for _, t := range targets {
		var id int64
		var oldScope, key string
		err := tx.QueryRowContext(ctx, t.read, itemID).Scan(&id, &oldScope, &key)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return fmt.Errorf("store: read %s of item %d: %w", t.kind, itemID, err)
		}
		if oldScope == "team" {
			// The row is already team: keep its stored rule and reason (US4 explain_scope
			// shows them). A later admit must not overwrite them with a generic text.
			continue
		}
		if _, err := tx.ExecContext(ctx, t.update, reason, at, id); err != nil {
			return fmt.Errorf("store: admit %s %d: %w", t.kind, id, err)
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO scope_changes(source_kind, source_key, old_scope, new_scope, reason, changed_at)
			 VALUES (?, ?, ?, 'team', ?, ?)`, t.kind, key, oldScope, reason, at); err != nil {
			return fmt.Errorf("store: record scope change of %s %d: %w", t.kind, id, err)
		}
	}
	return refreshItemScope(ctx, tx, itemID, forceItem, nil)
}

// oldDocSegment is a stored segment of a markdown item, with the fields the diff needs.
//
// @created-by T009
type oldDocSegment struct {
	id      int64
	seq     int
	hash    string
	batchID sql.NullInt64
}

// listDocSegmentsTx returns the segments of the item by seq and the highest used seq.
//
// @created-by T009
// @spec FR-006
func listDocSegmentsTx(ctx context.Context, tx *sql.Tx, itemID int64) ([]oldDocSegment, int, error) {
	rows, err := tx.QueryContext(ctx,
		`SELECT id, seq, content_hash, batch_id FROM segments WHERE item_id = ? ORDER BY seq`, itemID)
	if err != nil {
		return nil, 0, fmt.Errorf("store: list segments of item %d: %w", itemID, err)
	}
	defer func() { _ = rows.Close() }()
	var out []oldDocSegment
	maxSeq := 0
	for rows.Next() {
		var o oldDocSegment
		if err := rows.Scan(&o.id, &o.seq, &o.hash, &o.batchID); err != nil {
			return nil, 0, fmt.Errorf("store: scan segment: %w", err)
		}
		maxSeq = max(maxSeq, o.seq)
		out = append(out, o)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("store: list segments of item %d: %w", itemID, err)
	}
	return out, maxSeq, nil
}

// DocRef points to a stored markdown file that FindDocByHash found.
//
// @created-by T023
// @spec FR-008
type DocRef struct {
	ItemID     int64
	SourceID   int64
	ExternalID string
	Path       string
	// Gone is true when the file row has state "gone" or the item is stale.
	Gone bool
}

// MoveDoc moves an existing markdown item to a new path, and to another source when
// newSourceID differs. It keeps the item id, the segments and the cards. newPath is already
// masked. It rewrites the "File: <path>" header line of each segment text and its content_hash,
// so the next update at the new path keeps every segment. It sets folder_id from the scope
// folder of the new source, sets or clears repo_id, clears stale_at and makes the file row
// active. It then recomputes the scope of the item from the stored folder and repository
// scopes and copies it to the segments and cards, so a move to a personal source is personal
// at once. A move writes no scope_changes row. All of it runs in one transaction.
//
// @created-by T023
// @modified-by T028, T042, phase-6-review
// @spec FR-008
// @spec FR-027
func (s *Store) MoveDoc(ctx context.Context, itemID, newSourceID int64, newPath, repoRoot, origin string) error {
	if s.mode == ReadOnly {
		return ErrReadOnly
	}
	if strings.TrimSpace(newPath) == "" {
		return fmt.Errorf("%w: empty source file path", ErrInvalidSource)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: begin doc move: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var exists int
	err = tx.QueryRowContext(ctx, `SELECT 1 FROM items WHERE id = ?`, itemID).Scan(&exists)
	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("%w: item %d", ErrNotFound, itemID)
	}
	if err != nil {
		return fmt.Errorf("store: read item %d for move: %w", itemID, err)
	}

	// Move the file row. The row keeps its read facts and its hash. Another row at the target
	// path (for example an old gone row) is replaced.
	if _, err := tx.ExecContext(ctx,
		`DELETE FROM source_files WHERE source_id = ? AND path = ? AND item_id IS NOT ?`,
		newSourceID, newPath, itemID); err != nil {
		return fmt.Errorf("store: clear target file %q: %w", newPath, err)
	}
	r, err := tx.ExecContext(ctx,
		`UPDATE source_files SET source_id = ?, path = ?, state = 'active' WHERE item_id = ?`,
		newSourceID, newPath, itemID)
	if err != nil {
		return fmt.Errorf("store: move file of item %d: %w", itemID, err)
	}
	n, err := r.RowsAffected()
	if err != nil {
		return fmt.Errorf("store: move file of item %d: %w", itemID, err)
	}
	if n == 0 {
		f := SourceFile{SourceID: newSourceID, Path: newPath, ItemID: &itemID, State: "active"}
		if err := upsertFileTx(ctx, tx, f); err != nil {
			return err
		}
	}

	var repoID any
	if repoRoot != "" {
		id, err := s.upsertScopeRepoTx(ctx, tx, repoRoot, origin)
		if err != nil {
			return err
		}
		repoID = id
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE items SET source_id = ?, url = ?, stale_at = NULL, repo_id = ? WHERE id = ?`,
		newSourceID, newPath, repoID, itemID); err != nil {
		return fmt.Errorf("store: move item %d: %w", itemID, err)
	}
	if err := setItemFolderTx(ctx, tx, itemID, newSourceID); err != nil {
		return err
	}
	if err := rewriteDocHeadersTx(ctx, tx, itemID, newPath); err != nil {
		return err
	}
	if err := refreshItemScopeTx(ctx, tx, itemID); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: commit doc move: %w", err)
	}
	return nil
}

// rewriteDocHeadersTx replaces the first line of each segment text of the item when it starts
// with "File: ", and recomputes text_chars and content_hash of the new text.
//
// @created-by T028
// @spec FR-008
func rewriteDocHeadersTx(ctx context.Context, tx *sql.Tx, itemID int64, newPath string) error {
	type row struct {
		id   int64
		text string
	}
	rows, err := tx.QueryContext(ctx, `SELECT id, text FROM segments WHERE item_id = ?`, itemID)
	if err != nil {
		return fmt.Errorf("store: read segment texts of item %d: %w", itemID, err)
	}
	defer func() { _ = rows.Close() }()
	var all []row
	for rows.Next() {
		var x row
		if err := rows.Scan(&x.id, &x.text); err != nil {
			return fmt.Errorf("store: scan segment text: %w", err)
		}
		all = append(all, x)
	}
	if err := rows.Close(); err != nil {
		return fmt.Errorf("store: read segment texts of item %d: %w", itemID, err)
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("store: read segment texts of item %d: %w", itemID, err)
	}
	for _, x := range all {
		if !strings.HasPrefix(x.text, "File: ") {
			continue
		}
		rest := ""
		if i := strings.IndexByte(x.text, '\n'); i >= 0 {
			rest = x.text[i:]
		}
		text := "File: " + newPath + rest
		if text == x.text {
			continue
		}
		sum := sha256.Sum256([]byte(text))
		if _, err := tx.ExecContext(ctx,
			`UPDATE segments SET text = ?, text_chars = ?, content_hash = ? WHERE id = ?`,
			text, utf8.RuneCountInString(text), hex.EncodeToString(sum[:]), x.id); err != nil {
			return fmt.Errorf("store: rewrite header of segment %d: %w", x.id, err)
		}
	}
	return nil
}

// MarkDocsStale marks the files at the paths as gone and their items as stale at the given
// time. It keeps every card. It returns the number of marked items.
//
// @created-by T023
// @modified-by T028
// @spec FR-008
func (s *Store) MarkDocsStale(ctx context.Context, sourceID int64, paths []string, at time.Time) (int, error) {
	if s.mode == ReadOnly {
		return 0, ErrReadOnly
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("store: begin mark stale: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	marked := 0
	for _, p := range paths {
		var itemID sql.NullInt64
		err := tx.QueryRowContext(ctx, `SELECT item_id FROM source_files WHERE source_id = ? AND path = ?`,
			sourceID, p).Scan(&itemID)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return 0, fmt.Errorf("store: read file %q: %w", p, err)
		}
		if _, err := tx.ExecContext(ctx, `UPDATE source_files SET state = 'gone' WHERE source_id = ? AND path = ?`,
			sourceID, p); err != nil {
			return 0, fmt.Errorf("store: mark file %q gone: %w", p, err)
		}
		if !itemID.Valid {
			continue
		}
		if _, err := tx.ExecContext(ctx, `UPDATE items SET stale_at = ? WHERE id = ?`, formatTime(at), itemID.Int64); err != nil {
			return 0, fmt.Errorf("store: mark item %d stale: %w", itemID.Int64, err)
		}
		marked++
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("store: commit mark stale: %w", err)
	}
	return marked, nil
}

// FindDocByHash finds a gone file or a stale item by file_hash. name is the base file name
// (for example a.md). It prefers a file with the same base name, then the oldest item.
//
// @created-by T023
// @modified-by T028
// @spec FR-008
func (s *Store) FindDocByHash(ctx context.Context, fileHash, name string) (DocRef, bool, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT i.id, f.source_id, i.external_id, f.path
		 FROM source_files f JOIN items i ON i.id = f.item_id
		 WHERE f.file_hash = ? AND (f.state = 'gone' OR i.stale_at IS NOT NULL)
		 ORDER BY i.id`, fileHash)
	if err != nil {
		return DocRef{}, false, fmt.Errorf("store: find doc by hash: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var first DocRef
	found := false
	for rows.Next() {
		var ref DocRef
		if err := rows.Scan(&ref.ItemID, &ref.SourceID, &ref.ExternalID, &ref.Path); err != nil {
			return DocRef{}, false, fmt.Errorf("store: scan doc by hash: %w", err)
		}
		ref.Gone = true
		if path.Base(strings.ReplaceAll(ref.Path, `\`, "/")) == name {
			return ref, true, nil
		}
		if !found {
			first, found = ref, true
		}
	}
	if err := rows.Err(); err != nil {
		return DocRef{}, false, fmt.Errorf("store: find doc by hash: %w", err)
	}
	return first, found, nil
}

// FindActiveDocsByHash lists the active files (file state "active", item not stale) with the
// given file_hash, in the order a move should try them: the files with the same base name
// first, then the oldest item. The caller decides, by a check on disk, which of them has
// vanished (the file moved before the old path was reported). It runs in one query.
//
// @created-by T023
// @modified-by phase-4-review
// @spec FR-015
func (s *Store) FindActiveDocsByHash(ctx context.Context, fileHash, name string) ([]DocRef, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT i.id, f.source_id, i.external_id, f.path
		 FROM source_files f JOIN items i ON i.id = f.item_id
		 WHERE f.file_hash = ? AND f.state = 'active' AND i.stale_at IS NULL
		 ORDER BY i.id`, fileHash)
	if err != nil {
		return nil, fmt.Errorf("store: find active docs by hash: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var same, other []DocRef
	for rows.Next() {
		var ref DocRef
		if err := rows.Scan(&ref.ItemID, &ref.SourceID, &ref.ExternalID, &ref.Path); err != nil {
			return nil, fmt.Errorf("store: scan active doc by hash: %w", err)
		}
		if path.Base(strings.ReplaceAll(ref.Path, `\`, "/")) == name {
			same = append(same, ref)
		} else {
			other = append(other, ref)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: find active docs by hash: %w", err)
	}
	return append(same, other...), nil
}

// DisableMarkdownSource disables the source, marks all its files gone and all its items stale.
// An item that is already stale keeps its earlier stale_at.
//
// It also deletes the warnings of the source: no collector runs for it any more, so nothing else
// would clear them.
//
// @created-by T023
// @modified-by T028
// @modified-by phase-7-review
// @spec FR-008
func (s *Store) DisableMarkdownSource(ctx context.Context, sourceID int64, at time.Time) error {
	if s.mode == ReadOnly {
		return ErrReadOnly
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: begin disable source: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `UPDATE sources SET enabled = 0 WHERE id = ?`, sourceID); err != nil {
		return fmt.Errorf("store: disable source %d: %w", sourceID, err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE source_files SET state = 'gone' WHERE source_id = ?`, sourceID); err != nil {
		return fmt.Errorf("store: mark files of source %d gone: %w", sourceID, err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE items SET stale_at = COALESCE(stale_at, ?) WHERE source_id = ?`,
		formatTime(at), sourceID); err != nil {
		return fmt.Errorf("store: mark items stale of source %d: %w", sourceID, err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM source_warnings WHERE source_id = ?`, sourceID); err != nil {
		return fmt.Errorf("store: clear warnings of source %d: %w", sourceID, err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: commit disable source: %w", err)
	}
	return nil
}

// FrontmatterErrors lists "path:line:col" of the active markdown files of the source whose
// item meta_json has a frontmatter_error, ordered by path. The path is the masked path.
//
// @created-by T037
// @spec FR-034
func (s *Store) FrontmatterErrors(ctx context.Context, sourceID int64) ([]string, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT f.path || ':' || json_extract(i.meta_json, '$.frontmatter_error')
		 FROM source_files f JOIN items i ON i.id = f.item_id
		 WHERE f.source_id = ? AND f.state = 'active'
		   AND json_extract(i.meta_json, '$.frontmatter_error') IS NOT NULL
		 ORDER BY f.path`, sourceID)
	if err != nil {
		return nil, fmt.Errorf("store: list frontmatter errors of source %d: %w", sourceID, err)
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			return nil, fmt.Errorf("store: scan frontmatter error: %w", err)
		}
		out = append(out, v)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list frontmatter errors of source %d: %w", sourceID, err)
	}
	return out, nil
}

// DocCounters are the status counters of one markdown source.
//
// @created-by T047
// @spec FR-029
type DocCounters struct {
	// Files is the number of active source files that have a content hash. A gone file is not
	// counted (data-model.md).
	Files int
	// Skipped and Errors come from the last full sync run of the source (0 before the first run).
	Skipped int
	Errors  int
	// StaleCards is the number of cards of the items that have stale_at.
	StaleCards int
}

// DocCounters reads the status counters of one markdown source in one read-only round. The
// skipped and error counters come from the last finished full run: a watcher run (a dirty pass)
// only counts the files it looked at, so it is left out. The run query follows
// idx_sync_runs_source_time (source_id, started_at) and stops at the first match.
//
// @created-by T047
// @modified-by phase-7-review
// @spec FR-029
func (s *Store) DocCounters(ctx context.Context, sourceID int64) (DocCounters, error) {
	var c DocCounters
	err := s.db.QueryRowContext(ctx,
		`WITH last AS (
			SELECT segments_skipped AS sk, parse_errors AS pe FROM sync_runs
			 WHERE source_id = ?1 AND finished_at IS NOT NULL AND trigger <> 'watcher'
			 ORDER BY started_at DESC, id DESC LIMIT 1)
		SELECT
			(SELECT COUNT(*) FROM source_files
			  WHERE source_id = ?1 AND state = 'active' AND file_hash IS NOT NULL),
			COALESCE((SELECT sk FROM last), 0),
			COALESCE((SELECT pe FROM last), 0),
			(SELECT COUNT(*) FROM cards c JOIN items i ON i.id = c.item_id
			  WHERE i.source_id = ?1 AND i.stale_at IS NOT NULL)`,
		sourceID).Scan(&c.Files, &c.Skipped, &c.Errors, &c.StaleCards)
	if err != nil {
		return DocCounters{}, fmt.Errorf("store: doc counters of source %d: %w", sourceID, err)
	}
	return c, nil
}
