package claudecode

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/pkg/redact"
)

// maxTitleRunes is the title length limit (data-model.md).
const maxTitleRunes = 120

// metaCwdExcluded is the meta_json key with the exclusion decision ("true" or
// "false"). It is taken on the raw cwd, which is never stored, and once true it
// stays true (FR-020).
const metaCwdExcluded = "cwd_excluded"

// metaItemStream is the meta_json key of the sticky "this session has item
// lines" flag (research R3). It is stored only when it is true.
const metaItemStream = "item_stream"

// buildUpdate turns the lines of one pass into the FileUpdate (R4, R17). All
// collected text is redacted here, before it reaches the store.
//
// @created-by T020
// @modified-by T029, T039, T008, T019
// @spec FR-001, FR-007, FR-008, FR-015, FR-019, FR-020, FR-021
func (c *Collector) buildUpdate(ctx context.Context, run *runState, path string, info os.FileInfo, sf store.SourceFile,
	read fileRead, item *store.Item, stored []store.Segment, rebuild bool, res *FileResult,
) (store.FileUpdate, error) {
	fillTimestamps(read.events, sf, info, read.from)
	var (
		firstSeq, replaceFrom int
		keptUUID              map[string]bool
		keptSeq               map[int]bool
	)
	if rebuild {
		// The whole file was read: numbering starts at 1 and final segments stay (R7).
		firstSeq = 1
		replaceFrom, keptUUID, keptSeq = rebuildPlan(stored)
	} else {
		firstSeq, replaceFrom = nextSeq(stored)
	}
	it, err := c.buildItem(ctx, run, path, read.events, item)
	if err != nil {
		return store.FileUpdate{}, err
	}

	sb := newSegmentBuilder(firstSeq)
	for _, ev := range read.events {
		sb.add(ev)
	}
	closed, open := sb.result()
	all := closed
	if open != nil {
		all = append(all, *open)
	}

	turns, chars := 0, 0
	if !rebuild {
		turns, chars = priorTotals(stored, firstSeq)
	}
	lastSeq := 0
	// The same rule as the idle close path, so both close paths agree (FR-020).
	excluded := itemExcluded(it.MetaJSON, run.filter)
	var segments []store.Segment
	for i, seg := range all {
		isOpen := open != nil && i == len(closed)
		g, ok, nTurns, nChars := buildSegment(seg, run.digest, !isOpen)
		turns += nTurns
		chars += nChars
		if !ok || keptUUID[g.FromUUID] {
			continue
		}
		if rebuild {
			g.Seq = freeSeq(max(g.Seq, lastSeq+1), keptSeq)
			lastSeq = g.Seq
		}
		switch {
		case isOpen:
			g.Status = "open"
		default:
			g.Status = "pending"
			if reason := skipReason(seg, sessionInfo{Excluded: excluded, UserTurns: turns, Chars: chars}, run.filter); reason != "" {
				g.Status, g.SkipReason = "skipped", reason
				res.SegmentsSkipped++
			}
		}
		res.SegmentsNew++
		segments = append(segments, g)
	}

	// The open segment is read again in the next pass, also when its text is
	// empty and it was not stored: its lines may join the next segment.
	openOffset := read.next
	if open != nil {
		openOffset = read.starts[len(read.starts)-len(open.Events)]
	}
	facts := collectScopeFacts(c.opts.Repos, read.events)
	return store.FileUpdate{
		File:           c.buildFile(path, info, sf, read, openOffset),
		Item:           it,
		ReplaceFromSeq: replaceFrom,
		Segments:       segments,
		RepoRoot:       facts.repoRoot,
		Origin:         facts.origin,
		TouchedRoots:   facts.touched,
		TouchedOutside: facts.outside,
	}, nil
}

// fillTimestamps gives every event without a timestamp a time, so no segment
// has a zero start or end (the store rejects it). An event takes the time of
// the previous event with one. In a pass that starts after offset 0 the event
// before the pass is the stored last line, so leading events take
// last_line_at; in a pass from 0 (or without last_line_at) they take the time
// of the next stamped event. A pass without any stamp takes the file mtime (or
// last_line_at when that is later): the file changed just now, and the old
// last line time would let idle close end an active segment. A missing field
// never stops a file.
//
// @created-by T043
// @modified-by T043
// @spec FR-015, FR-022
func fillTimestamps(events []Event, sf store.SourceFile, info os.FileInfo, from int64) {
	stamped := slices.ContainsFunc(events, func(ev Event) bool { return !ev.Timestamp.IsZero() })
	if !stamped {
		fb := info.ModTime().UTC()
		if sf.LastLineAt != nil && sf.LastLineAt.After(fb) {
			fb = *sf.LastLineAt
		}
		for i := range events {
			events[i].Timestamp = fb
		}
		return
	}
	var prev time.Time
	if from > 0 && sf.LastLineAt != nil {
		prev = *sf.LastLineAt
	}
	for i := range events {
		if events[i].Timestamp.IsZero() {
			events[i].Timestamp = prev
		} else {
			prev = events[i].Timestamp
		}
	}
	// Leading events still without a time take the first stamped one.
	lead := 0
	for events[lead].Timestamp.IsZero() {
		lead++
	}
	for i := 0; i < lead; i++ {
		events[i].Timestamp = events[lead].Timestamp
	}
}

// buildFile builds the source_files row after a pass.
//
// @created-by T020
func (c *Collector) buildFile(path string, info os.FileInfo, sf store.SourceFile, read fileRead, openOffset int64) store.SourceFile {
	mtime := info.ModTime().UTC()
	file := store.SourceFile{
		SourceID: c.opts.SourceID, Path: path, SizeBytes: info.Size(), MTime: &mtime,
		ByteOffset: read.next, OpenOffset: openOffset, State: "active",
		LastLineUUID: sf.LastLineUUID, LastLineAt: sf.LastLineAt,
	}
	if n := len(read.events); n > 0 {
		last := read.events[n-1]
		file.LastLineUUID = last.UUID
		if !last.Timestamp.IsZero() {
			t := last.Timestamp
			file.LastLineAt = &t
		}
	}
	return file
}

// nextSeq returns the seq of the first segment to build and the seq from which
// stored open segments are replaced (0 when none is open).
//
// @created-by T020
// @spec FR-018
func nextSeq(stored []store.Segment) (first, replaceFrom int) {
	maxSeq := 0
	for _, g := range stored {
		maxSeq = max(maxSeq, g.Seq)
		if g.Status == "open" && (replaceFrom == 0 || g.Seq < replaceFrom) {
			replaceFrom = g.Seq
		}
	}
	if replaceFrom > 0 {
		return replaceFrom, replaceFrom
	}
	return maxSeq + 1, 0
}

// priorTotals counts the user turns and characters of the stored segments that
// stay (seq < firstSeq), for the session-wide filter rule (FR-019). The turns
// are the exact "user_turns" counts kept in stats_json: a segment closed by
// idle can hold no real user message, so one turn per segment would be wrong.
// A stored segment without the key counts as one turn.
//
// @created-by T020
// @modified-by T028
func priorTotals(stored []store.Segment, firstSeq int) (turns, chars int) {
	for _, g := range stored {
		if g.Seq >= firstSeq {
			continue
		}
		chars += g.TextChars
		turns += storedUserTurns(g.StatsJSON)
	}
	return turns, chars
}

// storedUserTurns reads "user_turns" from stats_json (1 when the key is absent).
//
// @created-by T028
func storedUserTurns(statsJSON string) int {
	var st struct {
		UserTurns *int `json:"user_turns"`
	}
	if json.Unmarshal([]byte(statsJSON), &st) != nil || st.UserTurns == nil {
		return 1
	}
	return *st.UserTurns
}

// buildSegment normalizes and redacts one segment. A closed segment that the
// kind rule calls a run gets the run digest instead of the dialog text
// (FR-016); an open segment keeps the dialog text until it closes. ok is false
// when the text is empty. turns (real user messages) and chars (runes of the redacted text, the
// same measure as text_chars of stored segments) count the segment for the
// session totals.
//
// @created-by T020
// @modified-by T036
// @modified-by T035
// @spec FR-011, FR-016, FR-019, FR-021
func buildSegment(seg segment, cfg digestConfig, closed bool) (g store.Segment, ok bool, turns, chars int) {
	for _, ev := range seg.Events {
		if isRealUserMessage(ev) {
			turns++
		}
	}
	text, stats := normalizeDialog(seg.Events)
	if text == "" {
		return store.Segment{}, false, turns, 0
	}
	digestMarks := 0
	if closed && segmentKind(stats, cfg) == kindRun {
		seg.Kind = kindRun
		text, stats = buildDigest(seg.Events, cfg)
		// The digest parts are already redacted. The pass below keeps their
		// markers and does not count them, so they are counted here.
		digestMarks = len(redactMarkerRe.FindAllStringIndex(text, -1))
	}
	// Second pass: it redacts the dialog text and is a defense in depth for the digest.
	red := redact.Default().Redact(text)
	chars = utf8.RuneCountInString(red.Text)
	stats.UserTurns = turns
	statsJSON, err := json.Marshal(stats)
	if err != nil {
		statsJSON = []byte("{}")
	}
	sum := sha256.Sum256([]byte(red.Text))
	return store.Segment{
		Seq: seg.Seq, Kind: seg.Kind, FromUUID: seg.FromUUID, ToUUID: seg.ToUUID,
		StartedAt: seg.StartedAt, EndedAt: seg.EndedAt,
		Text: red.Text, TextChars: utf8.RuneCountInString(red.Text),
		StatsJSON: string(statsJSON), ContentHash: hex.EncodeToString(sum[:]),
		Redactions: red.Total + digestMarks,
	}, true, turns, chars
}

// buildItem merges the stored item with the new lines. Title, started_at and meta
// values are kept once set; occurred_at moves forward (data-model.md).
// cwd_excluded is sticky: it is true when the stored item is excluded or any
// line of this pass has an excluded cwd. A session that starts in an excluded
// folder and moves out of it stays excluded, and so does one that moves in
// (FR-020). The decision is made on the raw cwd: redaction changes a long
// random-looking folder name, and then it would not match.
//
// @created-by T020
// @modified-by T039, T008, T019
// @spec FR-001, FR-002, FR-004, FR-020, FR-021
func (c *Collector) buildItem(ctx context.Context, run *runState, path string, events []Event, old *store.Item) (store.Item, error) {
	it := store.Item{
		SourceID: c.opts.SourceID, ExternalID: c.dialect().ExternalID(events, path), Kind: "session",
		URL: path, OccurredAt: c.opts.Now(),
	}
	meta := map[string]string{}
	rawCwd := "" // the cwd as read; it is compared in memory only and never stored
	excluded := false
	if old != nil {
		it.ExternalID, it.Title, it.ProjectID = old.ExternalID, old.Title, old.ProjectID
		it.StartedAt, it.OccurredAt = old.StartedAt, old.OccurredAt
		_ = json.Unmarshal([]byte(old.MetaJSON), &meta) // an unreadable value is rebuilt below
		excluded = itemExcluded(old.MetaJSON, run.filter)
	}
	for _, ev := range events {
		if it.Title == "" && isRealUserMessage(ev) {
			it.Title = cutRunes(strings.TrimSpace(redact.Default().Redact(userText(ev)).Text), maxTitleRunes)
		}
		setMeta(meta, "cwd", ev.Cwd)
		setMeta(meta, "gitBranch", ev.GitBranch)
		setMeta(meta, "cli_version", ev.Version)
		for k, v := range ev.Meta { // dialect keys; order does not matter, each key is set once
			setMeta(meta, k, v)
		}
		if ev.ItemStream {
			meta[metaItemStream] = "true"
		}
		if rawCwd == "" {
			rawCwd = ev.Cwd
		}
		if ev.Cwd != "" && !excluded {
			excluded = isExcludedCwd(ev.Cwd, run.filter)
		}
		if it.StartedAt == nil && !ev.Timestamp.IsZero() {
			t := ev.Timestamp
			it.StartedAt = &t
		}
	}
	if n := len(events); n > 0 {
		if last := events[n-1].Timestamp; !last.IsZero() && (old == nil || last.After(it.OccurredAt)) {
			it.OccurredAt = last
		}
	}
	if root := rootOf(path, run.roots); root != "" {
		// The root comes from the source config, not from collected text.
		if meta["root"] == "" {
			meta["root"] = root
		}
	}
	if rawCwd == "" {
		rawCwd = meta["cwd"] // stored value: redacted, the best that is left
	}
	meta[metaCwdExcluded] = strconv.FormatBool(excluded)
	// An item that already has a project keeps it (research R10). An excluded
	// folder is not usable and gets no project (spec 015 FR-004).
	if it.ProjectID == nil && !excluded {
		id, err := c.resolveProject(ctx, run, rawCwd)
		if err != nil {
			return store.Item{}, err
		}
		it.ProjectID = id
	}
	raw, err := json.Marshal(meta)
	if err != nil {
		raw = []byte("{}")
	}
	it.MetaJSON = string(raw)
	return it, nil
}

// setMeta stores the redacted value when the key is not set yet.
//
// @created-by T020
// @modified-by T039
// @spec FR-021
func setMeta(meta map[string]string, key, value string) {
	if value == "" || meta[key] != "" {
		return
	}
	meta[key] = redactMeta(value)
}

// metaPartRe matches the parts of a meta value between path separators.
var metaPartRe = regexp.MustCompile(`[^/\\]+`)

// redactMeta redacts a short meta value (cwd, git branch, version). The whole
// value goes through the redactor, and then each part between "/" and "\" does
// too: a rule such as env_secret needs a line start or a separator before the
// name, so "feature/DB_PASSWORD=x" is missed as a whole but caught as a part.
//
// @created-by T039
// @spec FR-021
func redactMeta(value string) string {
	r := redact.Default()
	whole := r.Redact(value).Text
	return metaPartRe.ReplaceAllStringFunc(whole, func(part string) string {
		return r.Redact(part).Text
	})
}

// metaValue reads one string value of meta_json.
//
// @created-by T020
func metaValue(metaJSON, key string) string {
	var m map[string]string
	if json.Unmarshal([]byte(metaJSON), &m) != nil {
		return ""
	}
	return m[key]
}

// userText joins the text blocks of a user line.
//
// @created-by T020
func userText(ev Event) string {
	var parts []string
	for _, b := range ev.Blocks {
		if b.Kind == "text" {
			parts = append(parts, b.Text)
		}
	}
	return strings.Join(parts, "\n")
}
