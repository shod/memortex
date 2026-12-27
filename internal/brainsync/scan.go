package brainsync

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/shod/memortex/internal/platform"
	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/pkg/redact"
)

// Warning kinds that Scan reports (data-model "exchange_warnings").
const (
	// WarnPlaceholder marks a cloud placeholder file; it is never opened.
	WarnPlaceholder = "placeholder"
	// WarnPartial marks a note whose body hash does not match (cut file).
	WarnPartial = "partial"
	// WarnBadFrontmatter marks a note with bad or incomplete frontmatter.
	WarnBadFrontmatter = "bad_frontmatter"
	// WarnUnknownFormat marks a note with an unknown format version.
	WarnUnknownFormat = "unknown_format"
	// WarnBadHeader marks an instance folder with a missing or bad instance.json.
	WarnBadHeader = "bad_header"
	// WarnConflictCopy marks the older of two notes with the same (origin, uid)
	// and different hashes (research R11).
	//
	// @created-by T038
	WarnConflictCopy = "conflict_copy"
	// WarnOwnInstanceFolder marks a folder whose header has the own instance id.
	//
	// @created-by T038
	WarnOwnInstanceFolder = "own_instance_folder"
	// WarnBadTombstone marks a tombstone file that is unreadable, too large, not
	// valid, or whose origin or uid does not match; it is skipped.
	//
	// @created-by T041
	WarnBadTombstone = "bad_tombstone"
	// WarnUnreadable marks a file or folder that could not be read now; it is retried.
	WarnUnreadable = "unreadable"
	// WarnTooLarge marks a note that is larger than maxNoteSize; it is never fully read.
	WarnTooLarge = "too_large"
	// WarnFolderUnavailable marks a sync folder that is missing or unreadable (FR-022).
	//
	// @created-by T051
	// @spec FR-022
	WarnFolderUnavailable = "folder_unavailable"
)

// Size limits for files that come from other machines.
const (
	// maxNoteSize is the largest card note that Scan reads.
	maxNoteSize = 4 << 20
	// maxHeaderSize is the largest instance.json that Scan reads.
	maxHeaderSize = 64 << 10
	// maxTombstoneSize is the largest tombstone file that Scan reads.
	maxTombstoneSize = 64 << 10
)

// errTooLarge is returned by readLimited for a file over the limit.
var errTooLarge = errors.New("brainsync: file too large")

// cardsDirName is the folder of card notes inside an instance folder.
const cardsDirName = "cards"

// isPlaceholder reports whether a file is a cloud placeholder. Tests replace
// it to simulate a placeholder on any OS.
//
// @created-by T022
// @spec FR-015
var isPlaceholder = platform.IsCloudPlaceholder

// Warning is one problem found by Scan. RelPath is empty for a folder warning.
//
// @created-by T022
// @spec FR-015
type Warning struct {
	Folder  string // instance folder name
	RelPath string // slash path inside the instance folder, or ""
	Kind    string // one of the Warn* constants
	Message string
}

// ScanResult is what Scan found in the sync folder.
//
// @created-by T022
// @spec FR-006
type ScanResult struct {
	// Batches holds one batch per foreign instance folder that has new or
	// changed files. Batch.Cards holds only cards to write; Batch.Files holds
	// the state rows to store (also for a file whose hash did not change).
	Batches  []store.ImportBatch
	Warnings []Warning
	// Read counts files that were opened.
	Read int
	// Unchanged counts files that were not opened (same size and change
	// time) or that were opened and had the same hash as their state.
	Unchanged int
	// Filtered counts the cards that the import filter dropped. They are not a
	// warning (FR-014).
	//
	// @created-by T045
	// @spec FR-014
	Filtered int
	// SkippedBad counts the note and tombstone files that the scan skipped with
	// a warning (partial, placeholder, bad frontmatter, unknown format, too
	// large, unreadable, bad tombstone, losing conflict copy). Folder warnings
	// (bad header, own instance folder, unreadable folder) are not files and
	// are not counted (spec.md edge cases, FR-021).
	//
	// @spec FR-020, FR-021
	SkippedBad int
}

// syncHeader is the content of instance.json of a foreign instance folder.
type syncHeader struct {
	InstanceID string `json:"instance_id"`
	Name       string `json:"name"`
}

// Scan reads the foreign instance folders of syncDir (research R7, R10). The
// own folder is skipped. states holds the import state per instance id and
// relative path; a file with the same size and change time is not opened.
// Problems of single files and folders are warnings, never errors. Warning
// messages never contain note text. Scan imports all cards (the zero Filter).
//
// @created-by T022
// @modified-by T029
// @modified-by T047
// @spec FR-006, FR-011, FR-015
func Scan(ctx context.Context, syncDir string, self Instance, states map[string]map[string]store.SyncFile) (ScanResult, error) {
	return ScanFiltered(ctx, syncDir, self, states, Filter{})
}

// ScanFiltered is Scan with an import filter (FR-014). The filter runs after
// the parse and the conflict check, before the batch is built: a card that
// does not match is dropped and counted in ScanResult.Filtered, without a
// warning. The Files row of a filtered file stays in the batch, so the file is
// not read again until it changes, as long as the filter stays the same. A
// filter change is found by a fingerprint row (see filterRowPath): the folder
// is then read once with empty states, so cards that an earlier, narrower
// filter dropped arrive now. Cards imported before are never removed.
//
// @created-by T045
// @modified-by T047
// @spec FR-014
func ScanFiltered(ctx context.Context, syncDir string, self Instance, states map[string]map[string]store.SyncFile, filter Filter) (ScanResult, error) {
	var res ScanResult
	entries, err := os.ReadDir(syncDir)
	if err != nil {
		return res, fmt.Errorf("read sync folder: %w", err)
	}
	for _, e := range entries {
		if err := ctx.Err(); err != nil {
			return res, err
		}
		if !e.IsDir() {
			continue
		}
		id, ok := ParseFolderName(e.Name())
		if !ok || id == self.ID {
			continue
		}
		scanFolder(ctx, &res, syncDir, e.Name(), id, self.ID, states[id], filter)
	}
	return res, ctx.Err()
}

// scanFolder reads one instance folder and adds its batch and warnings to res.
//
// A folder whose header has the own instance id (selfID) is skipped with an
// own_instance_folder warning (research R11).
//
// @created-by T029
// @modified-by T043
// @modified-by T047
func scanFolder(ctx context.Context, res *ScanResult, syncDir, folder, id, selfID string, state map[string]store.SyncFile, filter Filter) {
	dir := filepath.Join(syncDir, folder)
	name, own, err := readSyncHeader(dir, id, selfID)
	if own {
		res.Warnings = append(res.Warnings, Warning{
			Folder: folder, Kind: WarnOwnInstanceFolder, Message: "the folder header has the own instance id; the folder is skipped",
		})
		return
	}
	if err != nil {
		res.Warnings = append(res.Warnings, Warning{
			Folder: folder, Kind: WarnBadHeader, Message: "instance.json is missing or bad: " + err.Error(),
		})
		return
	}
	batch := store.ImportBatch{Instance: store.ImportInstance{ID: id, Name: name, Folder: folder}}
	// A changed filter applies from the next import: read all files once.
	fp := filter.fingerprint()
	filterChanged := state[filterRowPath].Hash != fp
	if filterChanged {
		state = nil
	}
	// The tombstones come first: a note with a tombstoned pair is not imported.
	batch.Tombstones = scanTombstones(ctx, res, folder, filepath.Join(dir, tombstonesDirName), id)
	var cands []fileCand
	scanDir(ctx, res, &batch, &cands, filepath.Join(dir, cardsDirName), cardsDirName, state)
	resolveConflicts(res, &batch, cands)
	dropTombstoned(&batch)
	if filterChanged {
		batch.Files = append(batch.Files, store.SyncFile{
			InstanceID: id, RelPath: filterRowPath, MTime: time.Unix(0, 0).UTC(), Hash: fp,
		})
	}
	var dropped int
	batch.Cards, dropped = filter.apply(batch.Cards)
	res.Filtered += dropped
	if len(batch.Files) > 0 || len(batch.Tombstones) > 0 {
		res.Batches = append(res.Batches, batch)
	}
}

// scanTombstones reads tombstones/*.json of a foreign folder. A bad file gives
// a bad_tombstone warning and is skipped. Warning messages never contain file text.
//
// @created-by T041
// @spec FR-018
func scanTombstones(ctx context.Context, res *ScanResult, folder, dir, id string) []store.ImportTombstone {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			res.Warnings = append(res.Warnings, Warning{
				Folder: folder, RelPath: tombstonesDirName, Kind: WarnUnreadable, Message: "cannot list the folder",
			})
		}
		return nil
	}
	var out []store.ImportTombstone
	for _, e := range entries {
		if ctx.Err() != nil {
			return out
		}
		if ignoredName(e.Name()) || !e.Type().IsRegular() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		rel := path.Join(tombstonesDirName, e.Name())
		t, msg := readTombstone(filepath.Join(dir, e.Name()), strings.TrimSuffix(e.Name(), ".json"), id)
		if msg != "" {
			res.Warnings = append(res.Warnings, Warning{Folder: folder, RelPath: rel, Kind: WarnBadTombstone, Message: msg})
			res.SkippedBad++
			continue
		}
		out = append(out, t)
	}
	return out
}

// readTombstone reads and checks one tombstone file. It returns a fixed
// message, never file text, when the file is not usable.
//
// @created-by T041
// @spec FR-018
func readTombstone(full, nameUID, id string) (store.ImportTombstone, string) {
	ph, err := isPlaceholder(full)
	if err != nil {
		return store.ImportTombstone{}, "cannot check the file"
	}
	if ph {
		return store.ImportTombstone{}, "the file is a cloud placeholder and is not downloaded"
	}
	raw, err := readLimited(full, maxTombstoneSize)
	if errors.Is(err, errTooLarge) {
		return store.ImportTombstone{}, "the file is too large"
	}
	if err != nil {
		return store.ImportTombstone{}, "cannot read the file"
	}
	var f tombstoneFile
	if err := json.Unmarshal(raw, &f); err != nil {
		return store.ImportTombstone{}, "not valid JSON"
	}
	if f.Format != tombstoneFormat {
		return store.ImportTombstone{}, "unknown format"
	}
	if f.Origin != id || f.UID == "" || f.UID != nameUID {
		return store.ImportTombstone{}, "origin or uid differs from the folder or the file name"
	}
	at, err := time.Parse(time.RFC3339, f.DeletedAt)
	if err != nil {
		return store.ImportTombstone{}, "deleted_at is not valid"
	}
	return store.ImportTombstone{Origin: f.Origin, UID: f.UID, DeletedAt: at.UTC()}, ""
}

// dropTombstoned removes the cards and file rows of notes whose pair has a
// tombstone in the same batch (a tombstone wins over a note, R8).
//
// @created-by T041
// @spec FR-018
func dropTombstoned(b *store.ImportBatch) {
	if len(b.Tombstones) == 0 {
		return
	}
	dead := make(map[string]bool, len(b.Tombstones))
	for _, t := range b.Tombstones {
		dead[t.UID] = true
	}
	cards := b.Cards[:0]
	for _, c := range b.Cards {
		if !dead[c.UID] {
			cards = append(cards, c)
		}
	}
	b.Cards = cards
	files := b.Files[:0]
	for _, f := range b.Files {
		if !dead[f.UID] {
			files = append(files, f)
		}
	}
	b.Files = files
}

// readSyncHeader reads instance.json of a folder and checks its instance id.
// It returns the instance name of the header. own is true when the header has
// the own instance id selfID; this check comes before the folder name check.
// Errors never contain file text.
//
// @created-by T029
// @modified-by T043
func readSyncHeader(dir, id, selfID string) (name string, own bool, err error) {
	data, err := readLimited(filepath.Join(dir, instanceFileName), maxHeaderSize)
	if errors.Is(err, errTooLarge) {
		return "", false, errors.New("the file is too large")
	}
	if err != nil {
		return "", false, errors.New("cannot read the file")
	}
	var h syncHeader
	if err := json.Unmarshal(data, &h); err != nil {
		return "", false, errors.New("not valid JSON")
	}
	if selfID != "" && h.InstanceID == selfID {
		return "", true, nil
	}
	if h.InstanceID != id {
		return "", false, errors.New("instance_id differs from the folder name")
	}
	return redact.Default().Redact(h.Name).Text, false, nil
}

// fileCand is one note file seen by the walk of an instance folder. Files with
// the same uid are copies of one card (research R11).
//
// @created-by T043
type fileCand struct {
	rel   string
	uid   string
	hash  string
	mtime time.Time
	// row and card are set only for a file that was read in this run. A file
	// skipped as unchanged has no row (its state row stays) and no card.
	row     *store.SyncFile
	card    *store.ImportCard
	changed bool // not known, or its hash differs from the state row
}

// resolveConflicts turns the candidates of one folder into state rows, cards
// and conflict_copy warnings (research R11).
//
// The copies of one card are grouped by uid (the folder is the origin), not by
// file name. The copy with the later change time wins; when the times are equal
// the greater slash path wins, so the result never depends on the walk order.
// Only the winner gives a card, and only when it was read in this run and is
// new or changed, or when the group has different hashes (the store skips a
// card whose hash it already has). A copy with another hash than the winner
// gets a conflict_copy warning. The warning comes in every run while the
// conflict lasts, also for a copy that was skipped as unchanged (its hash comes
// from the state row). Every copy that was read keeps its state row, so a loser
// is not read again until it changes. Copies with the same hash are no conflict.
//
// @created-by T043
// @spec FR-011
func resolveConflicts(res *ScanResult, batch *store.ImportBatch, cands []fileCand) {
	groups := make(map[string][]int)
	var order []string
	for i, c := range cands {
		if c.row != nil {
			batch.Files = append(batch.Files, *c.row)
		}
		if _, seen := groups[c.uid]; !seen {
			order = append(order, c.uid)
		}
		groups[c.uid] = append(groups[c.uid], i)
	}
	for _, uid := range order {
		idx := groups[uid]
		win := idx[0]
		for _, i := range idx[1:] {
			c, w := cands[i], cands[win]
			if c.mtime.After(w.mtime) || (c.mtime.Equal(w.mtime) && c.rel > w.rel) {
				win = i
			}
		}
		conflict := false
		for _, i := range idx {
			if cands[i].hash != cands[win].hash {
				conflict = true
				res.SkippedBad++
				res.Warnings = append(res.Warnings, Warning{
					Folder: batch.Instance.Folder, RelPath: cands[i].rel, Kind: WarnConflictCopy,
					Message: "another copy of this card has a later change time and other content; this copy is not imported",
				})
			}
		}
		if w := cands[win]; w.card != nil && (w.changed || conflict) {
			batch.Cards = append(batch.Cards, *w.card)
		}
	}
}

// ignoredName reports whether a file name is a hidden or temporary name.
//
// @created-by T029
func ignoredName(name string) bool {
	return strings.HasPrefix(name, ".") || strings.HasPrefix(name, "~") || strings.HasSuffix(name, ".tmp")
}

// maxScanWorkers is the largest number of files that Scan reads at the same time.
const maxScanWorkers = 8

// scanJob is one item of the walk of a folder, in walk order: a folder warning
// (warn is set) or a note file to read.
//
// @created-by T049
type scanJob struct {
	warn      *Warning
	full, rel string
}

// scanOut is the result of one scanFile call.
//
// @created-by T049
type scanOut struct {
	warns     []Warning
	cand      *fileCand
	read      int
	unchanged int
}

// scanDir walks dir (slash path rel inside the instance folder), then reads its
// notes with a bounded pool of workers. The results are merged in walk order, so
// the output does not depend on the timing of the workers.
//
// @created-by T029
// @modified-by T043
// @modified-by T049
func scanDir(ctx context.Context, res *ScanResult, batch *store.ImportBatch, cands *[]fileCand, dir, rel string, state map[string]store.SyncFile) {
	var jobs []scanJob
	walkNotes(ctx, batch.Instance.Folder, &jobs, dir, rel)
	outs := make([]scanOut, len(jobs))
	workers := min(maxScanWorkers, runtime.GOMAXPROCS(0), len(jobs))
	var wg sync.WaitGroup
	next := make(chan int)
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range next {
				if jobs[i].warn == nil && ctx.Err() == nil {
					outs[i] = scanFile(batch.Instance, jobs[i].full, jobs[i].rel, state)
				}
			}
		}()
	}
	for i := range jobs {
		next <- i
	}
	close(next)
	wg.Wait()
	for i, o := range outs {
		if jobs[i].warn != nil {
			res.Warnings = append(res.Warnings, *jobs[i].warn)
			continue
		}
		res.Warnings = append(res.Warnings, o.warns...)
		res.SkippedBad += len(o.warns)
		res.Read += o.read
		res.Unchanged += o.unchanged
		if o.cand != nil {
			*cands = append(*cands, *o.cand)
		}
	}
}

// walkNotes lists the note files under dir in walk order. A folder that cannot
// be listed gives a warning job.
//
// @created-by T049
func walkNotes(ctx context.Context, folder string, jobs *[]scanJob, dir, rel string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			*jobs = append(*jobs, scanJob{warn: &Warning{
				Folder: folder, RelPath: rel, Kind: WarnUnreadable, Message: "cannot list the folder",
			}})
		}
		return
	}
	for _, e := range entries {
		if ctx.Err() != nil {
			return
		}
		if ignoredName(e.Name()) {
			continue
		}
		childRel := path.Join(rel, e.Name())
		childPath := filepath.Join(dir, e.Name())
		switch {
		case e.IsDir():
			walkNotes(ctx, folder, jobs, childPath, childRel)
		case e.Type().IsRegular() && strings.HasSuffix(e.Name(), ".md"):
			*jobs = append(*jobs, scanJob{full: childPath, rel: childRel})
		}
	}
}

// scanFile handles one note file: placeholder check, state check, read, parse.
// It touches no shared data, so workers can run it at the same time. The
// candidate (when set) goes to resolveConflicts, which decides about rows and
// cards. A file skipped as unchanged is a candidate too (from its state row),
// so a conflict with a new copy is found.
//
// @created-by T029
// @modified-by T033
// @modified-by T043
// @modified-by T049
func scanFile(inst store.ImportInstance, full, rel string, state map[string]store.SyncFile) scanOut {
	var out scanOut
	warn := func(kind, msg string) {
		out.warns = append(out.warns, Warning{Folder: inst.Folder, RelPath: rel, Kind: kind, Message: msg})
	}
	ph, err := isPlaceholder(full)
	if err != nil {
		warn(WarnUnreadable, "cannot check the file")
		return out
	}
	if ph {
		warn(WarnPlaceholder, "the file is a cloud placeholder and is not downloaded")
		return out
	}
	info, err := os.Stat(full)
	if err != nil {
		warn(WarnUnreadable, "cannot read the file attributes")
		return out
	}
	size, mtime := info.Size(), info.ModTime().UTC()
	old, known := state[rel]
	if known && old.Size == size && old.MTime.Equal(mtime) {
		out.unchanged++
		if old.UID != "" {
			out.cand = &fileCand{rel: rel, uid: old.UID, hash: old.Hash, mtime: mtime}
		}
		return out
	}
	if size > maxNoteSize {
		warn(WarnTooLarge, "the file is larger than the note size limit")
		return out
	}
	raw, err := readLimited(full, maxNoteSize)
	switch {
	case errors.Is(err, errTooLarge):
		warn(WarnTooLarge, "the file is larger than the note size limit")
		return out
	case err != nil:
		warn(WarnUnreadable, "cannot read the file")
		return out
	}
	out.read++
	note, err := ParseCardNote(raw, inst.ID)
	if err != nil {
		switch {
		case errors.Is(err, ErrPartial):
			warn(WarnPartial, "the note is cut or not fully synced; it will be read again")
		case errors.Is(err, ErrUnknownFormat):
			warn(WarnUnknownFormat, err.Error())
		default:
			warn(WarnBadFrontmatter, err.Error())
		}
		return out
	}
	// The change hash covers the whole file, so a change of the frontmatter
	// alone (importance, pinned, ...) is found. body_sha256 stays the check
	// for a cut file.
	sum := sha256.Sum256(raw)
	hash := hex.EncodeToString(sum[:])
	row := store.SyncFile{
		InstanceID: inst.ID, RelPath: rel, Size: size, MTime: mtime, Hash: hash, UID: note.UID,
	}
	changed := !known || old.Hash != hash
	if !changed {
		out.unchanged++
	}
	card := importCard(note, rel, hash)
	out.cand = &fileCand{
		rel: rel, uid: note.UID, hash: hash, mtime: mtime, row: &row, card: &card, changed: changed,
	}
	return out
}

// readLimited reads a file and returns errTooLarge when it holds more than
// limit bytes. It never reads more than limit+1 bytes.
//
// @created-by T033
// @spec FR-015
func readLimited(full string, limit int64) ([]byte, error) {
	f, err := os.Open(full) //nolint:gosec // the path comes from a walk of the sync folder
	if err != nil {
		return nil, err //nolint:wrapcheck // callers map every error to a fixed warning
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, err //nolint:wrapcheck // callers map every error to a fixed warning
	}
	if int64(len(data)) > limit {
		return nil, errTooLarge
	}
	return data, nil
}

// importCard maps a parsed note to a store import card.
//
// @created-by T029
func importCard(n ParsedNote, rel, hash string) store.ImportCard {
	c := store.ImportCard{
		UID: n.UID, OccurredAt: n.OccurredAt, Type: n.Type, Namespace: n.Namespace,
		Title: n.Title, Summary: n.Summary, Keywords: n.KeywordsRaw, Questions: n.QuestionsRaw,
		AtomsJSON: n.AtomsJSON, AtomsText: atomsText(n.AtomsJSON),
		Importance: n.Importance, Pinned: n.Pinned, Hash: hash, RelPath: rel,
	}
	if n.ProjectSlug != "" {
		c.Project = &store.ImportProject{Slug: n.ProjectSlug, Name: n.ProjectName}
	}
	for _, e := range n.Entities {
		c.Entities = append(c.Entities, store.ImportEntity{Kind: e.Kind, Name: e.Name})
	}
	for _, l := range n.Links {
		c.Links = append(c.Links, store.ImportLink{Relation: l.Relation, UID: l.UID, Origin: l.Origin})
	}
	return c
}

// atomsText builds the search text of the atoms as the carder does: one
// "type: text" line per atom ("text" alone when the atom has no type).
//
// @created-by T029
// @modified-by T031
func atomsText(atomsJSON string) string {
	var atoms []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if err := json.Unmarshal([]byte(atomsJSON), &atoms); err != nil {
		return ""
	}
	lines := make([]string, len(atoms))
	for i, a := range atoms {
		lines[i] = a.Text
		if a.Type != "" {
			lines[i] = a.Type + ": " + a.Text
		}
	}
	return strings.Join(lines, "\n")
}
