package store

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

// ProfileSection is one parsed, redacted section of the profile file. It maps
// to one pinned "person" card (contracts/profile-file.md, Mapping to a card).
//
// @created-by T015
// @spec FR-062, FR-064
type ProfileSection struct {
	Title, Summary, Keywords string
}

// ProfileWriteResult counts what ReplaceProfileCards did to the profile cards.
//
// @created-by T016
// @spec FR-062, FR-064
type ProfileWriteResult struct{ Inserted, Updated, Deleted, Unchanged int }

// profileExternalID is the external ID of the profile item.
//
// @created-by T019
const profileExternalID = "profile.md"

// ProfileCards returns the pinned person cards of the profile item (source kind
// "manual", name "profile"), ordered by seq. No profile item gives an empty list.
//
// @created-by T016
// @modified-by T019
// @spec FR-062, FR-064
func (s *Store) ProfileCards(ctx context.Context) ([]Card, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT `+cardColumns+` FROM cards
		 WHERE item_id IN (
			SELECT i.id FROM items i JOIN sources src ON src.id = i.source_id
			WHERE src.kind = 'manual' AND src.name = 'profile' AND i.external_id = ?)
		 ORDER BY seq`, profileExternalID)
	if err != nil {
		return nil, fmt.Errorf("store: profile cards: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []Card
	for rows.Next() {
		c, err := scanCard(rows)
		if err != nil {
			return nil, fmt.Errorf("store: profile cards: %w", err)
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: profile cards: %w", err)
	}
	return out, nil
}

// profileCard builds the card of one profile section.
//
// @created-by T019
// @spec FR-062, FR-064
func profileCard(itemID int64, seq int, modTime time.Time, sec ProfileSection) Card {
	return Card{
		ItemID: itemID, Seq: seq, Namespace: defaultNamespace, Type: "person",
		Title: sec.Title, Summary: sec.Summary, Keywords: sec.Keywords,
		Importance: 3, Pinned: true, OccurredAt: modTime, Model: "profile", PromptVersion: 1,
	}
}

// ReplaceProfileCards writes the profile in one transaction: it upserts the item
// (external id "profile.md"), updates cards whose text changed (same id), inserts
// new positions, deletes cards with seq >= len(sections), and sets the item
// occurred_at. Cards with unchanged text keep occurred_at.
//
// @created-by T016
// @modified-by T019
// @spec FR-062, FR-064
func (s *Store) ReplaceProfileCards(
	ctx context.Context, sourceID int64, location string, modTime time.Time, sections []ProfileSection,
) (ProfileWriteResult, error) {
	if s.mode == ReadOnly {
		return ProfileWriteResult{}, ErrReadOnly
	}
	modTime = modTime.UTC()
	// Validate every section first, so a bad one fails before any write.
	for i, sec := range sections {
		c := profileCard(1, i, modTime, sec)
		if err := validateCard(&c); err != nil {
			return ProfileWriteResult{}, fmt.Errorf("store: profile section %d: %w", i, err)
		}
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return ProfileWriteResult{}, fmt.Errorf("store: begin profile write: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	itemID, _, err := upsertItemTx(ctx, tx, Item{
		SourceID: sourceID, ExternalID: profileExternalID, Kind: "note", Title: "Profile",
		URL: location, MetaJSON: "{}", OccurredAt: modTime,
	})
	if err != nil {
		return ProfileWriteResult{}, err
	}
	res, err := s.replaceProfileCardsTx(ctx, tx, itemID, modTime, sections)
	if err != nil {
		return ProfileWriteResult{}, err
	}
	if err := tx.Commit(); err != nil {
		return ProfileWriteResult{}, fmt.Errorf("store: commit profile write: %w", err)
	}
	return res, nil
}

// replaceProfileCardsTx syncs the cards of the profile item with the sections.
//
// @created-by T019
// @spec FR-062, FR-064
func (s *Store) replaceProfileCardsTx(
	ctx context.Context, tx *sql.Tx, itemID int64, modTime time.Time, sections []ProfileSection,
) (ProfileWriteResult, error) {
	existing, err := profileCardStateTx(ctx, tx, itemID)
	if err != nil {
		return ProfileWriteResult{}, err
	}

	var res ProfileWriteResult
	for i, sec := range sections {
		o, ok := existing[i]
		switch {
		case !ok:
			c := profileCard(itemID, i, modTime, sec)
			if err := validateCard(&c); err != nil {
				return ProfileWriteResult{}, err
			}
			if _, err := s.insertCardTx(ctx, tx, c); err != nil {
				return ProfileWriteResult{}, err
			}
			res.Inserted++
		case o.Title == sec.Title && o.Summary == sec.Summary && o.Keywords == sec.Keywords:
			res.Unchanged++
		default:
			if _, err := tx.ExecContext(ctx,
				`UPDATE cards SET title = ?, summary = ?, keywords = ?, occurred_at = ?,
					updated_at = strftime('%Y-%m-%dT%H:%M:%fZ','now')
				 WHERE id = ?`,
				sec.Title, sec.Summary, sec.Keywords, formatTime(modTime), o.ID); err != nil {
				return ProfileWriteResult{}, fmt.Errorf("store: update profile card %d: %w", o.ID, err)
			}
			res.Updated++
		}
	}
	del, err := tx.ExecContext(ctx,
		`DELETE FROM cards WHERE item_id = ? AND seq >= ?`, itemID, len(sections))
	if err != nil {
		return ProfileWriteResult{}, fmt.Errorf("store: delete profile cards: %w", err)
	}
	n, err := del.RowsAffected()
	if err != nil {
		return ProfileWriteResult{}, fmt.Errorf("store: delete profile cards: %w", err)
	}
	res.Deleted = int(n)
	return res, nil
}

// profileCardState is the stored text of one profile card.
//
// @created-by T019
type profileCardState struct {
	ID                       int64
	Title, Summary, Keywords string
}

// profileCardStateTx returns the stored cards of the item by seq.
//
// @created-by T019
// @spec FR-062, FR-064
func profileCardStateTx(ctx context.Context, tx *sql.Tx, itemID int64) (map[int]profileCardState, error) {
	rows, err := tx.QueryContext(ctx,
		`SELECT id, seq, title, summary, keywords FROM cards WHERE item_id = ?`, itemID)
	if err != nil {
		return nil, fmt.Errorf("store: read profile cards: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[int]profileCardState{}
	for rows.Next() {
		var (
			seq int
			o   profileCardState
		)
		if err := rows.Scan(&o.ID, &seq, &o.Title, &o.Summary, &o.Keywords); err != nil {
			return nil, fmt.Errorf("store: read profile cards: %w", err)
		}
		out[seq] = o
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: read profile cards: %w", err)
	}
	return out, nil
}
