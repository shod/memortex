package store

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// slowTxMessage is the message of the slow transaction warning.
//
// @created-by T001
const slowTxMessage = "store: slow transaction"

// timedClock is a test clock. Each read moves it forward by step, so no test waits.
//
// @created-by T001
type timedClock struct {
	now  time.Time
	step time.Duration
}

// read returns the current time of the clock and then moves it by step.
//
// @created-by T001
func (c *timedClock) read() time.Time {
	t := c.now
	c.now = c.now.Add(c.step)
	return t
}

// openTimedStore opens a store with a test clock that stands still and a logger
// that writes JSON lines to the returned buffer.
//
// @created-by T001
func openTimedStore(t *testing.T) (*Store, *timedClock, *bytes.Buffer) {
	t.Helper()
	var buf bytes.Buffer
	clock := &timedClock{now: time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)}
	s, err := Open(t.Context(), filepath.Join(t.TempDir(), "brain.sqlite"), ReadWrite, testInstance(),
		WithClock(clock.read), WithLogger(slog.New(slog.NewJSONHandler(&buf, nil))))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s, clock, &buf
}

// slowTxLines returns the slow transaction lines of the log.
//
// @created-by T001
func slowTxLines(t *testing.T, buf *bytes.Buffer) []map[string]any {
	t.Helper()
	var out []map[string]any
	for line := range strings.Lines(buf.String()) {
		var rec map[string]any
		if err := json.Unmarshal([]byte(line), &rec); err != nil {
			t.Fatalf("log line %q: %v", line, err)
		}
		if rec["msg"] == slowTxMessage {
			out = append(out, rec)
		}
	}
	return out
}

// wantSlowTx asserts one slow transaction warning for op and returns its
// duration in milliseconds. The line holds no attribute other than op and
// duration_ms, so no card text, error text or id can be in it.
//
// @created-by T001
func wantSlowTx(t *testing.T, buf *bytes.Buffer, op string) float64 {
	t.Helper()
	lines := slowTxLines(t, buf)
	if len(lines) != 1 {
		t.Fatalf("%q lines = %d, want 1; log: %s", slowTxMessage, len(lines), buf.String())
	}
	rec := lines[0]
	keys := slices.Sorted(maps.Keys(rec))
	if want := []string{"duration_ms", "level", "msg", "op", "time"}; !slices.Equal(keys, want) {
		t.Errorf("attributes = %v, want %v", keys, want)
	}
	if rec["level"] != "WARN" {
		t.Errorf("level = %v, want WARN", rec["level"])
	}
	if rec["op"] != op {
		t.Errorf("op = %v, want %q", rec["op"], op)
	}
	ms, ok := rec["duration_ms"].(float64)
	if !ok {
		t.Fatalf("duration_ms = %v, want a number", rec["duration_ms"])
	}
	return ms
}

// TestBeginTimedThreshold checks that only a transaction that takes more than
// 2 s is logged, with and without a commit.
//
// @created-by T001
func TestBeginTimedThreshold(t *testing.T) {
	const op = "test_op"
	tests := []struct {
		name   string
		took   time.Duration
		commit bool
		slow   bool
	}{
		{name: "no time", took: 0, commit: true},
		{name: "exactly 2s", took: 2 * time.Second, commit: true},
		{name: "exactly 2s rollback", took: 2 * time.Second},
		{name: "above 2s", took: 2*time.Second + time.Millisecond, commit: true, slow: true},
		{name: "above 2s rollback", took: 3 * time.Second, slow: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, clock, buf := openTimedStore(t)

			tx, done, err := s.beginTimed(t.Context(), op)
			if err != nil {
				t.Fatalf("beginTimed: %v", err)
			}
			clock.now = clock.now.Add(tt.took)
			if tt.commit {
				if err := tx.Commit(); err != nil {
					t.Fatalf("Commit: %v", err)
				}
			}
			done()

			if !tt.slow {
				if n := len(slowTxLines(t, buf)); n != 0 {
					t.Errorf("%q lines = %d, want 0", slowTxMessage, n)
				}
				return
			}
			if got, want := wantSlowTx(t, buf, op), float64(tt.took.Milliseconds()); got != want {
				t.Errorf("duration_ms = %v, want %v", got, want)
			}
		})
	}
}

// TestSlowTransactionOperations checks that each measured store method logs its
// own operation name when its transaction is slow.
//
// @created-by T001
func TestSlowTransactionOperations(t *testing.T) {
	tests := []struct {
		op string
		// run seeds the store with a still clock, then makes the clock slow and
		// calls the store method under test.
		run func(t *testing.T, s *Store, slow func())
	}{
		{op: "apply_card_result", run: func(t *testing.T, s *Store, slow func()) {
			ctx := t.Context()
			src := seedQueueSource(ctx, t, s, "work")
			b := graphBatch(ctx, t, s, src, "timed", nil, 0)
			slow()
			applyGraph(ctx, t, s, b, entityCard("Zebracorn", "Go"))
		}},
		{op: "link_card_entity", run: func(t *testing.T, s *Store, slow func()) {
			ctx := t.Context()
			cardID := seedRouterCard(t, s, routerSeed{Name: "zebracorn"})
			entityID, err := s.UpsertEntity(ctx, Entity{Kind: "tech", Name: "Go"})
			if err != nil {
				t.Fatalf("UpsertEntity: %v", err)
			}
			slow()
			if err := s.LinkCardEntity(ctx, cardID, entityID); err != nil {
				t.Fatalf("LinkCardEntity: %v", err)
			}
		}},
		{op: "import_chunk", run: func(t *testing.T, s *Store, slow func()) {
			slow()
			if _, err := s.ApplyImport(t.Context(), importBatch("zebracorn")); err != nil {
				t.Fatalf("ApplyImport: %v", err)
			}
		}},
	}
	for _, tt := range tests {
		t.Run(tt.op, func(t *testing.T) {
			s, clock, buf := openTimedStore(t)

			tt.run(t, s, func() {
				buf.Reset()
				clock.step = 3 * time.Second
			})

			if ms := wantSlowTx(t, buf, tt.op); ms <= 2000 {
				t.Errorf("duration_ms = %v, want more than 2000", ms)
			}
			if strings.Contains(strings.ToLower(buf.String()), "zebracorn") {
				t.Errorf("log holds card text: %s", buf.String())
			}
		})
	}
}

// TestBeginTimedStartsWithConnection checks that the time of a transaction starts
// when it holds the connection, so the wait for the connection does not count.
//
// @created-by T001
func TestBeginTimedStartsWithConnection(t *testing.T) {
	s, clock, _ := openTimedStore(t)
	var inUse []int
	s.now = func() time.Time {
		inUse = append(inUse, s.db.Stats().InUse)
		return clock.now
	}

	_, done, err := s.beginTimed(t.Context(), "test_op")
	if err != nil {
		t.Fatalf("beginTimed: %v", err)
	}
	defer done()

	if len(inUse) == 0 {
		t.Fatal("beginTimed did not read the clock")
	}
	if inUse[0] != 1 {
		t.Errorf("connections in use at the first clock read = %d, want 1", inUse[0])
	}
}
