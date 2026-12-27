package codex

import (
	"fmt"
	"strings"
	"testing"

	"github.com/shod/memortex/internal/store"
)

// @created-by T032
// @spec FR-020, FR-021, SC-008

// formatWarnings returns the active format warnings of the env source.
func (e *e2eEnv) formatWarnings() []store.SourceWarning {
	e.t.Helper()
	all, err := e.st.ListWarnings(e.t.Context())
	if err != nil {
		e.t.Fatal(err)
	}
	var out []store.SourceWarning
	for _, w := range all {
		if w.SourceID == e.srcID && w.Kind == "format" {
			out = append(out, w)
		}
	}
	return out
}

// Both garbage files are fully processed: the session, its segments and the
// source file position exist, and the run counts the bad lines (FR-020, SC-008).
//
// @created-by T032
// @spec FR-020, SC-008
func TestSyncGarbageFilesAreProcessedAndCounted(t *testing.T) {
	cases := []struct {
		name         string
		fixture      string
		id           string
		parseErrors  int
		unrecognized int
	}{
		// The bad lines cycle: not JSON, cut JSON, JSON without type.
		{"5 percent", "codex_garbage_5pct.jsonl", uuid(6), 2, 1},
		{"25 percent", "codex_garbage_25pct.jsonl", uuid(7), 11, 5},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e := newE2EEnv(t, "")
			e.lowThresholds()
			e.putFixture(incrDateDir, tc.id, tc.fixture)
			res := e.syncRes()

			if res.LinesTotal != 62 {
				t.Errorf("LinesTotal = %d, want 62", res.LinesTotal)
			}
			if res.ParseErrors != tc.parseErrors {
				t.Errorf("ParseErrors = %d, want %d", res.ParseErrors, tc.parseErrors)
			}
			if res.Unrecognized != tc.unrecognized {
				t.Errorf("Unrecognized = %d, want %d", res.Unrecognized, tc.unrecognized)
			}
			if res.Partial {
				t.Error("the run is partial; bad lines must not stop the file")
			}
			if len(e.segments(e.item(tc.id))) == 0 {
				t.Error("no segments: the file was not processed")
			}
			f := e.file(e.pathOf(incrDateDir, tc.id))
			if f.State != "active" || f.ByteOffset == 0 {
				t.Errorf("source file state/offset = %q/%d, want active and a kept position", f.State, f.ByteOffset)
			}
		})
	}
}

// A file with 5% bad lines raises no format warning (SC-008).
//
// @created-by T032
// @spec FR-021, SC-008
func TestSyncGarbage5PercentRaisesNoFormatWarning(t *testing.T) {
	e := newE2EEnv(t, "")
	e.lowThresholds()
	e.putFixture(incrDateDir, uuid(6), "codex_garbage_5pct.jsonl")
	e.sync()

	if ws := e.formatWarnings(); len(ws) != 0 {
		t.Errorf("format warnings = %+v, want none", ws)
	}
}

// A file with 25% bad lines is processed and raises one format warning with a
// fixed message: numbers only, no collected text (FR-021, SC-008).
//
// @created-by T032
// @spec FR-021, SC-008
func TestSyncGarbage25PercentRaisesFormatWarning(t *testing.T) {
	e := newE2EEnv(t, "")
	e.lowThresholds()
	id := uuid(7)
	e.putFixture(incrDateDir, id, "codex_garbage_25pct.jsonl")
	res := e.syncRes()

	if len(e.segments(e.item(id))) == 0 {
		t.Error("no segments: the file was not processed")
	}
	ws := e.formatWarnings()
	if len(ws) != 1 {
		t.Fatalf("format warnings = %+v, want exactly one", ws)
	}
	const prefix = "the Codex format may have changed"
	msg := ws[0].Message
	if !strings.HasPrefix(msg, prefix) {
		t.Errorf("message %q does not start with %q", msg, prefix)
	}
	want := fmt.Sprintf("%s: %d of %d lines in the last run were not readable (%d parse errors, %d unrecognized)",
		prefix, res.ParseErrors+res.Unrecognized, res.LinesTotal, res.ParseErrors, res.Unrecognized)
	if msg != want {
		t.Errorf("message = %q, want %q", msg, want)
	}
	for _, text := range []string{"this is not json", "item_comp", "no type", "Module"} {
		if strings.Contains(msg, text) {
			t.Errorf("message %q holds collected text %q", msg, text)
		}
	}
}

// An unknown item type gets the generic marker, an unknown event_msg type is
// ignored and does not count, and an unknown top-level type counts as
// unrecognized (FR-020, contracts/codex-format.md).
//
// @created-by T032
// @spec FR-020
func TestSyncUnknownItemsGiveMarkerIgnoreEventAndCountTop(t *testing.T) {
	e := newE2EEnv(t, "")
	e.lowThresholds()
	id := uuid(9)
	e.putFixture(incrDateDir, id, "codex_unknown_items.jsonl")
	res := e.syncRes()

	if res.LinesTotal != 10 {
		t.Errorf("LinesTotal = %d, want 10", res.LinesTotal)
	}
	if res.ParseErrors != 0 {
		t.Errorf("ParseErrors = %d, want 0", res.ParseErrors)
	}
	if res.Unrecognized != 1 {
		t.Errorf("Unrecognized = %d, want 1 (only the unknown top-level type)", res.Unrecognized)
	}

	it := e.item(id)
	text := allText(it, e.segments(it))
	for _, marker := range []string{"[McpToolCall]", "[ContextCompaction]"} {
		if !strings.Contains(text, marker) {
			t.Errorf("segment text does not hold the generic marker %s:\n%s", marker, text)
		}
	}
	for _, leak := range []string{"future_event", "mystery_record", "fixture"} {
		if strings.Contains(text, leak) {
			t.Errorf("segment text holds %q, want it left out:\n%s", leak, text)
		}
	}
	if ws := e.formatWarnings(); len(ws) != 0 {
		t.Errorf("format warnings = %+v, want none (the run is under the minimum line count)", ws)
	}
}
