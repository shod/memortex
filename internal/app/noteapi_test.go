package app

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"path/filepath"
	"testing"
	"time"

	"github.com/shod/memortex/internal/api"
	"github.com/shod/memortex/internal/logging"
	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/internal/store/storetest"
	"github.com/shod/memortex/pkg/apiproto"
)

// TestNoteRecorderEvents records notes through the adapter. A new note
// publishes one card.created, a duplicate publishes none, and invalid input
// returns problems and publishes nothing.
//
// @created-by T013
// @spec FR-001
func TestNoteRecorderEvents(t *testing.T) {
	ctx := t.Context()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "memortex.db"), store.ReadWrite, storetest.WithInstance())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	hub := api.NewHub()
	sub, err := hub.Subscribe()
	if err != nil {
		t.Fatalf("Subscribe: %v", err)
	}
	defer hub.Unsubscribe(sub)
	rec := newNoteRecorder(st, hub, logging.New(io.Discard, slog.LevelInfo))

	req := apiproto.NoteRequest{Text: "Keep FTS5 only", Project: " Acme-Store "}
	first, problems, err := rec.RecordNote(ctx, req)
	if err != nil || len(problems) > 0 {
		t.Fatalf("first RecordNote = %+v, %v, %v", first, problems, err)
	}
	if first.Duplicate || first.CardID == 0 || first.Type != "note" || first.Project != "acme-store" {
		t.Fatalf("first answer = %+v, want a new note card for acme-store", first)
	}
	nctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	ev, err := sub.Next(nctx)
	cancel()
	if err != nil || ev.Name != apiproto.EventCardCreated {
		t.Fatalf("event = %+v, %v; want card.created", ev, err)
	}

	second, _, err := rec.RecordNote(ctx, req)
	if err != nil || !second.Duplicate || second.CardID != first.CardID {
		t.Fatalf("second RecordNote = %+v, %v; want the same card as duplicate", second, err)
	}
	if _, problems, _ := rec.RecordNote(ctx, apiproto.NoteRequest{Text: ""}); len(problems) == 0 {
		t.Error("empty text returned no problems")
	}
	short, cancel := context.WithTimeout(ctx, 100*time.Millisecond)
	defer cancel()
	if ev, err := sub.Next(short); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("extra event = %+v, %v; want none", ev, err)
	}
}
