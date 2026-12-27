package app

import (
	"io"
	"log/slog"
	"path/filepath"
	"testing"

	"github.com/shod/memortex/internal/api"
	"github.com/shod/memortex/internal/logging"
	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/internal/store/storetest"
	"github.com/shod/memortex/pkg/apiproto"
)

// TestLinkRejecterAdapter checks that the adapter calls the store: two cards
// without an automatic link give 0, and so does a missing card (the API maps 0 to 404).
//
// @created-by T026
// @spec FR-011
func TestLinkRejecterAdapter(t *testing.T) {
	ctx := t.Context()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "memortex.db"), store.ReadWrite, storetest.WithInstance())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	notes := newNoteRecorder(st, api.NewHub(), logging.New(io.Discard, slog.LevelInfo))
	var ids []int64
	for _, text := range []string{"Use REST", "Use gRPC"} {
		got, problems, nerr := notes.RecordNote(ctx, apiproto.NoteRequest{Text: text, Type: "decision"})
		if nerr != nil || len(problems) > 0 {
			t.Fatalf("record %q: %v %v", text, problems, nerr)
		}
		ids = append(ids, got.CardID)
	}
	rej := newLinkRejecter(st)

	n, err := rej.RejectLink(ctx, ids[0], ids[1])
	if err != nil || n != 0 {
		t.Errorf("RejectLink without links = %d, %v; want 0, nil", n, err)
	}
	// A missing card has no links, so the store changes nothing and returns 0.
	if n, err := rej.RejectLink(ctx, ids[0], 99999); err != nil || n != 0 {
		t.Errorf("RejectLink with a missing card = %d, %v; want 0, nil", n, err)
	}
}
