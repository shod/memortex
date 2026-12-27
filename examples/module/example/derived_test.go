package example_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/shod/memortex-example-module/example"
	"github.com/shod/memortex/ext"
	"github.com/shod/memortex/ext/exttest"
)

// startDerived starts a daemon with the example module and returns its daemon view.
func startDerived(t *testing.T) (*exttest.Kit, ext.Daemon) {
	t.Helper()
	m := example.New()
	kit := exttest.Start(t, exttest.Options{Modules: []ext.Module{m}})
	d := example.DaemonOf(m)
	if d == nil {
		t.Fatal("the module got no daemon view")
	}
	return kit, d
}

// countRows returns the number of rows that a query counts.
func countRows(t *testing.T, kit *exttest.Kit, query string) int64 {
	t.Helper()
	rows := kit.Query(query)
	n, ok := rows[0][0].(int64)
	if !ok {
		t.Fatalf("count has type %T", rows[0][0])
	}
	return n
}

// writeDerived inserts one note and one derived card in one transaction. A non-nil after
// is returned from the function after the card is stored.
func writeDerived(d ext.Daemon, t *testing.T, id, title, summary string, after error) error {
	t.Helper()
	ctx := t.Context()
	return d.Write(ctx, func(tx ext.Tx) error {
		ids, err := tx.UpsertDerivedCard(ctx, ext.DerivedCard{
			Kind: "example", ExternalID: id, Title: title, Summary: summary,
			OccurredAt: time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC),
		})
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO example_notes(card_id, text) VALUES (?, ?)`, ids.CardID, summary); err != nil {
			return err
		}
		return after
	})
}

// TestDerivedCardIsSearchable checks that one Write stores a note and a derived card, that the
// core search finds the card, and that DeleteDerived removes it from the search.
//
// @created-by T027
// @spec FR-026b
func TestDerivedCardIsSearchable(t *testing.T) {
	kit, d := startDerived(t)
	if err := writeDerived(d, t, "n-1", "Zebracrossing plan", "zebracrossing details", nil); err != nil {
		t.Fatalf("write: %v", err)
	}
	if n := countRows(t, kit, `SELECT COUNT(*) FROM example_notes`); n != 1 {
		t.Fatalf("example_notes rows = %d, want 1", n)
	}
	res := kit.CLI("search", "zebracrossing")
	if res.Code != 0 || !strings.Contains(res.Stdout, "Zebracrossing plan") {
		t.Fatalf("search code %d, stdout %q, stderr %q: want the derived card", res.Code, res.Stdout, res.Stderr)
	}

	ctx := t.Context()
	if err := d.Write(ctx, func(tx ext.Tx) error { return tx.DeleteDerived(ctx, "example", "n-1") }); err != nil {
		t.Fatalf("delete derived: %v", err)
	}
	res = kit.CLI("search", "zebracrossing")
	if strings.Contains(res.Stdout, "Zebracrossing plan") {
		t.Fatalf("search after delete still finds the card: %q", res.Stdout)
	}
	if n := countRows(t, kit, `SELECT COUNT(*) FROM example_notes`); n != 0 {
		t.Errorf("example_notes rows after delete = %d, want 0 (cascade from the card)", n)
	}
}

// TestDerivedWriteRollsBack checks that an error after UpsertDerivedCard leaves no note and no
// card.
//
// @created-by T027
// @spec FR-026b
func TestDerivedWriteRollsBack(t *testing.T) {
	kit, d := startDerived(t)
	boom := errors.New("boom")
	if err := writeDerived(d, t, "n-2", "Rolledback title", "rolledback text", boom); !errors.Is(err, boom) {
		t.Fatalf("write error = %v, want boom", err)
	}
	for _, q := range []string{
		`SELECT COUNT(*) FROM example_notes`,
		`SELECT COUNT(*) FROM cards WHERE title = 'Rolledback title'`,
		`SELECT COUNT(*) FROM items WHERE external_id = 'n-2'`,
	} {
		if n := countRows(t, kit, q); n != 0 {
			t.Errorf("%s = %d, want 0", q, n)
		}
	}
	if res := kit.CLI("search", "rolledback"); strings.Contains(res.Stdout, "Rolledback title") {
		t.Errorf("search finds the rolled back card: %q", res.Stdout)
	}
}
