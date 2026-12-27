package claudecode

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/shod/memortex/internal/store"
)

// normVersion is the version of the normalization rules (research R21). Raise
// it when a change of the dialog text must reach segments that are not final.
const normVersion = 1

// cursorNormKey is the key of normVersion in sources.cursor.
const cursorNormKey = "norm_version"

// readCursor decodes sources.cursor. A missing or unreadable cursor is empty.
//
// @created-by T029
func readCursor(raw string) map[string]json.RawMessage {
	cur := map[string]json.RawMessage{}
	if raw != "" && json.Unmarshal([]byte(raw), &cur) != nil {
		return map[string]json.RawMessage{}
	}
	if cur == nil {
		cur = map[string]json.RawMessage{}
	}
	return cur
}

// normCurrent tells whether the cursor holds the current normalization version.
//
// @created-by T029
func normCurrent(cur map[string]json.RawMessage) bool {
	var v int
	raw, ok := cur[cursorNormKey]
	return ok && json.Unmarshal(raw, &v) == nil && v == normVersion
}

// checkNorm compares the stored normalization version with normVersion. When
// the value differs or is missing, it resets the offsets of the tracked files
// among paths to 0, so that this sync rebuilds them through the truncate path
// (R21). A source without tracked files only needs the value written. It sets
// run.normStale when the value must be written after the sync. A file left at
// offset 0 by a sync that stopped early is rebuilt by any later sync, because
// processFile treats a read from 0 with stored segments as a rebuild.
//
// @created-by T029
// @spec FR-008, FR-018
func (c *Collector) checkNorm(ctx context.Context, run *runState, paths []string) error {
	raw, err := c.opts.Store.SourceCursor(ctx, c.opts.SourceID)
	if err != nil {
		return fmt.Errorf("claudecode: read source cursor: %w", err)
	}
	if normCurrent(readCursor(raw)) {
		return nil
	}
	run.normStale = true
	for _, path := range paths {
		sf, ok := run.files[path]
		if !ok || sf.ItemID == nil {
			continue
		}
		// A copy of a session in a second root has no segments of its own: it is not rebuilt.
		if isMirror(run, sf, *sf.ItemID) {
			continue
		}
		sf.ByteOffset, sf.OpenOffset, sf.MTime = 0, 0, nil
		var serr error
		c.saveFile(ctx, run, sf, &serr)
		if serr != nil {
			return serr
		}
		run.rebuild[path] = true
	}
	return nil
}

// writeNorm stores normVersion in sources.cursor and keeps the other keys.
//
// @created-by T029
// @spec FR-008
func (c *Collector) writeNorm(ctx context.Context) error {
	raw, err := c.opts.Store.SourceCursor(ctx, c.opts.SourceID)
	if err != nil {
		return fmt.Errorf("claudecode: read source cursor: %w", err)
	}
	cur := readCursor(raw)
	cur[cursorNormKey] = json.RawMessage(fmt.Sprint(normVersion))
	out, err := json.Marshal(cur)
	if err != nil {
		return fmt.Errorf("claudecode: encode source cursor: %w", err)
	}
	if err := c.opts.Store.SetSourceCursor(ctx, c.opts.SourceID, string(out)); err != nil {
		return fmt.Errorf("claudecode: store source cursor: %w", err)
	}
	return nil
}

// rebuildPlan tells how a rebuild from the start of the file treats the stored
// segments (R7). Segments that are not open or pending are final and stay.
// replaceFrom is the first seq of the open and pending segments (0 when none),
// keptUUID the from_uuid of every final segment, keptSeq their seq numbers.
//
// @created-by T029
// @spec FR-008, FR-018
func rebuildPlan(stored []store.Segment) (replaceFrom int, keptUUID map[string]bool, keptSeq map[int]bool) {
	keptUUID, keptSeq = map[string]bool{}, map[int]bool{}
	for _, g := range stored {
		if g.Status == "open" || g.Status == "pending" {
			if replaceFrom == 0 || g.Seq < replaceFrom {
				replaceFrom = g.Seq
			}
			continue
		}
		keptUUID[g.FromUUID], keptSeq[g.Seq] = true, true
	}
	return replaceFrom, keptUUID, keptSeq
}

// freeSeq returns the first seq from seq on that no final segment uses.
//
// @created-by T029
func freeSeq(seq int, used map[int]bool) int {
	for used[seq] {
		seq++
	}
	return seq
}
