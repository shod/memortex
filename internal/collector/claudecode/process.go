package claudecode

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/shod/memortex/internal/store"
)

// Error classes of a file that failed. The log gets the class, never the
// error text: a future error can carry collected text that is not redacted.
const (
	classStat  = "stat"
	classOpen  = "open"
	classRead  = "read"
	classStore = "store"
	classOther = "other"
)

// classError gives an error one of the classes above.
//
// @created-by T043
type classError struct {
	class string
	err   error
}

func (e *classError) Error() string { return e.err.Error() }
func (e *classError) Unwrap() error { return e.err }

// withClass wraps err with an error class.
//
// @created-by T043
func withClass(class string, err error) error { return &classError{class: class, err: err} }

// errorClass returns the class of err, or "other" when it has none.
//
// @created-by T043
// @spec FR-022
func errorClass(err error) string {
	var ce *classError
	if errors.As(err, &ce) {
		return ce.class
	}
	return classOther
}

// fileRead is what one pass over a file produced.
//
// @created-by T020
type fileRead struct {
	events []Event
	starts []int64 // start offset of each event line
	next   int64   // position after the last complete line
	from   int64   // file offset where the pass started
}

// readFrom reads the file from the offset and parses its lines (R13, R14). The
// open segment is read again from open_offset on every pass, so only the lines
// that start at countFrom or later add to the counters of res: each physical
// line is counted once (FR-022, FR-023).
//
// It uses a Claude Code parser without a seed; processFile calls readWith with
// the parser of the dialect.
//
// @created-by T020
// @modified-by T043, T005
// @spec FR-006, FR-022, FR-023
func readFrom(ctx context.Context, path string, from, countFrom int64, res *FileResult) (fileRead, error) {
	return readWith(ctx, claudeDialect{}.NewParser(ParserSeed{}), path, from, countFrom, res)
}

// readWith is readFrom with the parser of one pass. A line can give several
// events: all of them get the start offset of the line, and the line counters
// stay per physical line (research R5).
//
// @created-by T005
// @spec FR-006, FR-022, FR-023, FR-026
func readWith(ctx context.Context, parser LineParser, path string, from, countFrom int64, res *FileResult) (fileRead, error) {
	fr := fileRead{from: from}
	next, err := readLines(path, from, func(line []byte, start, _ int64) error {
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("read: %w", err)
		}
		counted := start >= countFrom
		if counted {
			res.LinesTotal++
		}
		if line == nil { // over the line limit
			if counted {
				res.ParseErrors++
			}
			return nil
		}
		events, kind := parser.Parse(line, start)
		switch kind {
		case LineOK:
			for _, ev := range events {
				fr.events = append(fr.events, ev)
				fr.starts = append(fr.starts, start)
			}
		case LineParseError:
			if counted {
				res.ParseErrors++
			}
		case LineUnrecognized:
			if counted {
				res.Unrecognized++
			}
		case LineIgnored:
		}
		return nil
	})
	fr.next = next
	return fr, err
}

// processFile reads the file from open_offset, rebuilds the open segment, adds the
// new ones and writes everything with one ApplyFileUpdate (R4, R6). A file whose
// size and mtime equal the stored ones is skipped without opening it (FR-006).
//
// @created-by T020
// @modified-by T027, T029, T039, T043, review-phase-3
// @spec FR-005, FR-006, FR-007, FR-008, FR-015, FR-021, FR-022
func (c *Collector) processFile(ctx context.Context, run *runState, path string) (FileResult, error) {
	res := FileResult{Path: path}
	info, err := os.Stat(path)
	if err != nil {
		return res, fmt.Errorf("claudecode: stat file: %w", withClass(classStat, err))
	}
	sf := run.files[path]
	if c.opts.Gate != nil && sf.State == store.SourceFileSkipped {
		// The gate skipped this session before. The mark stays, so later lines (for example
		// a pass with only team paths) never widen the scope of the session (FR-019).
		return res, nil
	}
	if unchanged(sf, info) {
		return res, nil
	}
	if sf.ItemID != nil && isMirror(run, sf, *sf.ItemID) {
		return res, c.storeMirror(ctx, run, sf, info, *sf.ItemID)
	}
	// A file shorter than the stored position was cut or rewritten: read it all again (R7).
	// A gone file that is back can hold any content, and a copy may have fed
	// the item meanwhile: it is read again too.
	rebuild := run.rebuild[path] || info.Size() < sf.ByteOffset || sf.State == "gone"
	from, countFrom := sf.OpenOffset, sf.ByteOffset
	if rebuild {
		from, countFrom = 0, 0
	}
	parser, err := c.parserFor(ctx, sf.ItemID)
	if err != nil {
		return res, err
	}
	read, err := readWith(ctx, parser, path, from, countFrom, &res)
	if err != nil {
		return res, fmt.Errorf("claudecode: read file: %w", err)
	}

	item, stored, err := c.loadItem(ctx, sf, read.events, path)
	if err != nil {
		return res, err
	}
	if item != nil && sf.ItemID == nil && isMirror(run, sf, item.ID) {
		return res, c.storeMirror(ctx, run, sf, info, item.ID)
	}
	// A read from the start of a file with stored segments is always a rebuild:
	// for example a normalization rebuild that stopped before this file, or a
	// later dirty sync of it. Without it the stored segments are added again.
	if from == 0 && len(stored) > 0 {
		rebuild = true
	}
	if item == nil && len(read.events) == 0 {
		// Nothing to store yet, but the position is kept so the file counts as processed.
		file := c.buildFile(path, info, sf, read, read.next)
		file.ID = c.saveFile(ctx, run, file, &err)
		return res, err
	}
	admitRule := ""
	if c.opts.Gate != nil && len(read.events) > 0 {
		if c.sessionSkipped(run, path, read.events) {
			// Another file of this session was skipped before. This file can start in the middle
			// of the dialog, so its lines alone must not decide the scope: skip without asking.
			return res, c.skipFile(ctx, run, path, info, sf, read, item)
		}
		decision, rule := c.askGate(read.events)
		switch decision {
		case GateAdmit:
			admitRule = rule
		case GateSkip:
			return res, c.skipFile(ctx, run, path, info, sf, read, item)
		default:
			// Defer (and any unknown answer, fail closed): keep the position, store nothing.
			return res, nil
		}
	}
	upd, err := c.buildUpdate(ctx, run, path, info, sf, read, item, stored, rebuild, &res)
	if err != nil {
		return res, err
	}
	var out store.FileUpdateResult
	if admitRule != "" {
		out, err = c.opts.Store.ApplyFileUpdateAdmitted(ctx, upd, admitRule)
	} else {
		out, err = c.opts.Store.ApplyFileUpdate(ctx, upd)
	}
	if err != nil {
		return res, fmt.Errorf("claudecode: store file update: %w", withClass(classStore, err))
	}
	res.ItemCreated = out.ItemCreated
	res.ItemUpdated = !out.ItemCreated
	if c.opts.OnRepoFacts != nil && out.NewRepoFacts {
		c.opts.OnRepoFacts()
	}
	file := upd.File
	file.ID, file.ItemID = sf.ID, &out.ItemID
	run.files[path] = file
	return res, nil
}

// gateAdmitRule is the reason stored for an admit when the gate gives no rule text.
const gateAdmitRule = "scope gate"

// askGate asks the scope gate about the events of one pass. The returned rule is never empty for
// an admit. The facts are redacted by collectScopeFacts.
//
// @created-by T029
// @spec FR-020
func (c *Collector) askGate(events []Event) (GateDecision, string) {
	facts := collectScopeFacts(c.opts.Repos, events)
	decision, _, rule := c.opts.Gate.Decide(GateFacts{
		RepoRoot: facts.repoRoot, Origin: facts.origin, Touched: facts.touched, Outside: facts.outside,
	})
	if decision == GateAdmit && rule == "" {
		rule = gateAdmitRule
	}
	return decision, rule
}

// skipFile handles a gate skip: it drops the item that an earlier pass stored (the session was
// admitted before) and moves the read position to the end of the pass, so the lines are not read
// again. Nothing of the session is stored. It also marks the file row as skipped, so no later
// pass asks the gate again.
//
// @created-by T029
// @spec FR-021
func (c *Collector) skipFile(ctx context.Context, run *runState, path string, info os.FileInfo,
	sf store.SourceFile, read fileRead, item *store.Item,
) error {
	if item != nil {
		// Every file of the item gets the mark, also a copy in another root: the drop clears
		// its item link, and a later pass of the copy must not admit the session again.
		if err := c.skipItem(ctx, run, item.ID); err != nil {
			return err
		}
	}
	file := c.buildFile(path, info, sf, read, read.next)
	file.ItemID = nil
	// The durable "skipped by the scope gate" mark. Only an explicit rule outside the
	// collector may clear it; a growing file never does (research R6, fail closed).
	file.State = store.SourceFileSkipped
	var err error
	c.saveFile(ctx, run, file, &err)
	return err
}

// skipItem drops the item of a gate skip and marks every source file row of the item as skipped
// (also gone files and copies in other roots), so no later pass admits the session again. The
// pass skip and the idle close skip share it.
//
// @created-by phase-5-review
// @spec FR-019, FR-021
func (c *Collector) skipItem(ctx context.Context, run *runState, itemID int64) error {
	if err := c.opts.Store.DropItem(ctx, itemID, "scope_skip"); err != nil {
		return fmt.Errorf("claudecode: drop skipped item: %w", withClass(classStore, err))
	}
	if run.droppedItems == nil {
		run.droppedItems = map[int64]bool{}
	}
	run.droppedItems[itemID] = true
	for _, f := range run.files {
		if f.ItemID == nil || *f.ItemID != itemID {
			continue
		}
		f.ItemID, f.State, f.OpenOffset = nil, store.SourceFileSkipped, f.ByteOffset
		var err error
		c.saveFile(ctx, run, f, &err)
		if err != nil {
			return err
		}
	}
	return nil
}

// sessionSkipped tells whether another tracked file of the same session has the skipped mark.
// The session ID is the file name without extension (the same fallback as externalID).
//
// @created-by phase-5-review
// @spec FR-019
func (c *Collector) sessionSkipped(run *runState, path string, events []Event) bool {
	d := c.dialect()
	id := d.ExternalID(events, path)
	for _, o := range run.files {
		if o.Path != path && o.State == store.SourceFileSkipped &&
			d.ExternalID(nil, o.Path) == id {
			return true
		}
	}
	return false
}

// unchanged tells whether the stored size and mtime equal the file on disk. The
// store keeps the mtime in milliseconds. A file without a stored mtime (only
// registered) is never unchanged.
//
// @created-by T027
// @spec FR-006
func unchanged(sf store.SourceFile, info os.FileInfo) bool {
	if sf.MTime == nil || sf.State == "gone" || sf.SizeBytes != info.Size() {
		return false
	}
	return info.ModTime().UTC().Truncate(time.Millisecond).Equal(sf.MTime.UTC())
}

// isMirror tells whether another tracked file with a lower row ID already feeds
// the item. One session id is one item (FR-002); the same session in a second
// root is a copy and adds no segments. A gone file feeds nothing: the copy
// then takes over (see handOver).
//
// @created-by T027
// @modified-by T039
// @spec FR-002, FR-005, FR-006
func isMirror(run *runState, sf store.SourceFile, itemID int64) bool {
	for _, o := range run.files {
		if o.Path != sf.Path && o.ItemID != nil && *o.ItemID == itemID && o.ID < sf.ID && o.State != "gone" {
			return true
		}
	}
	return false
}

// storeMirror records a copy of a session file: it points to the item, has the
// current size and mtime, and its offsets are at the end so it is never read.
//
// @created-by T027
// @spec FR-002, FR-006
func (c *Collector) storeMirror(ctx context.Context, run *runState, sf store.SourceFile, info os.FileInfo, itemID int64) error {
	mtime := info.ModTime().UTC()
	file := sf
	file.SizeBytes, file.MTime = info.Size(), &mtime
	file.ByteOffset, file.OpenOffset = info.Size(), info.Size()
	file.ItemID, file.State = &itemID, "active"
	var err error
	file.ID = c.saveFile(ctx, run, file, &err)
	return err
}

// saveFile upserts a source_files row outside ApplyFileUpdate and keeps the run
// state in step. It returns the row ID; failure goes to *errp.
//
// @created-by T027
func (c *Collector) saveFile(ctx context.Context, run *runState, file store.SourceFile, errp *error) int64 {
	id, err := c.opts.Store.UpsertSourceFile(ctx, file)
	if err != nil {
		*errp = fmt.Errorf("claudecode: store source file: %w", withClass(classStore, err))
		return file.ID
	}
	file.ID = id
	run.files[file.Path] = file
	return id
}

// register adds the discovered files that are not tracked yet, with mtime NULL,
// so the backfill progress knows the total before any file is read (FR-026).
//
// @created-by T027
// @spec FR-026
func (c *Collector) register(ctx context.Context, run *runState, paths []string) error {
	for _, path := range paths {
		if _, ok := run.files[path]; ok {
			continue
		}
		f := store.SourceFile{SourceID: c.opts.SourceID, Path: path, State: "active"}
		var err error
		c.saveFile(ctx, run, f, &err)
		if err != nil {
			return err
		}
	}
	return nil
}

// loadItem returns the stored item of the file (nil when new) and its segments.
//
// @created-by T020
func (c *Collector) loadItem(ctx context.Context, sf store.SourceFile, events []Event, path string) (*store.Item, []store.Segment, error) {
	var (
		it  store.Item
		err error
	)
	switch {
	case sf.ItemID != nil:
		it, err = c.opts.Store.GetItem(ctx, *sf.ItemID)
	case len(events) > 0:
		it, err = c.opts.Store.GetItemByExternalID(ctx, c.opts.SourceID, c.dialect().ExternalID(events, path))
	default:
		return nil, nil, nil
	}
	if errors.Is(err, store.ErrNotFound) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, fmt.Errorf("claudecode: load item: %w", withClass(classStore, err))
	}
	segs, err := c.opts.Store.ListSegmentsByItem(ctx, it.ID)
	if err != nil {
		return nil, nil, fmt.Errorf("claudecode: load segments: %w", withClass(classStore, err))
	}
	return &it, segs, nil
}

// externalID is the sessionId of the lines, or the file name without extension.
//
// @created-by T020
// @spec FR-002
func externalID(events []Event, path string) string {
	for _, ev := range events {
		if ev.SessionID != "" {
			return ev.SessionID
		}
	}
	return strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
}
