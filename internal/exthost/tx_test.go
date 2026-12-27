package exthost

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/shod/memortex/ext"
	"github.com/shod/memortex/internal/store"
)

// uidSeq makes the card uids of the test store.
var uidSeq atomic.Int64

// txTestDaemons returns the daemon views of two modules that each declare one derived kind.
func txTestDaemons(t *testing.T) (a, b ext.Daemon, st *store.Store) {
	t.Helper()
	st, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "brain.sqlite"), store.ReadWrite,
		store.WithInstance("inst-1", func() string { return fmt.Sprintf("uid-%d", uidSeq.Add(1)) }))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	h, err := build([]ext.Module{
		mod("moda", func(r *ext.Registry) {
			r.DerivedKind(ext.DerivedKind{SourceKind: "ka", SourceName: "sa", CardType: "ta"})
		}),
		mod("modb", func(r *ext.Registry) {
			r.DerivedKind(ext.DerivedKind{SourceKind: "kb", SourceName: "sb", CardType: "tb"})
		}),
	}, noTables, CoreNames{})
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	if err := st.RegisterDerivedKinds(h.DerivedKinds()); err != nil {
		t.Fatalf("RegisterDerivedKinds: %v", err)
	}
	da, ok := h.Daemon("moda", DaemonDeps{Store: st})
	if !ok {
		t.Fatal("no daemon moda")
	}
	db, ok := h.Daemon("modb", DaemonDeps{Store: st})
	if !ok {
		t.Fatal("no daemon modb")
	}
	return da, db, st
}

// @created-by T027
// @spec FR-026b
func TestTxRefusesForeignDerivedKind(t *testing.T) {
	a, _, _ := txTestDaemons(t)
	ctx := t.Context()
	err := a.Write(ctx, func(tx ext.Tx) error {
		_, err := tx.UpsertDerivedCard(ctx, ext.DerivedCard{Kind: "kb", ExternalID: "x", Title: "t", OccurredAt: time.Now()})
		return err
	})
	if err == nil || !strings.Contains(err.Error(), `"moda"`) || !strings.Contains(err.Error(), `"kb"`) {
		t.Fatalf("upsert error = %v, want it to name module moda and kind kb", err)
	}
	err = a.Write(ctx, func(tx ext.Tx) error { return tx.DeleteDerived(ctx, "kb", "x") })
	if err == nil || !strings.Contains(err.Error(), `"moda"`) || !strings.Contains(err.Error(), `"kb"`) {
		t.Fatalf("delete error = %v, want it to name module moda and kind kb", err)
	}
}

// @created-by T027
// @spec FR-026b
func TestTxMasksDerivedText(t *testing.T) {
	a, _, st := txTestDaemons(t)
	ctx := t.Context()
	secret := "sk-" + "ant-" + strings.Repeat("A1b2", 6)
	err := a.Write(ctx, func(tx ext.Tx) error {
		_, err := tx.UpsertDerivedCard(ctx, ext.DerivedCard{
			Kind: "ka", ExternalID: "x", Title: "title " + secret, Summary: "summary " + secret,
			Keywords: []string{"key " + secret}, OccurredAt: time.Now(),
		})
		return err
	})
	if err != nil {
		t.Fatalf("upsert: %v", err)
	}
	var title, summary, keywords string
	if err := st.Reader().QueryRowContext(ctx,
		`SELECT title, summary, keywords FROM cards WHERE card_type = 'ta'`).Scan(&title, &summary, &keywords); err != nil {
		t.Fatalf("read card: %v", err)
	}
	for name, v := range map[string]string{"title": title, "summary": summary, "keywords": keywords} {
		if strings.Contains(v, secret) || v == "" {
			t.Errorf("%s = %q: the secret was stored or the field is empty", name, v)
		}
	}
}

// TestTxMarksInvalidDerivedCard checks that a card the host refuses (an empty summary) gives an
// error that wraps ext.ErrInvalidDerivedCard, and that the error of a kind the module did not
// declare does not.
func TestTxMarksInvalidDerivedCard(t *testing.T) {
	a, _, _ := txTestDaemons(t)
	ctx := t.Context()
	err := a.Write(ctx, func(tx ext.Tx) error {
		_, err := tx.UpsertDerivedCard(ctx, ext.DerivedCard{Kind: "ka", ExternalID: "x", Title: "title", OccurredAt: time.Now()})
		return err
	})
	if !errors.Is(err, ext.ErrInvalidDerivedCard) {
		t.Fatalf("empty summary: error = %v, want ext.ErrInvalidDerivedCard", err)
	}
	err = a.Write(ctx, func(tx ext.Tx) error {
		_, err := tx.UpsertDerivedCard(ctx, ext.DerivedCard{Kind: "kb", ExternalID: "x", Title: "t", Summary: "s", OccurredAt: time.Now()})
		return err
	})
	if err == nil || errors.Is(err, ext.ErrInvalidDerivedCard) {
		t.Fatalf("foreign kind: error = %v, want an error that is not ErrInvalidDerivedCard", err)
	}
}

// TestDerivedSourceKinds checks that the host lists the source kinds of the derived kinds of
// its modules, and that a nil host lists none.
func TestDerivedSourceKinds(t *testing.T) {
	h, err := build([]ext.Module{
		mod("moda", func(r *ext.Registry) {
			r.DerivedKind(ext.DerivedKind{SourceKind: "ka", SourceName: "sa", CardType: "ta"})
		}),
		mod("plain", nil),
	}, noTables, CoreNames{})
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	if got := h.DerivedSourceKinds(); len(got) != 1 || got[0] != "ka" {
		t.Errorf("DerivedSourceKinds = %v, want [ka]", got)
	}
	var none *Host
	if got := none.DerivedSourceKinds(); len(got) != 0 {
		t.Errorf("nil host DerivedSourceKinds = %v, want none", got)
	}
}
