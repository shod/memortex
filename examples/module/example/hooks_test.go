package example_test

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/shod/memortex-example-module/example"
	"github.com/shod/memortex/ext"
	"github.com/shod/memortex/ext/exttest"
	"github.com/shod/memortex/pkg/apiproto"
)

// hookProbe is a test module whose hooks record what they get and can panic.
type hookProbe struct {
	mu    sync.Mutex
	cards [][]int64
	notes []ext.NoteStored
	// panicNote and panicCards make the hook panic after it records its data.
	panicNote, panicCards string
}

func newHookProbe() *hookProbe { return &hookProbe{} }

func (*hookProbe) Name() string { return "probe" }

func (m *hookProbe) Register(r *ext.Registry) error {
	r.OnCardsStored(func(_ context.Context, e ext.CardsStored) {
		m.mu.Lock()
		m.cards = append(m.cards, slices.Clone(e.CardIDs))
		m.mu.Unlock()
		if m.panicCards != "" {
			panic(m.panicCards)
		}
	})
	r.OnNoteStored(func(_ context.Context, e ext.NoteStored) {
		m.mu.Lock()
		m.notes = append(m.notes, e)
		m.mu.Unlock()
		if m.panicNote != "" {
			panic(m.panicNote)
		}
	})
	return nil
}

// seenCards returns the card ids of all OnCardsStored calls, in one list.
func (m *hookProbe) seenCards() []int64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	var all []int64
	for _, ids := range m.cards {
		all = append(all, ids...)
	}
	return all
}

// seenNotes returns a copy of the OnNoteStored payloads.
func (m *hookProbe) seenNotes() []ext.NoteStored {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.notes)
}

// listExampleNotes reads GET /example/notes of the example module.
func listExampleNotes(t *testing.T, kit *exttest.Kit) []struct {
	CardID int64  `json:"card_id"`
	Text   string `json:"text"`
} {
	t.Helper()
	var out struct {
		Notes []struct {
			CardID int64  `json:"card_id"`
			Text   string `json:"text"`
		} `json:"notes"`
	}
	if err := kit.API().Do(t.Context(), http.MethodGet, "/example/notes", nil, nil, &out); err != nil {
		t.Fatalf("GET /example/notes: %v", err)
	}
	return out.Notes
}

// TestNoteHookGetsMaskedText checks that OnNoteStored of the example module gets the card id
// and the stored (masked) text of a note: the marker is there and the secret is not, in the
// notes of the module and in the log.
//
// @created-by T024
// @spec FR-026c
func TestNoteHookGetsMaskedText(t *testing.T) {
	kit := exttest.Start(t, exttest.Options{Modules: []ext.Module{example.New()}})
	secret := "sk-" + "ant-" + strings.Repeat("A1b2", 6)

	id := kit.RecordNote(exttest.Note{Text: "the key is " + secret + " for the test"})

	notes := listExampleNotes(t, kit)
	if len(notes) != 1 || notes[0].CardID != id {
		t.Fatalf("notes = %+v, want one note of card %d", notes, id)
	}
	if !strings.Contains(notes[0].Text, "[REDACTED:") {
		t.Fatalf("hook text = %q, want the redact marker", notes[0].Text)
	}
	if strings.Contains(notes[0].Text, secret) || strings.Contains(kit.Log(), secret) {
		t.Fatalf("the secret reached the hook text or the log: %q", notes[0].Text)
	}
}

// TestNoteHookPayload checks the fields of NoteStored: the card id, the title, the masked
// text, the project and the scope.
//
// @created-by T024
// @spec FR-026c
func TestNoteHookPayload(t *testing.T) {
	probe := newHookProbe()
	kit := exttest.Start(t, exttest.Options{Modules: []ext.Module{probe}})
	secret := "sk-" + "ant-" + strings.Repeat("A1b2", 6)

	id := kit.RecordNote(exttest.Note{Text: "token " + secret, Project: "Demo"})

	notes := probe.seenNotes()
	if len(notes) != 1 {
		t.Fatalf("OnNoteStored calls = %d, want 1", len(notes))
	}
	got := notes[0]
	if got.CardID != id || got.Project != "demo" || got.Scope == "" || got.Title == "" {
		t.Fatalf("payload = %+v, want card %d, project demo, a scope and a title", got, id)
	}
	if strings.Contains(got.Text, secret) || !strings.Contains(got.Text, "[REDACTED:") {
		t.Fatalf("payload text = %q, want the masked text", got.Text)
	}
	// A note is a card too: OnCardsStored gets its id.
	if !slices.Contains(probe.seenCards(), id) {
		t.Fatalf("OnCardsStored ids = %v, want %d", probe.seenCards(), id)
	}
}

// TestCardsHookViaOutcome checks that OnCardsStored gets the ids of the cards that
// POST /outcomes stores. Kit.SeedCards writes through the store and never reaches a wake
// call, so this test uses POST /outcomes (the other path that the task allows).
//
// @created-by T024
// @spec FR-026c
func TestCardsHookViaOutcome(t *testing.T) {
	probe := newHookProbe()
	kit := exttest.Start(t, exttest.Options{Modules: []ext.Module{probe}})

	ans, err := kit.API().RecordOutcome(t.Context(), apiproto.OutcomeRequest{
		Project: "demo", Summary: "We chose the small kit",
		Decisions: []apiproto.OutcomeDecision{{Text: "Keep the kit small"}},
	})
	if err != nil {
		t.Fatalf("POST /outcomes: %v", err)
	}

	want := append([]int64{ans.OutcomeCardID}, ans.DecisionCardIDs...)
	got := probe.seenCards()
	slices.Sort(want)
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Fatalf("OnCardsStored ids = %v, want %v", got, want)
	}
	if n := len(probe.seenNotes()); n != 0 {
		t.Fatalf("OnNoteStored calls for an outcome = %d, want 0", n)
	}
}

// TestCardsHookEventOfExampleModule checks that the example module reacts to OnCardsStored
// with its own event.
//
// @created-by T024
func TestCardsHookEventOfExampleModule(t *testing.T) {
	kit := exttest.Start(t, exttest.Options{Modules: []ext.Module{example.New()}})

	if _, err := kit.API().RecordOutcome(t.Context(), apiproto.OutcomeRequest{Project: "demo", Summary: "One outcome"}); err != nil {
		t.Fatalf("POST /outcomes: %v", err)
	}

	ev := waitEvent(t, kit, "example.cards")
	var data struct {
		Cards int `json:"cards"`
	}
	if err := json.Unmarshal(ev.Data, &data); err != nil {
		t.Fatalf("event data: %v", err)
	}
	if data.Cards != 1 {
		t.Fatalf("event cards = %d, want 1", data.Cards)
	}
}

// TestPanickingHookDoesNotFailNote checks that a hook that panics neither fails the note
// request nor stops the daemon, and that the log has one fixed line with the module name and
// no panic value.
//
// @created-by T024
// @spec FR-026c
func TestPanickingHookDoesNotFailNote(t *testing.T) {
	const panicText = "boom-panic-value-4711"
	probe := newHookProbe()
	probe.panicNote = panicText
	kit := exttest.Start(t, exttest.Options{Modules: []ext.Module{probe}})

	id := kit.RecordNote(exttest.Note{Text: "first note"})
	if id < 1 {
		t.Fatalf("card id = %d, want a stored card", id)
	}

	log := kit.Log()
	if lines := logLines(log, `"module":"probe"`, "module hook panicked"); len(lines) != 1 {
		t.Fatalf("log lines of the panicked hook = %d, want 1:\n%s", len(lines), log)
	}
	if strings.Contains(log, panicText) {
		t.Fatalf("log holds the panic value:\n%s", log)
	}

	// The daemon is alive: the next note is stored and the hook runs again.
	if id2 := kit.RecordNote(exttest.Note{Text: "second note"}); id2 == id {
		t.Fatalf("second card id = %d, want a new card", id2)
	}
	if n := len(probe.seenNotes()); n != 2 {
		t.Fatalf("OnNoteStored calls = %d, want 2", n)
	}
}

// TestPanickingCardsHookDoesNotFailOutcome checks the same for OnCardsStored and
// POST /outcomes.
//
// @created-by T024
// @spec FR-026c
func TestPanickingCardsHookDoesNotFailOutcome(t *testing.T) {
	probe := newHookProbe()
	probe.panicCards = "boom-cards-4712"
	kit := exttest.Start(t, exttest.Options{Modules: []ext.Module{probe}})

	if _, err := kit.API().RecordOutcome(t.Context(), apiproto.OutcomeRequest{Project: "demo", Summary: "One outcome"}); err != nil {
		t.Fatalf("POST /outcomes: %v", err)
	}

	log := kit.Log()
	if lines := logLines(log, `"module":"probe"`, "module hook panicked"); len(lines) != 1 {
		t.Fatalf("log lines of the panicked hook = %d, want 1:\n%s", len(lines), log)
	}
	if strings.Contains(log, "boom-cards-4712") {
		t.Fatalf("log holds the panic value:\n%s", log)
	}
}
