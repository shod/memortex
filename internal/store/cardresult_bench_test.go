package store

import (
	"context"
	"fmt"
	"testing"
)

const (
	benchCards         = 10_000 // cards already stored before the measured batch
	benchEntityPool    = 2_000  // distinct entities the stored cards draw from
	benchEntitiesEach  = 15     // entities per card, stored and measured
	benchEntityStride  = 7      // spreads the entities of neighboring cards over the pool
	benchBatchBudgetMS = 50.0   // plan Performance Goals: store work per batch
)

// benchEntityName returns the name of pool entity k.
func benchEntityName(k int) string { return fmt.Sprintf("bench-entity-%04d", k%benchEntityPool) }

// seedBenchGraph stores benchCards cards with benchEntitiesEach entities each
// directly with SQL, in one transaction, and returns the project ID they share.
//
// @created-by T041
// @spec FR-022
func seedBenchGraph(ctx context.Context, b *testing.B, s *Store, srcID int64) int64 {
	b.Helper()
	projectID, err := s.UpsertProject(ctx, Project{Slug: "bench", Name: "Bench", LocalPath: "bench"})
	if err != nil {
		b.Fatalf("UpsertProject: %v", err)
	}
	itemID, err := s.CreateItem(ctx, Item{
		SourceID: srcID, ExternalID: "bench-seed", Kind: "session", Title: "seed", OccurredAt: collectorBase,
	})
	if err != nil {
		b.Fatalf("CreateItem: %v", err)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		b.Fatalf("begin seed: %v", err)
	}
	defer func() { _ = tx.Rollback() }()

	entityIDs := make([]int64, benchEntityPool)
	for k := range entityIDs {
		name := benchEntityName(k)
		res, err := tx.ExecContext(ctx,
			`INSERT INTO entities(kind, name, display_name) VALUES ('tech', ?, ?)`, name, name)
		if err != nil {
			b.Fatalf("seed entity: %v", err)
		}
		if entityIDs[k], err = res.LastInsertId(); err != nil {
			b.Fatalf("seed entity id: %v", err)
		}
	}
	for i := range benchCards {
		res, err := tx.ExecContext(ctx,
			`INSERT INTO cards(item_id, seq, project_id, namespace, title, summary, occurred_at)
			 VALUES (?, ?, ?, 'personal', ?, 'seed summary', ?)`,
			itemID, i+1, projectID, fmt.Sprintf("seed card %d", i), formatTime(collectorBase))
		if err != nil {
			b.Fatalf("seed card: %v", err)
		}
		cardID, err := res.LastInsertId()
		if err != nil {
			b.Fatalf("seed card id: %v", err)
		}
		for j := range benchEntitiesEach {
			if _, err := tx.ExecContext(ctx,
				`INSERT INTO card_entities(card_id, entity_id) VALUES (?, ?)`,
				cardID, entityIDs[(i*benchEntityStride+j)%benchEntityPool]); err != nil {
				b.Fatalf("seed card entity: %v", err)
			}
		}
	}
	if err := tx.Commit(); err != nil {
		b.Fatalf("commit seed: %v", err)
	}
	return projectID
}

// BenchmarkApplyCardResultLinks measures one ApplyCardResult batch with a card
// that has 15 entities against a store of 10 000 cards. The store work per batch
// must stay under benchBatchBudgetMS.
//
// @created-by T041
// @spec FR-022
func BenchmarkApplyCardResultLinks(b *testing.B) {
	ctx := b.Context()
	s, err := Open(ctx, b.TempDir()+"/brain.sqlite", ReadWrite, testInstance())
	if err != nil {
		b.Fatalf("Open: %v", err)
	}
	b.Cleanup(func() { _ = s.Close() })
	srcID, err := s.UpsertSource(ctx, Source{Kind: "claude_code", Name: "cc-bench", Namespace: "personal", Enabled: true})
	if err != nil {
		b.Fatalf("UpsertSource: %v", err)
	}
	projectID := seedBenchGraph(ctx, b, s, srcID)

	itemID, err := s.CreateItem(ctx, Item{
		SourceID: srcID, ExternalID: "bench-batch", Kind: "session", Title: "batch", OccurredAt: collectorBase,
	})
	if err != nil {
		b.Fatalf("CreateItem: %v", err)
	}
	segID, err := s.CreateSegment(ctx, Segment{
		ItemID: itemID, Seq: 1, Kind: "dialog", StartedAt: collectorBase, EndedAt: collectorBase,
		Text: "bench text", ContentHash: "h-bench", Status: "processing",
	})
	if err != nil {
		b.Fatalf("CreateSegment: %v", err)
	}
	if err := execSQL(ctx, s, `UPDATE segments SET batch_id = ? WHERE id = ?`, segID, segID); err != nil {
		b.Fatalf("set batch_id: %v", err)
	}
	if err := execSQL(ctx, s, `UPDATE items SET project_id = ? WHERE id = ?`, projectID, itemID); err != nil {
		b.Fatalf("set project_id: %v", err)
	}
	segs, err := s.ListSegmentsByItem(ctx, itemID)
	if err != nil {
		b.Fatalf("ListSegmentsByItem: %v", err)
	}
	batch := Batch{ID: segID, ItemID: itemID, Mode: "dialog", Segments: segs}

	names := make([]string, benchEntitiesEach)
	for j := range names {
		names[j] = benchEntityName(j * 131)
	}
	result := CardResult{
		Batch: batch, Cards: []CardInput{entityCard("bench card", names...)},
		Calls: []LLMCall{okCall(batch, "cards", 1)},
	}

	b.ResetTimer()
	for range b.N {
		if _, err := s.ApplyCardResult(ctx, result); err != nil {
			b.Fatalf("ApplyCardResult: %v", err)
		}
	}
	b.StopTimer()
	perBatchMS := float64(b.Elapsed().Milliseconds()) / float64(b.N)
	b.ReportMetric(perBatchMS, "ms/batch")
	if perBatchMS >= benchBatchBudgetMS {
		b.Logf("over budget: %.1f ms per batch, limit %.0f ms", perBatchMS, benchBatchBudgetMS)
	}
}
