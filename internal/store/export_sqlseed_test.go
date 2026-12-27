package store

import (
	"context"
	"testing"
)

// SeedCardLink inserts a card link with SQL, so an external test can seed a link that the
// ownership guard of UpsertCardLink refuses (a manual link that touches a foreign card).
//
// @created-by T040
// @spec FR-016
func SeedCardLink(ctx context.Context, tb testing.TB, s *Store, l CardLink) {
	tb.Helper()
	if _, err := s.db.ExecContext(ctx,
		`INSERT INTO card_links(src_card_id, dst_card_id, relation, weight, origin) VALUES (?, ?, ?, 1.0, ?)`,
		l.SrcCardID, l.DstCardID, l.Relation, l.Origin); err != nil {
		tb.Fatalf("seed card link: %v", err)
	}
}
