package example

import (
	"context"

	"github.com/shod/memortex/ext"
)

// cardsEvent is the event that the OnCardsStored hook publishes.
const cardsEvent = "example.cards"

// onCardsStored publishes the number of new cards. A hook is a wake signal: the core gives no
// delivery guarantee, so the example only counts what it gets.
//
// @created-by T024
func (m *module) onCardsStored(_ context.Context, e ext.CardsStored) {
	ref := m.daemon.Load()
	if ref == nil {
		return
	}
	ref.d.Publish(cardsEvent, map[string]int{"cards": len(e.CardIDs)})
}

// onNoteStored copies the stored text of a note into the notes of the module. The core gives
// the stored text, so a secret is already masked.
//
// @created-by T024
func (m *module) onNoteStored(ctx context.Context, e ext.NoteStored) {
	ref := m.daemon.Load()
	if ref == nil {
		return
	}
	// An error is not logged here: the core logs a fixed line only when a hook panics, and
	// the example has nothing to retry.
	_ = ref.d.Write(ctx, func(tx ext.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO example_notes (card_id, text) VALUES (?, ?)`, e.CardID, e.Text)
		return err
	})
}
