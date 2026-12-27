//go:build measure

package app_test

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/shod/memortex/internal/carder"
	"github.com/shod/memortex/internal/queue"
	"github.com/shod/memortex/internal/store"
)

// @created-by T050
// @spec SC-003

// Export plan: about 20 batches, most of them dialog, some run (README.md).
const (
	exportDialog   = 15
	exportRun      = 5
	exportMaxChars = 12000 // the default llm.max_card_chars
	exportMaxMiss  = 2000  // item ids in a row that do not exist: the end of the table
)

// TestExportBatches writes the first batch of real items from the database in
// MEASURE_DB as *.txt files into measureDir. It opens the database read-only,
// so a running daemon is not disturbed. The segment texts in the database are
// already redacted by the collector, and BuildInput redacts the title again.
// It writes nothing when the folder already has batch files.
func TestExportBatches(t *testing.T) {
	dbPath := os.Getenv("MEASURE_DB")
	if dbPath == "" {
		t.Skip("set MEASURE_DB to the path of memortex.db; see " + measureDir + "/README.md")
	}
	if old, _ := filepath.Glob(filepath.Join(measureDir, "*.txt")); len(old) > 0 {
		t.Skipf("%s already has %d batch files; delete them to export again", measureDir, len(old))
	}

	ctx := t.Context()
	st, err := store.Open(ctx, dbPath, store.ReadOnly)
	if err != nil {
		t.Fatalf("open %s: %v", dbPath, err)
	}
	t.Cleanup(func() { _ = st.Close() })

	dialog, run, miss := 0, 0, 0
	for id := int64(1); (dialog < exportDialog || run < exportRun) && miss < exportMaxMiss; id++ {
		if _, err := st.GetItem(ctx, id); errors.Is(err, store.ErrNotFound) {
			miss++
			continue
		} else if err != nil {
			t.Fatalf("item %d: %v", id, err)
		}
		miss = 0

		segs, err := st.ListSegmentsByItem(ctx, id)
		if err != nil {
			t.Fatalf("segments of item %d: %v", id, err)
		}
		b := store.Batch{ItemID: id, Segments: queue.Pack(segs, exportMaxChars)}
		if !exportable(b) {
			continue
		}
		mode := "dialog"
		if b.Segments[0].Kind == "run" {
			mode = "run"
		}
		if (mode == "run" && run >= exportRun) || (mode == "dialog" && dialog >= exportDialog) {
			continue
		}

		bc, err := st.BatchContext(ctx, b)
		if err != nil {
			t.Fatalf("batch context of item %d: %v", id, err)
		}
		// The first batch of an item has no earlier card.
		bc.PreviousTitle, bc.PreviousText = "", ""

		name := fmt.Sprintf("%s-item%06d.txt", mode, id)
		if err := os.WriteFile(filepath.Join(measureDir, name), []byte(carder.BuildInput(bc, b, "")), 0o600); err != nil {
			t.Fatal(err)
		}
		if mode == "run" {
			run++
		} else {
			dialog++
		}
	}

	t.Logf("wrote %d dialog and %d run batches to %s", dialog, run, measureDir)
	if dialog+run == 0 {
		t.Fatal("no batch was exported: the database has no segments")
	}
}

// exportable reports whether the batch can be measured: it has segments, and it
// is not one oversize segment that the carder would split into parts.
func exportable(b store.Batch) bool {
	if len(b.Segments) == 0 {
		return false
	}
	total := 0
	for _, s := range b.Segments {
		if s.TextChars > 0 {
			total += s.TextChars
		} else {
			total += len([]rune(s.Text))
		}
	}

	return total <= exportMaxChars
}
