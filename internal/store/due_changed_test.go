package store

import (
	"context"
	"testing"
	"time"
)

// dueChangedAt returns the ChangedAt of the due note with the item id, or fails the test.
func dueChangedAt(ctx context.Context, t *testing.T, s *Store, itemID int64) time.Time {
	t.Helper()
	notes, err := s.DueNotes(ctx, "all")
	if err != nil {
		t.Fatalf("DueNotes: %v", err)
	}
	for _, n := range notes {
		if n.ItemID == itemID {
			return n.ChangedAt
		}
	}
	t.Fatalf("item %d is not in DueNotes", itemID)
	return time.Time{}
}

// TestDueChangedAtKeepsOnMoveAndTouch checks research R2: a move and a file-time-only touch keep
// DueNote.ChangedAt, and an update with new text sets it to the new time.
//
// @created-by T023
func TestDueChangedAtKeepsOnMoveAndTouch(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	fm := map[string]any{"due": "2026-12-01"}
	changed := collectorBase
	ids := seedDueNotes(t, s, []dueSeed{
		{Path: "notes/move.md", Title: "Move", Frontmatter: fm, OccurredAt: changed},
		{Path: "notes/touch.md", Title: "Touch", Frontmatter: fm, OccurredAt: changed},
		{Path: "notes/edit.md", Title: "Edit", Frontmatter: fm, OccurredAt: changed},
	})
	moveID, touchID, editID := ids["notes/move.md"], ids["notes/touch.md"], ids["notes/edit.md"]

	var srcID int64
	if err := s.db.QueryRowContext(ctx, `SELECT source_id FROM items WHERE id = ?`, moveID).Scan(&srcID); err != nil {
		t.Fatalf("read source of item %d: %v", moveID, err)
	}

	t.Run("move keeps ChangedAt", func(t *testing.T) {
		if err := s.MoveDoc(ctx, moveID, srcID, "notes/moved.md", "", ""); err != nil {
			t.Fatalf("MoveDoc: %v", err)
		}
		if got := dueChangedAt(ctx, t, s, moveID); !got.Equal(changed) {
			t.Errorf("ChangedAt after MoveDoc = %v, want %v", got, changed)
		}
	})

	t.Run("touch keeps ChangedAt", func(t *testing.T) {
		// The collector touch path: the file bytes did not change, so it only stores the new
		// size and mtime through UpsertSourceFile.
		known, err := s.GetSourceFile(ctx, srcID, "notes/touch.md")
		if err != nil {
			t.Fatalf("GetSourceFile: %v", err)
		}
		mtime := changed.Add(48 * time.Hour).UTC()
		known.SizeBytes, known.MTime = known.SizeBytes+10, &mtime
		if _, err := s.UpsertSourceFile(ctx, known); err != nil {
			t.Fatalf("UpsertSourceFile: %v", err)
		}
		if got := dueChangedAt(ctx, t, s, touchID); !got.Equal(changed) {
			t.Errorf("ChangedAt after the touch = %v, want %v", got, changed)
		}
	})

	t.Run("new text sets ChangedAt", func(t *testing.T) {
		later := changed.Add(72 * time.Hour)
		res := applyDoc(ctx, t, s, DocUpdate{
			SourceID: srcID, ExternalID: itemExternalID(ctx, t, s, editID), Path: "notes/edit.md", Title: "Edit",
			MetaJSON: `{"frontmatter":{"due":"2026-12-01"}}`, OccurredAt: later,
			File: SourceFile{
				SourceID: srcID, Path: "notes/edit.md", SizeBytes: 80, State: "active",
				FileHash: "sha256:" + sha256Hex("edited"),
			},
			Parts: docParts("New text of notes/edit.md"),
		})
		if res.ItemID != editID || res.Added != 1 {
			t.Fatalf("ApplyDocUpdate result = %+v, want item %d with one added part", res, editID)
		}
		if got := dueChangedAt(ctx, t, s, editID); !got.Equal(later) {
			t.Errorf("ChangedAt after new text = %v, want %v", got, later)
		}
	})
}

// itemExternalID returns the external id of the item.
func itemExternalID(ctx context.Context, t *testing.T, s *Store, itemID int64) string {
	t.Helper()
	var ext string
	if err := s.db.QueryRowContext(ctx, `SELECT external_id FROM items WHERE id = ?`, itemID).Scan(&ext); err != nil {
		t.Fatalf("read external id of item %d: %v", itemID, err)
	}
	return ext
}
