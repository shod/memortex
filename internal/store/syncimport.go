package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// importChunkSize is the number of cards that one import transaction writes (research R9).
//
// @created-by T028
const importChunkSize = 500

// syncSourceKind is the source kind of the cards of one foreign instance.
//
// @created-by T028
const syncSourceKind = "brain_sync"

// ImportInstance names the foreign instance whose notes a batch carries. The ID
// is the origin of every card in the batch.
//
// @created-by T021
// @spec FR-006
type ImportInstance struct {
	ID     string // instance id (26 Crockford base32 characters)
	Name   string // name from the instance folder header
	Folder string // instance folder name in the sync folder
}

// ImportProject is the project of an imported card. The import finds it by Slug
// and creates it with Name when it is missing.
//
// @created-by T021
// @spec FR-012
type ImportProject struct {
	Slug string
	Name string
}

// ImportEntity is one entity of an imported card. The import upserts it by
// (Kind, normalized Name).
//
// @created-by T021
// @spec FR-012
type ImportEntity struct {
	Kind string
	Name string
}

// ImportLink is one manual outgoing link of an imported card. The target is
// the card (UID, Origin); a target that is not here yet becomes a pending link.
//
// @created-by T021
// @spec FR-012
type ImportLink struct {
	Relation string
	UID      string
	Origin   string
}

// ImportCard is one card read from a foreign note. The origin is the batch
// instance. Hash is the SHA-256 of the whole note file (frontmatter and body);
// it goes to cards.sync_hash.
//
// @created-by T021
// @spec FR-006
type ImportCard struct {
	UID        string
	OccurredAt time.Time
	Type       string
	Namespace  string
	Title      string
	Summary    string
	Keywords   string
	Questions  string
	AtomsJSON  string
	AtomsText  string
	Importance int
	Pinned     bool
	Project    *ImportProject // nil for a card without a project
	Entities   []ImportEntity
	Links      []ImportLink
	Hash       string
	RelPath    string // slash path of the note inside the instance folder
}

// SyncFile is the import state of one file of a foreign instance folder.
// UID is empty for a tombstone.
//
// @created-by T021
// @spec FR-011
type SyncFile struct {
	InstanceID string
	RelPath    string
	Size       int64
	MTime      time.Time
	Hash       string
	UID        string
}

// ImportBatch is the content of one foreign instance folder to apply.
//
// @created-by T021
// @spec FR-006
type ImportBatch struct {
	Instance ImportInstance
	Cards    []ImportCard
	Files    []SyncFile
	// Tombstones are the deletion markers of the instance folder. ApplyImport
	// deletes the matching cards and records the pairs (research R8).
	//
	// @created-by T036
	// @spec FR-018
	Tombstones []ImportTombstone
}

// ImportTombstone is one deletion marker read from tombstones/<uid>.json.
//
// @created-by T036
// @spec FR-018
type ImportTombstone struct {
	Origin    string
	UID       string
	DeletedAt time.Time
}

// ImportReport counts what ApplyImport did. A card of the own instance is
// counted in Refused and is not written.
//
// @created-by T021
// @spec FR-011
type ImportReport struct {
	Created   int
	Updated   int
	Unchanged int
	Refused   int
	// Blocked counts the late notes of cards that a tombstone deleted. They are
	// skipped and not inserted again (the "skipped" count of FR-020).
	//
	// @spec FR-018, FR-020
	Blocked int
	// Deleted counts the cards that a tombstone removed. A tombstone for a card
	// that is not here is only recorded and is not counted.
	//
	// @created-by T041
	// @spec FR-018
	Deleted int
	// Invalid counts cards that failed the card rules. They are skipped, and
	// their file rows are not stored, so the files are read again next time.
	Invalid int
}

// importCardValid reports whether an imported card passes the card rules. It
// runs before any write, so an invalid card never reaches a transaction.
//
// @created-by T033
// @spec FR-015
func importCardValid(c ImportCard) bool {
	card := Card{
		ItemID: 1, Namespace: c.Namespace, Type: c.Type, Title: c.Title, Summary: c.Summary,
		Importance: c.Importance, OccurredAt: c.OccurredAt,
	}
	return validateCard(&card) == nil
}

// dropInvalid removes the invalid cards of a batch and the file rows of their
// notes. It returns the batch and the number of removed cards.
//
// @created-by T033
// @spec FR-015
func dropInvalid(b ImportBatch) (ImportBatch, int) {
	bad := map[string]bool{}
	cards := make([]ImportCard, 0, len(b.Cards))
	for _, c := range b.Cards {
		if importCardValid(c) {
			cards = append(cards, c)
		} else {
			bad[c.RelPath] = true
		}
	}
	if len(bad) == 0 {
		return b, 0
	}
	files := make([]SyncFile, 0, len(b.Files))
	for _, f := range b.Files {
		if !bad[f.RelPath] {
			files = append(files, f)
		}
	}
	removed := len(b.Cards) - len(cards)
	b.Cards, b.Files = cards, files
	return b, removed
}

// ApplyImport writes the cards of one foreign instance (research R9) in chunks of
// importChunkSize cards, one transaction per chunk. A batch of the own instance is
// refused: nothing is written and every card is counted in Refused.
//
// The import never touches segments, the queue or llm_calls (FR-010). The text of a
// card is redacted before it reaches this method.
//
// @created-by T028
// A card that fails the card rules is skipped and counted in Invalid; the rest
// of the batch is still imported (FR-015).
//
// The tombstones of the batch go with the first chunk and run before its cards
// (research R8).
//
// @modified-by T033
// @modified-by T041
// @spec FR-006, FR-010, FR-011, FR-015, FR-018
func (s *Store) ApplyImport(ctx context.Context, b ImportBatch) (ImportReport, error) {
	if s.mode == ReadOnly {
		return ImportReport{}, ErrReadOnly
	}
	if s.instanceID != "" && b.Instance.ID == s.instanceID {
		return ImportReport{Refused: len(b.Cards)}, nil
	}
	b, invalid := dropInvalid(b)
	rep := ImportReport{Invalid: invalid}
	cards, files, tombs := b.Cards, b.Files, b.Tombstones
	for first := true; first || len(cards) > 0 || len(files) > 0; first = false {
		n := min(importChunkSize, len(cards))
		chunk := ImportBatch{Instance: b.Instance, Cards: cards[:n], Tombstones: tombs}
		tombs = nil
		cards = cards[n:]
		if len(cards) == 0 { // the files go with the last chunk
			chunk.Files, files = files, nil
		}
		part, err := s.applyImportChunk(ctx, chunk)
		if err != nil {
			return rep, err
		}
		rep.Created += part.Created
		rep.Updated += part.Updated
		rep.Unchanged += part.Unchanged
		rep.Blocked += part.Blocked
		rep.Deleted += part.Deleted
	}
	return rep, nil
}

// applyImportChunk writes one chunk of cards and the files of the batch in one transaction.
//
// @created-by T028
// @modified-by T003
// @spec FR-006, FR-011
func (s *Store) applyImportChunk(ctx context.Context, b ImportBatch) (ImportReport, error) {
	tx, done, err := s.beginTimed(ctx, opImportChunk)
	if err != nil {
		return ImportReport{}, fmt.Errorf("store: begin import: %w", err)
	}
	defer done()

	if _, err := tx.ExecContext(ctx,
		`INSERT INTO sync_instances(id, name, folder, last_seen_at) VALUES (?, ?, ?, ?)
		 ON CONFLICT(id) DO UPDATE SET name = excluded.name, folder = excluded.folder,
			last_seen_at = excluded.last_seen_at`,
		b.Instance.ID, b.Instance.Name, b.Instance.Folder, formatTime(s.now())); err != nil {
		return ImportReport{}, fmt.Errorf("store: upsert sync instance %s: %w", b.Instance.ID, err)
	}

	var rep ImportReport
	for _, t := range b.Tombstones {
		if t.Origin != b.Instance.ID || t.UID == "" {
			continue // a tombstone of another origin is never applied
		}
		deleted, err := applyTombstoneTx(ctx, tx, t)
		if err != nil {
			return ImportReport{}, err
		}
		if deleted {
			rep.Deleted++
		}
	}
	if len(b.Cards) > 0 {
		sourceID, err := upsertSyncSourceTx(ctx, tx, b.Instance.ID)
		if err != nil {
			return ImportReport{}, err
		}
		for _, c := range b.Cards {
			res, err := importCardTx(ctx, tx, sourceID, b.Instance.ID, c)
			if err != nil {
				return ImportReport{}, err
			}
			switch res {
			case importCreated:
				rep.Created++
			case importUpdated:
				rep.Updated++
			case importBlocked:
				rep.Blocked++
			default:
				rep.Unchanged++
			}
		}
		if err := resolvePendingLinksTx(ctx, tx); err != nil {
			return ImportReport{}, err
		}
	}
	for _, f := range b.Files {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO sync_files(instance_id, rel_path, size, mtime, hash, uid)
			 VALUES (?, ?, ?, ?, ?, NULLIF(?, ''))
			 ON CONFLICT(instance_id, rel_path) DO UPDATE SET size = excluded.size,
				mtime = excluded.mtime, hash = excluded.hash, uid = excluded.uid`,
			b.Instance.ID, f.RelPath, f.Size, f.MTime.UTC().Format(time.RFC3339Nano), f.Hash, f.UID); err != nil {
			return ImportReport{}, fmt.Errorf("store: upsert sync file %q: %w", f.RelPath, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return ImportReport{}, fmt.Errorf("store: commit import: %w", err)
	}
	return rep, nil
}

// applyTombstoneTx deletes the card (origin, uid) with its item, links, entity
// links, pending links and file rows, and records the pair in sync_tombstones.
// It reports whether a card was deleted. The foreign-owner guard of DeleteCard
// does not apply: the origin itself deleted the card. The FTS rows follow the
// card through its delete trigger.
//
// @created-by T041
// @spec FR-018
func applyTombstoneTx(ctx context.Context, tx *sql.Tx, t ImportTombstone) (bool, error) {
	if _, err := tx.ExecContext(ctx,
		`INSERT OR IGNORE INTO sync_tombstones(origin, uid, deleted_at) VALUES (?, ?, ?)`,
		t.Origin, t.UID, formatTime(t.DeletedAt)); err != nil {
		return false, fmt.Errorf("store: record tombstone %s: %w", t.UID, err)
	}
	var cardID, itemID int64
	err := tx.QueryRowContext(ctx, `SELECT id, item_id FROM cards WHERE origin = ? AND uid = ?`,
		t.Origin, t.UID).Scan(&cardID, &itemID)
	deleted := true
	switch {
	case errors.Is(err, sql.ErrNoRows):
		deleted = false
	case err != nil:
		return false, fmt.Errorf("store: find tombstoned card %s: %w", t.UID, err)
	}
	if deleted {
		// card_links and card_entities go with the card (ON DELETE CASCADE).
		if _, err := tx.ExecContext(ctx, `DELETE FROM cards WHERE id = ?`, cardID); err != nil {
			return false, fmt.Errorf("store: delete tombstoned card %s: %w", t.UID, err)
		}
		if _, err := tx.ExecContext(ctx,
			`DELETE FROM items WHERE id = ? AND NOT EXISTS (SELECT 1 FROM cards WHERE item_id = items.id)`,
			itemID); err != nil {
			return false, fmt.Errorf("store: delete item of tombstoned card %s: %w", t.UID, err)
		}
	}
	if _, err := tx.ExecContext(ctx,
		`DELETE FROM sync_pending_links
		 WHERE (src_origin = ? AND src_uid = ?) OR (dst_origin = ? AND dst_uid = ?)`,
		t.Origin, t.UID, t.Origin, t.UID); err != nil {
		return false, fmt.Errorf("store: clear pending links of tombstoned card %s: %w", t.UID, err)
	}
	if _, err := tx.ExecContext(ctx,
		`DELETE FROM sync_files WHERE instance_id = ? AND uid = ?`, t.Origin, t.UID); err != nil {
		return false, fmt.Errorf("store: clear files of tombstoned card %s: %w", t.UID, err)
	}
	return deleted, nil
}

// importResult is what the import did with one card.
//
// @created-by T028
type importResult int

const (
	importUnchanged importResult = iota
	importBlocked
	importCreated
	importUpdated
)

// upsertSyncSourceTx returns the ID of the source of one foreign instance and
// creates it when it is missing.
//
// @created-by T028
// @spec FR-006
func upsertSyncSourceTx(ctx context.Context, tx *sql.Tx, instanceID string) (int64, error) {
	var id int64
	err := tx.QueryRowContext(ctx,
		`INSERT INTO sources(kind, name, namespace, config_json, enabled, sync_interval_s)
		 VALUES (?, ?, ?, '{}', 1, ?)
		 ON CONFLICT(name) DO UPDATE SET kind = excluded.kind
		 RETURNING id`,
		syncSourceKind, "sync:"+instanceID, defaultNamespace, defaultSyncIntervalS).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("store: upsert sync source %s: %w", instanceID, err)
	}
	return id, nil
}

// importCardTx writes one foreign card: the item, the card, its entities, its
// automatic links and its manual links.
//
// @created-by T028
// @spec FR-006, FR-011, FR-012
func importCardTx(ctx context.Context, tx *sql.Tx, sourceID int64, origin string, c ImportCard) (importResult, error) {
	var (
		cardID   int64
		oldHash  sql.NullString
		existing = true
	)
	err := tx.QueryRowContext(ctx, `SELECT id, sync_hash FROM cards WHERE origin = ? AND uid = ?`,
		origin, c.UID).Scan(&cardID, &oldHash)
	if errors.Is(err, sql.ErrNoRows) {
		existing = false
	} else if err != nil {
		return 0, fmt.Errorf("store: find imported card %s: %w", c.UID, err)
	}
	if existing && oldHash.Valid && oldHash.String == c.Hash {
		return importUnchanged, nil
	}
	if !existing {
		var dead int
		err := tx.QueryRowContext(ctx, `SELECT 1 FROM sync_tombstones WHERE origin = ? AND uid = ?`,
			origin, c.UID).Scan(&dead)
		if err == nil {
			return importBlocked, nil // a deleted card is never inserted again
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return 0, fmt.Errorf("store: check tombstone %s: %w", c.UID, err)
		}
	}

	var projectID *int64
	if c.Project != nil && c.Project.Slug != "" {
		id, err := importProjectTx(ctx, tx, *c.Project, c.Namespace)
		if err != nil {
			return 0, err
		}
		projectID = &id
	}
	itemID, _, err := upsertItemTx(ctx, tx, Item{
		SourceID: sourceID, ExternalID: c.UID, Kind: "card", ProjectID: projectID,
		Title: c.Title, MetaJSON: "{}", OccurredAt: c.OccurredAt,
	})
	if err != nil {
		return 0, err
	}
	card := Card{
		ItemID: itemID, ProjectID: projectID, Namespace: c.Namespace, Type: c.Type, Title: c.Title,
		Summary: c.Summary, Keywords: c.Keywords, Questions: c.Questions, AtomsJSON: c.AtomsJSON,
		AtomsText: c.AtomsText, Importance: c.Importance, Pinned: c.Pinned, OccurredAt: c.OccurredAt,
		UID: c.UID, Origin: origin, SyncHash: c.Hash,
	}
	if err := validateCard(&card); err != nil {
		return 0, fmt.Errorf("store: imported card %s: %w", c.UID, err)
	}

	result := importUpdated
	if existing {
		_, err = tx.ExecContext(ctx,
			`UPDATE cards SET item_id = ?, project_id = ?, namespace = ?, card_type = ?, title = ?,
				summary = ?, keywords = ?, questions = ?, atoms_json = ?, atoms_text = ?, importance = ?,
				pinned = ?, occurred_at = ?, sync_hash = ?,
				updated_at = strftime('%Y-%m-%dT%H:%M:%fZ','now')
			 WHERE id = ?`,
			card.ItemID, nullInt64(card.ProjectID), card.Namespace, card.Type, card.Title, card.Summary,
			card.Keywords, card.Questions, atomsJSONOrDefault(card.AtomsJSON), card.AtomsText,
			card.Importance, boolToInt(card.Pinned), formatTime(card.OccurredAt), card.SyncHash, cardID)
		if err != nil {
			return 0, fmt.Errorf("store: update imported card %s: %w", c.UID, err)
		}
	} else {
		res, err := tx.ExecContext(ctx, insertCardSQL, insertCardArgs(card)...)
		if err != nil {
			return 0, fmt.Errorf("store: insert imported card %s: %w", c.UID, err)
		}
		if cardID, err = res.LastInsertId(); err != nil {
			return 0, fmt.Errorf("store: imported card id %s: %w", c.UID, err)
		}
		result = importCreated
	}

	if err := replaceImportedEntitiesTx(ctx, tx, cardID, c.Entities); err != nil {
		return 0, err
	}
	// The automatic links follow the new entities: delete them and build them again.
	if _, err := tx.ExecContext(ctx,
		`DELETE FROM card_links WHERE origin = 'auto' AND (src_card_id = ? OR dst_card_id = ?)`,
		cardID, cardID); err != nil {
		return 0, fmt.Errorf("store: delete auto links of card %d: %w", cardID, err)
	}
	if err := autoLinkCardTx(ctx, tx, cardID); err != nil {
		return 0, err
	}
	if err := replaceImportedLinksTx(ctx, tx, cardID, origin, c); err != nil {
		return 0, err
	}
	return result, nil
}

// importProjectTx finds the project by slug or creates it with the name of the note
// and the namespace of the card (FR-012). An existing project is not changed.
//
// @created-by T028
// @spec FR-012
func importProjectTx(ctx context.Context, tx *sql.Tx, p ImportProject, namespace string) (int64, error) {
	name := p.Name
	if name == "" {
		name = p.Slug
	}
	id, created, err := ensureProjectTx(ctx, tx, p.Slug, name, "")
	if err != nil {
		return 0, err
	}
	if created && namespace != "" && namespace != defaultNamespace {
		if _, err := tx.ExecContext(ctx, `UPDATE projects SET namespace = ? WHERE id = ?`, namespace, id); err != nil {
			return 0, fmt.Errorf("store: set namespace of project %q: %w", p.Slug, err)
		}
	}
	return id, nil
}

// replaceImportedEntitiesTx replaces the entity links of a card. An entity with an
// unknown kind or an empty name is skipped.
//
// @created-by T028
// @spec FR-012
func replaceImportedEntitiesTx(ctx context.Context, tx *sql.Tx, cardID int64, ents []ImportEntity) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM card_entities WHERE card_id = ?`, cardID); err != nil {
		return fmt.Errorf("store: clear entities of card %d: %w", cardID, err)
	}
	for _, e := range ents {
		if !entityKinds[e.Kind] || normalizeEntityName(e.Name) == "" {
			continue
		}
		id, err := upsertEntity(ctx, tx, Entity{Kind: e.Kind, Name: e.Name})
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT OR IGNORE INTO card_entities(card_id, entity_id) VALUES (?, ?)`, cardID, id); err != nil {
			return fmt.Errorf("store: link card %d to entity %d: %w", cardID, id, err)
		}
		if err := demoteEntityForCard(ctx, tx, cardID, id); err != nil {
			return err
		}
	}
	return nil
}

// replaceImportedLinksTx replaces the manual links whose source is the card. Every
// link goes to sync_pending_links first; resolvePendingLinksTx turns it into a card
// link when the target card is here.
//
// @created-by T028
// @spec FR-012
func replaceImportedLinksTx(ctx context.Context, tx *sql.Tx, cardID int64, origin string, c ImportCard) error {
	if _, err := tx.ExecContext(ctx,
		`DELETE FROM card_links WHERE src_card_id = ? AND origin = 'manual'`, cardID); err != nil {
		return fmt.Errorf("store: clear manual links of card %d: %w", cardID, err)
	}
	if _, err := tx.ExecContext(ctx,
		`DELETE FROM sync_pending_links WHERE src_origin = ? AND src_uid = ?`, origin, c.UID); err != nil {
		return fmt.Errorf("store: clear pending links of card %s: %w", c.UID, err)
	}
	for _, l := range c.Links {
		if !cardLinkRelations[l.Relation] || l.UID == "" || l.Origin == "" {
			continue
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT OR IGNORE INTO sync_pending_links(src_origin, src_uid, dst_origin, dst_uid, relation)
			 VALUES (?, ?, ?, ?, ?)`, origin, c.UID, l.Origin, l.UID, l.Relation); err != nil {
			return fmt.Errorf("store: save pending link of card %s: %w", c.UID, err)
		}
	}
	return nil
}

// resolvePendingLinksTx turns every pending link whose two cards exist into a manual
// card link and deletes the pending row. It also drops pending links whose target
// is in sync_tombstones.
//
// @created-by T028
// @modified-by T042
// @spec FR-012
func resolvePendingLinksTx(ctx context.Context, tx *sql.Tx) error {
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO card_links(src_card_id, dst_card_id, relation, weight, origin)
		 SELECT s.id, d.id, p.relation, 1.0, 'manual'
		 FROM sync_pending_links p
		 JOIN cards s ON s.origin = p.src_origin AND s.uid = p.src_uid
		 JOIN cards d ON d.origin = p.dst_origin AND d.uid = p.dst_uid
		 WHERE s.id <> d.id
		 ON CONFLICT(src_card_id, dst_card_id, relation) DO UPDATE SET
			weight = excluded.weight,
			origin = 'manual'`); err != nil {
		return fmt.Errorf("store: resolve pending links: %w", err)
	}
	// The resolved links get their scope from their two cards (FR-016).
	if _, err := tx.ExecContext(ctx,
		`UPDATE card_links SET scope = `+linkScopeExpr+`
		 WHERE origin = 'manual' AND scope <> `+linkScopeExpr+`
		   AND EXISTS (SELECT 1 FROM sync_pending_links p
			 JOIN cards s ON s.origin = p.src_origin AND s.uid = p.src_uid
			 JOIN cards d ON d.origin = p.dst_origin AND d.uid = p.dst_uid
			 WHERE s.id = card_links.src_card_id AND d.id = card_links.dst_card_id
			   AND p.relation = card_links.relation)`); err != nil {
		return fmt.Errorf("store: set scope of resolved links: %w", err)
	}
	if _, err := tx.ExecContext(ctx,
		`DELETE FROM sync_pending_links
		 WHERE EXISTS (SELECT 1 FROM cards d WHERE d.origin = dst_origin AND d.uid = dst_uid)
		   AND EXISTS (SELECT 1 FROM cards s WHERE s.origin = src_origin AND s.uid = src_uid)`); err != nil {
		return fmt.Errorf("store: delete resolved pending links: %w", err)
	}
	// A target that its origin deleted never arrives: drop the pending row.
	if _, err := tx.ExecContext(ctx,
		`DELETE FROM sync_pending_links
		 WHERE EXISTS (SELECT 1 FROM sync_tombstones t WHERE t.origin = dst_origin AND t.uid = dst_uid)`); err != nil {
		return fmt.Errorf("store: drop pending links of tombstoned targets: %w", err)
	}
	return nil
}

// SyncFileStates returns the import state of the files of one foreign
// instance, keyed by the relative path. An unknown instance gives an empty map.
//
// @created-by T028
// @spec FR-011
func (s *Store) SyncFileStates(ctx context.Context, instanceID string) (map[string]SyncFile, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT rel_path, size, mtime, hash, COALESCE(uid, '') FROM sync_files WHERE instance_id = ?`, instanceID)
	if err != nil {
		return nil, fmt.Errorf("store: read sync files of %s: %w", instanceID, err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string]SyncFile{}
	for rows.Next() {
		f := SyncFile{InstanceID: instanceID}
		var mtime string
		if err := rows.Scan(&f.RelPath, &f.Size, &mtime, &f.Hash, &f.UID); err != nil {
			return nil, fmt.Errorf("store: scan sync file: %w", err)
		}
		t, err := time.Parse(time.RFC3339Nano, mtime)
		if err != nil {
			return nil, fmt.Errorf("store: parse sync file time %q: %w", mtime, err)
		}
		f.MTime = t.UTC()
		out[f.RelPath] = f
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: read sync files of %s: %w", instanceID, err)
	}
	return out, nil
}
