package claudecode

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/shod/memortex/internal/store"
)

// commandLineRe matches the dialog line of a slash command (contracts/segment-text.md).
var commandLineRe = regexp.MustCompile(`^\[/[^\]\s]+\]$`)

// closeIdle closes the open segments whose session has had no new line for
// cc.idle_minutes. It does not read any file: it uses the stored text, stats
// and source_files.last_line_at, and applies the same skip filters as a close
// during a pass (FR-015, FR-019). The files of a closed segment get open_offset
// at byte_offset, so a resumed session does not store the closed lines again.
//
// @created-by T028
// @spec FR-015, FR-019
func (c *Collector) closeIdle(ctx context.Context, run *runState) error {
	st := c.opts.Store
	open, err := st.ListOpenSegments(ctx, c.opts.SourceID)
	if err != nil {
		return fmt.Errorf("claudecode: list open segments: %w", err)
	}
	now := c.opts.Now()
	var (
		closes []store.SegmentClose
		stored = map[int64][]store.Segment{}
		excl   = map[int64]bool{}

		closeItems []int64 // item ID of each entry of closes
	)
	for _, g := range open {
		if now.Sub(lastLineOf(run, g)) < run.idle || run.droppedItems[g.ItemID] {
			continue
		}
		if _, ok := stored[g.ItemID]; !ok {
			segs, err := st.ListSegmentsByItem(ctx, g.ItemID)
			if err != nil {
				return fmt.Errorf("claudecode: load segments: %w", err)
			}
			it, err := st.GetItem(ctx, g.ItemID)
			if err != nil {
				return fmt.Errorf("claudecode: load item: %w", err)
			}
			stored[g.ItemID], excl[g.ItemID] = segs, itemExcluded(it.MetaJSON, run.filter)
		}
		// The stored list holds the earlier segments of the session, also open ones.
		turns, chars := priorTotals(stored[g.ItemID], g.Seq)
		turns += storedUserTurns(g.StatsJSON)
		chars += utf8.RuneCountInString(g.Text)

		// A segment that is a run by its stored statistics gets its digest now.
		done, err := c.closeIdleRun(ctx, run, g, stored[g.ItemID], excl[g.ItemID])
		if err != nil {
			return err
		}
		if done {
			if run.droppedItems[g.ItemID] {
				// The skip dropped the item: its queued closes would fail with "segment is
				// not open" and roll back the closes of the other items.
				closes, closeItems = dropQueuedCloses(closes, closeItems, g.ItemID)
			}
			continue
		}

		// The closed lines are final: the next pass of the file starts after them.
		cl := store.SegmentClose{SegmentID: g.ID, Status: "pending", AdvanceFiles: true}
		reason := skipReason(segment{}, sessionInfo{Excluded: excl[g.ItemID], UserTurns: turns, Chars: chars}, run.filter)
		if reason == "" && textCommandsOnly(g.Text) {
			reason = skipCommandsOnly
		}
		if reason != "" {
			cl.Status, cl.SkipReason = "skipped", reason
		}
		closes = append(closes, cl)
		closeItems = append(closeItems, g.ItemID)
	}
	if err := st.CloseSegments(ctx, closes); err != nil {
		return fmt.Errorf("claudecode: close idle segments: %w", err)
	}
	advanceFiles(run, stored)
	return nil
}

// dropQueuedCloses removes the closes of one item from the list. closeItems holds the item ID of
// each close, in the same order.
//
// @created-by phase-5-review
func dropQueuedCloses(closes []store.SegmentClose, closeItems []int64, itemID int64) ([]store.SegmentClose, []int64) {
	keptCloses, keptItems := closes[:0], closeItems[:0]
	for i, cl := range closes {
		if closeItems[i] != itemID {
			keptCloses, keptItems = append(keptCloses, cl), append(keptItems, closeItems[i])
		}
	}
	return keptCloses, keptItems
}

// advanceFiles keeps the run state in step with CloseSegments: the files of
// the items with an idle-closed segment have open_offset at byte_offset.
//
// @created-by T028
func advanceFiles(run *runState, closedItems map[int64][]store.Segment) {
	for path, f := range run.files {
		if f.ItemID == nil {
			continue
		}
		if _, ok := closedItems[*f.ItemID]; ok {
			f.OpenOffset = f.ByteOffset
			run.files[path] = f
		}
	}
}

// lastLineOf returns the time of the last line of the session of g: the newest
// last_line_at of its source files, or the end of the segment when none is stored.
//
// @created-by T028
func lastLineOf(run *runState, g store.OpenSegment) time.Time {
	last := g.EndedAt
	found := false
	for _, f := range run.files {
		if f.ItemID == nil || *f.ItemID != g.ItemID || f.LastLineAt == nil {
			continue
		}
		if !found || f.LastLineAt.After(last) {
			last, found = *f.LastLineAt, true
		}
	}
	return last
}

// textCommandsOnly reports whether the dialog text has only slash command
// lines: the stored form of a commands-only segment (FR-019).
//
// @created-by T028
func textCommandsOnly(text string) bool {
	found := false
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if !commandLineRe.MatchString(line) {
			return false
		}
		found = true
	}
	return found
}

// errStopRead ends readLines at the end of the open segment.
var errStopRead = errors.New("claudecode: end of the open segment")

// closeIdleRun closes an open segment as a run segment when its stored
// statistics pass the kind rule (FR-016). Idle close has only the stored dialog
// text, but the digest needs the events. So the lines of the segment, from
// open_offset to byte_offset of its file, are read again and the segment is
// built like a closed one in a pass. The segment and the position of the file
// are written in one ApplyFileUpdate. done is false when the segment is not a
// run or its lines cannot be rebuilt (the file changed or is gone); the caller
// then closes it as a dialog, as before. Nothing collected goes into errors.
//
// @created-by T036
// @spec FR-015, FR-016, FR-019
func (c *Collector) closeIdleRun(ctx context.Context, run *runState, g store.OpenSegment,
	stored []store.Segment, excluded bool,
) (done bool, err error) {
	var stats dialogStats
	if g.Kind == kindRun || json.Unmarshal([]byte(g.StatsJSON), &stats) != nil ||
		segmentKind(stats, run.digest) != kindRun {
		return false, nil
	}
	f, ok := primaryFile(run, g.ItemID)
	if !ok || f.OpenOffset >= f.ByteOffset {
		return false, nil
	}
	parser, err := c.parserFor(ctx, f.ItemID)
	if err != nil {
		return false, err
	}
	seg, ok := rereadSegment(ctx, parser, f, g)
	if !ok {
		c.opts.Logger.Warn(c.logName()+" run segment not rebuilt, closed as dialog", "path", f.Path)
		return false, nil
	}
	built, ok, nTurns, nChars := buildSegment(seg, run.digest, true)
	if !ok || built.Kind != kindRun {
		return false, nil
	}
	turns, chars := priorTotals(stored, g.Seq)
	built.Status = "pending"
	sess := sessionInfo{Excluded: excluded, UserTurns: turns + nTurns, Chars: chars + nChars}
	if reason := skipReason(seg, sess, run.filter); reason != "" {
		built.Status, built.SkipReason = "skipped", reason
	}
	it, err := c.opts.Store.GetItem(ctx, g.ItemID)
	if err != nil {
		return false, fmt.Errorf("claudecode: load item: %w", err)
	}
	admitRule := ""
	if c.opts.Gate != nil {
		// The gate answers before the write (FR-020), as in a pass.
		decision, rule := c.askGate(seg.Events)
		switch decision {
		case GateAdmit:
			admitRule = rule
		case GateSkip:
			return true, c.skipIdleItem(ctx, run, it.ID)
		default:
			// Defer (and any unknown answer, fail closed): write nothing and keep the segment
			// open. done is true, so the caller does not close it as a dialog.
			return true, nil
		}
	}
	f.OpenOffset = f.ByteOffset
	upd := store.FileUpdate{
		File: f, Item: it, ReplaceFromSeq: g.Seq, Segments: []store.Segment{built},
	}
	if admitRule != "" {
		// The stored rule of a team repository row stays (admitSourceTx).
		_, err = c.opts.Store.ApplyFileUpdateAdmitted(ctx, upd, admitRule)
	} else {
		_, err = c.opts.Store.ApplyFileUpdate(ctx, upd)
	}
	if err != nil {
		return false, fmt.Errorf("claudecode: store run segment: %w", err)
	}
	run.files[f.Path] = f
	return true, nil
}

// skipIdleItem handles a gate skip at the idle close of a run segment: it drops the item and
// marks every file of the item as skipped, so no later pass admits the session again.
//
// @created-by phase-5-review
// @spec FR-021
func (c *Collector) skipIdleItem(ctx context.Context, run *runState, itemID int64) error {
	return c.skipItem(ctx, run, itemID)
}

// primaryFile returns the tracked file that feeds the item: the one with the
// lowest row ID. Copies of the session in other roots add no segments.
//
// @created-by T036
func primaryFile(run *runState, itemID int64) (store.SourceFile, bool) {
	var (
		best  store.SourceFile
		found bool
	)
	for _, f := range run.files {
		if f.ItemID == nil || *f.ItemID != itemID || f.State == "gone" {
			continue
		}
		if !found || f.ID < best.ID {
			best, found = f, true
		}
	}
	return best, found
}

// rereadSegment rebuilds the open segment g from the lines between open_offset
// and byte_offset of f. ok is false when the lines no longer give exactly the
// stored segment (one segment with the same first line).
//
// parser is the parser of this pass, seeded from the stored item (research R5).
//
// @created-by T036
// @modified-by T005
func rereadSegment(ctx context.Context, parser LineParser, f store.SourceFile, g store.OpenSegment) (segment, bool) {
	sb := newSegmentBuilder(g.Seq)
	_, err := readLines(f.Path, f.OpenOffset, func(line []byte, start, _ int64) error {
		if start >= f.ByteOffset {
			return errStopRead
		}
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("read: %w", err)
		}
		if line == nil {
			return nil
		}
		if events, kind := parser.Parse(line, start); kind == LineOK {
			for _, ev := range events {
				sb.add(ev)
			}
		}
		return nil
	})
	if err != nil && !errors.Is(err, errStopRead) {
		return segment{}, false
	}
	closed, open := sb.result()
	if len(closed) != 0 || open == nil || open.FromUUID != g.FromUUID {
		return segment{}, false
	}
	return *open, true
}

// itemExcluded reads the exclusion decision kept in meta_json. An item stored
// before the decision was kept falls back to its stored cwd.
//
// @created-by T039
// @spec FR-020
func itemExcluded(metaJSON string, cfg filterConfig) bool {
	var m map[string]string
	if json.Unmarshal([]byte(metaJSON), &m) != nil {
		return false
	}
	if v, ok := m[metaCwdExcluded]; ok {
		return v == "true"
	}
	return isExcludedCwd(m["cwd"], cfg)
}
