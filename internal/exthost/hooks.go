package exthost

import (
	"context"
	"log/slog"

	"github.com/shod/memortex/ext"
)

// Hooks calls the card and note hooks of the enabled modules. The app builds it once, after
// Prepare, and calls it after the data is committed. A nil *Hooks does nothing.
//
// @created-by T024
// @spec FR-026c
type Hooks struct {
	modules []hookModule
	cards   ext.CardReader
	log     *slog.Logger
}

// hookModule holds the hooks of one module.
type hookModule struct {
	name    string
	onCards []func(ctx context.Context, e ext.CardsStored)
	onNote  []func(ctx context.Context, e ext.NoteStored)
}

// Hooks returns the hook caller of the enabled modules. It returns nil when no module has a
// card or note hook.
//
// @created-by T024
// @spec FR-026c
func (h *Host) Hooks(deps DaemonDeps) *Hooks {
	if h == nil {
		return nil
	}
	k := &Hooks{cards: cardReader{st: deps.Store}, log: deps.Logger}
	if k.log == nil {
		k.log = slog.New(slog.DiscardHandler)
	}
	for _, it := range h.modules {
		if len(it.OnCardsStored) == 0 && len(it.OnNoteStored) == 0 {
			continue
		}
		k.modules = append(k.modules, hookModule{name: it.Module, onCards: it.OnCardsStored, onNote: it.OnNoteStored})
	}
	if len(k.modules) == 0 {
		return nil
	}
	return k
}

// CardsStored calls OnCardsStored of each module with the ids of the committed cards. A panic
// of a hook gives one fixed log line with the module name; it never reaches the caller.
//
// @created-by T024
// @spec FR-026c
func (k *Hooks) CardsStored(ctx context.Context, ids []int64) {
	if k == nil || len(ids) == 0 {
		return
	}
	for _, m := range k.modules {
		for _, fn := range m.onCards {
			k.call(ctx, m.name, "OnCardsStored", func() { fn(ctx, ext.CardsStored{CardIDs: append([]int64(nil), ids...)}) })
		}
	}
}

// NoteStored calls OnNoteStored of each module for a committed note. It reads the card from
// the store, so the text is the stored (masked) text and never the request text. A card that
// cannot be read gives one fixed log line and no hook call.
//
// @created-by T024
// @spec FR-026c
func (k *Hooks) NoteStored(ctx context.Context, cardID int64) {
	if k == nil {
		return
	}
	hasNote := false
	for _, m := range k.modules {
		hasNote = hasNote || len(m.onNote) > 0
	}
	if !hasNote {
		return
	}
	cards, err := k.cards.ByIDs(ctx, []int64{cardID})
	if err != nil || len(cards) != 1 {
		k.log.WarnContext(ctx, "module note hooks skipped: the stored note cannot be read")
		return
	}
	c := cards[0]
	e := ext.NoteStored{CardID: c.ID, Title: c.Title, Text: c.Summary, Project: c.Project, Scope: c.Scope}
	for _, m := range k.modules {
		for _, fn := range m.onNote {
			k.call(ctx, m.name, "OnNoteStored", func() { fn(ctx, e) })
		}
	}
}

// call runs one hook and recovers from a panic. The log line has the module name and the hook
// name; the panic value stays out of the log.
func (k *Hooks) call(ctx context.Context, module, hook string, fn func()) {
	defer func() {
		if recover() != nil {
			k.log.ErrorContext(ctx, "module hook panicked", "module", module, "hook", hook)
		}
	}()
	fn()
}
