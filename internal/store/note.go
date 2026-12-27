package store

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// manualSourceName is the name and kind of the one source that holds manual notes.
//
// @created-by T003
const manualSourceName = "manual"

// noteImportance is the card importance of a manual note.
//
// @created-by T003
const noteImportance = 4

// NoteRecord is one manual note ready to store. Project "" means no project.
// The caller masks the text and builds Key, Title, Summary, AtomsJSON and Keywords.
//
// @created-by T002
// @spec FR-001
type NoteRecord struct {
	Key       string // external_id of the item
	Project   string
	Type      string // card type: note or decision
	Title     string
	Summary   string
	AtomsJSON string
	Keywords  string
	Tags      []string
	At        time.Time
}

// NoteIDs is the result of storing a note.
//
// @created-by T002
// @spec FR-001
type NoteIDs struct {
	CardID    int64
	Duplicate bool // the same note was stored before; CardID is the existing card
}

// RecordNote stores one manual note in a single transaction: the manual source,
// the project (created when the slug is new), the item, the card, one topic
// entity per tag and the auto links. A repeated Key returns the existing card
// with Duplicate set and stores nothing.
//
// @created-by T003
// @spec FR-001
func (s *Store) RecordNote(ctx context.Context, rec NoteRecord) (NoteIDs, error) {
	if s.mode == ReadOnly {
		return NoteIDs{}, ErrReadOnly
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return NoteIDs{}, fmt.Errorf("store: begin note: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	sourceID, namespace, err := ensureSourceTx(ctx, tx, "manual", manualSourceName)
	if err != nil {
		return NoteIDs{}, err
	}
	var projectID *int64
	if slug := strings.TrimSpace(rec.Project); slug != "" {
		id, _, err := ensureProjectTx(ctx, tx, slug, slug, "")
		if err != nil {
			return NoteIDs{}, err
		}
		projectID = &id
	}
	it := Item{
		SourceID: sourceID, ExternalID: rec.Key, Kind: "note", ProjectID: projectID,
		Title: rec.Title, OccurredAt: rec.At,
	}
	if err := validateItem(&it); err != nil {
		return NoteIDs{}, err
	}
	res, err := tx.ExecContext(ctx,
		`INSERT INTO items(source_id, external_id, kind, project_id, title, url, author,
			meta_json, started_at, occurred_at)
		 VALUES (?, ?, ?, ?, NULLIF(?, ''), NULLIF(?, ''), NULLIF(?, ''), ?, ?, ?)
		 ON CONFLICT(source_id, external_id) DO NOTHING`, itemArgs(it)...)
	if err != nil {
		return NoteIDs{}, fmt.Errorf("store: insert note item: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		old, err := existingOutcomeTx(ctx, tx, sourceID, rec.Key)
		if err != nil {
			return NoteIDs{}, err
		}
		return NoteIDs{CardID: old.OutcomeCardID, Duplicate: true}, nil
	}
	itemID, err := res.LastInsertId()
	if err != nil {
		return NoteIDs{}, fmt.Errorf("store: note item id: %w", err)
	}

	c := Card{
		ItemID: itemID, ProjectID: projectID, Namespace: namespace, Type: rec.Type,
		Title: rec.Title, Summary: rec.Summary, Keywords: rec.Keywords, AtomsJSON: rec.AtomsJSON,
		Importance: noteImportance, OccurredAt: rec.At,
	}
	if err := validateCard(&c); err != nil {
		return NoteIDs{}, err
	}
	cardID, err := s.insertCardTx(ctx, tx, c)
	if err != nil {
		return NoteIDs{}, err
	}
	in := CardInput{Card: c}
	for _, tag := range rec.Tags {
		in.Entities = append(in.Entities, EntityInput{Kind: "topic", Name: tag})
	}
	// Like an outcome card, the note gets the project entities named in its
	// text, so the link rule can link a note without tags (FR-008).
	if projectID != nil {
		extra, err := projectEntitiesInTextTx(ctx, tx, *projectID, c.Title+" "+c.Summary)
		if err != nil {
			return NoteIDs{}, err
		}
		in.Entities = append(in.Entities, extra...)
	}
	if err := linkGraphTx(ctx, tx, []CardInput{in}, []int64{cardID}); err != nil {
		return NoteIDs{}, err
	}
	if err := tx.Commit(); err != nil {
		return NoteIDs{}, fmt.Errorf("store: commit note: %w", err)
	}
	return NoteIDs{CardID: cardID}, nil
}
