package brainsync

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/shod/memortex/internal/export/obsidian"
	"github.com/shod/memortex/internal/store"
)

// headerFormat is the format number of the instance.json header in a sync folder.
const headerFormat = 1

// headerTimeLayout is the written_at layout: RFC 3339 UTC with milliseconds.
const headerTimeLayout = "2006-01-02T15:04:05.000Z"

// tombstoneFormat is the format number of a tombstone file.
const tombstoneFormat = 1

// tombstonesDirName is the folder of the deletion markers inside an instance folder.
const tombstonesDirName = "tombstones"

// tombstoneTTL is the age after which the origin removes its own tombstones (research R8).
const tombstoneTTL = 30 * 24 * time.Hour

// tombstoneFile is the content of tombstones/<uid>.json.
//
// @created-by T041
// @spec FR-018
type tombstoneFile struct {
	Format    int    `json:"format"`
	Origin    string `json:"origin"`
	UID       string `json:"uid"`
	DeletedAt string `json:"deleted_at"`
}

// instanceHeader is the header file instance.json of an instance folder.
//
// @created-by T030
type instanceHeader struct {
	Format     int    `json:"format"`
	InstanceID string `json:"instance_id"`
	Name       string `json:"name"`
	WrittenAt  string `json:"written_at"`
}

// ExportReport is the result of one Export run.
//
// @created-by T023
type ExportReport struct {
	// Notes is the report of the note writer for the own instance folder.
	Notes obsidian.Report
	// HeaderWritten is true when instance.json was created or changed in this run.
	HeaderWritten bool
	// FilteredOut is the number of card notes removed in this run because the
	// filter drops their live card.
	//
	// @created-by T002
	FilteredOut int
	// Tombstones is the number of card notes removed in this run because their
	// card is gone. It equals len(Notes.RemovedCardKeys) - FilteredOut.
	//
	// @created-by T002
	Tombstones int
}

// Export writes the own instance folder <syncDir>/<FolderName(self)>/: the
// header file instance.json and the sync-mode notes of the snapshot.
//
// The header is rewritten only when it is missing or its format, instance id
// or name differ; written_at alone never causes a rewrite. Nothing is written
// outside the own instance folder.
//
// @created-by T023
// Before the notes are written, the export writes a tombstone for every own
// card whose note is in the manifest and whose card left the snapshot, so a
// crash between the two steps never loses a delete (research R8). It then
// removes own tombstones older than 30 days.
//
// @modified-by T030
// @modified-by T041
// The filter selects the cards that the notes contain. The export writes
// tombstones from the full snapshot, so a card that the filter drops gets no
// tombstone. Its note is removed by the note writer as a stale note.
//
// @modified-by T002
// @modified-by T012
// @modified-by T015
// @spec FR-001, FR-005, FR-007, FR-018
func Export(ctx context.Context, snap store.ExportSnapshot, syncDir string, self Instance, filter ExportFilter) (ExportReport, error) {
	folder := filepath.Join(syncDir, FolderName(self))
	if err := os.MkdirAll(folder, 0o750); err != nil {
		return ExportReport{}, fmt.Errorf("create instance folder: %w", err)
	}

	var rep ExportReport
	written, err := writeHeader(folder, self)
	if err != nil {
		return rep, err
	}
	rep.HeaderWritten = written

	// Tombstones use the full snapshot: a card that the filter drops is still
	// live, so it never gets a tombstone (FR-005, FR-007).
	if err := writeTombstones(folder, snap, self); err != nil {
		return rep, err
	}

	kept, dropped := filter.apply(snap)
	// RemovedCardKeys holds note keys ("card:<id>"), not uids. Map them to uids
	// with the manifest before the note writer changes it.
	keyUID := cardKeyUIDs(folder)
	notes, err := obsidian.Export(ctx, kept, folder, obsidian.ExportOptions{Sync: true})
	rep.Notes = notes
	if err != nil {
		return rep, fmt.Errorf("export notes: %w", err)
	}
	if err := pruneTombstones(folder, time.Now()); err != nil {
		return rep, err
	}
	// A key is in RemovedCardKeys only after the note was removed. A failed
	// removal is not in it, so it is neither filtered out nor a tombstone
	// (research R3). A removed note whose card the filter drops is filtered out.
	for _, key := range rep.Notes.RemovedCardKeys {
		if dropped[keyUID[key]] {
			rep.FilteredOut++
		}
	}
	rep.Tombstones = len(rep.Notes.RemovedCardKeys) - rep.FilteredOut
	return rep, nil
}

// cardKeyUIDs maps the note key of every card note in the manifest to the uid
// of the card. The uid is the file name of the note, as in removedUIDs.
//
// @created-by T015
func cardKeyUIDs(folder string) map[string]string {
	out := map[string]string{}
	for p, e := range obsidian.LoadManifest(folder).Notes {
		if e.Kind != string(obsidian.KindCard) {
			continue
		}
		if uid, ok := strings.CutSuffix(path.Base(p), ".md"); ok && uid != "" {
			out[e.Key] = uid
		}
	}
	return out
}

// removedUIDs returns the uids of the card notes that the manifest lists and
// whose card is not in the snapshot. The uid is the file name of the note.
//
// @created-by T041
// @spec FR-018
func removedUIDs(folder string, snap store.ExportSnapshot) []string {
	// A card is live by its uid: re-carding keeps the uid but gives a new local id.
	live := make(map[string]bool, len(snap.Cards))
	for _, c := range snap.Cards {
		live[c.Card.UID] = true
	}
	seen := map[string]bool{}
	var uids []string
	for p, e := range obsidian.LoadManifest(folder).Notes {
		if e.Kind != string(obsidian.KindCard) {
			continue
		}
		uid, ok := strings.CutSuffix(path.Base(p), ".md")
		if !ok || uid == "" || seen[uid] || live[uid] {
			continue
		}
		seen[uid] = true
		uids = append(uids, uid)
	}
	return uids
}

// writeTombstones writes tombstones/<uid>.json for every removed own card. An
// existing tombstone is not written again.
//
// @created-by T041
// @spec FR-018
func writeTombstones(folder string, snap store.ExportSnapshot, self Instance) error {
	// A live card never keeps an own tombstone: remove one left by an older run.
	for _, c := range snap.Cards {
		stale := filepath.Join(folder, tombstonesDirName, c.Card.UID+".json")
		if err := os.Remove(stale); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("remove tombstone of a live card: %w", err)
		}
	}
	uids := removedUIDs(folder, snap)
	if len(uids) == 0 {
		return nil
	}
	dir := filepath.Join(folder, tombstonesDirName)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return fmt.Errorf("create tombstone folder: %w", err)
	}
	for _, uid := range uids {
		name := uid + ".json"
		if _, err := os.Stat(filepath.Join(dir, name)); err == nil {
			continue
		}
		data, err := json.Marshal(tombstoneFile{
			Format: tombstoneFormat, Origin: self.ID, UID: uid,
			DeletedAt: time.Now().UTC().Format(headerTimeLayout),
		})
		if err != nil {
			return fmt.Errorf("encode tombstone: %w", err)
		}
		if err := writeFileAtomic(dir, name, ".tombstone-*.tmp", append(data, '\n')); err != nil {
			return err
		}
	}
	return nil
}

// pruneTombstones removes the own tombstones whose deleted_at is older than
// tombstoneTTL. A file that does not parse is kept.
//
// @created-by T041
// @spec FR-018
func pruneTombstones(folder string, now time.Time) error {
	dir := filepath.Join(folder, tombstonesDirName)
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("list tombstones: %w", err)
	}
	for _, e := range entries {
		if !e.Type().IsRegular() || !strings.HasSuffix(e.Name(), ".json") || ignoredName(e.Name()) {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(dir, e.Name())) //nolint:gosec // file name from a listing of the own tombstone folder
		if err != nil {
			continue
		}
		var t tombstoneFile
		if json.Unmarshal(raw, &t) != nil {
			continue
		}
		at, err := time.Parse(time.RFC3339, t.DeletedAt)
		if err != nil || now.Sub(at) <= tombstoneTTL {
			continue
		}
		if err := os.Remove(filepath.Join(dir, e.Name())); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("remove old tombstone: %w", err)
		}
	}
	return nil
}

// writeHeader writes <folder>/instance.json when it is missing or differs in
// format, instance id or name. It reports whether the file was written.
//
// @created-by T030
func writeHeader(folder string, self Instance) (bool, error) {
	path := filepath.Join(folder, instanceFileName)
	if raw, err := os.ReadFile(path); err == nil { //nolint:gosec // fixed header file name inside the own instance folder
		var cur instanceHeader
		if json.Unmarshal(raw, &cur) == nil &&
			cur.Format == headerFormat && cur.InstanceID == self.ID && cur.Name == self.Name {
			return false, nil
		}
	}

	data, err := json.MarshalIndent(instanceHeader{
		Format:     headerFormat,
		InstanceID: self.ID,
		Name:       self.Name,
		WrittenAt:  time.Now().UTC().Format(headerTimeLayout),
	}, "", "  ")
	if err != nil {
		return false, fmt.Errorf("encode header: %w", err)
	}
	data = append(data, '\n')
	if err := writeFileAtomic(folder, instanceFileName, ".instance-*.tmp", data); err != nil {
		return false, err
	}
	return true, nil
}

// writeFileAtomic writes data to <dir>/<name>: a temp file in the same
// directory, synced to disk, then renamed into place.
//
// @created-by T030
func writeFileAtomic(dir, name, tmpPattern string, data []byte) error {
	tmp, err := os.CreateTemp(dir, tmpPattern)
	if err != nil {
		return fmt.Errorf("create temp file: %w", err)
	}
	tmpPath := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return fmt.Errorf("write temp file: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return fmt.Errorf("sync temp file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("close temp file: %w", err)
	}
	if err := os.Rename(tmpPath, filepath.Join(dir, name)); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("rename temp file: %w", err)
	}
	return nil
}
