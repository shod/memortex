package obsidian

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/pkg/redact"
)

// Report is the result of one export run.
//
// @created-by T012
// @modified-by phase-5-review
// @spec FR-016
type Report struct {
	Written   int // new paths
	Updated   int // existing paths with a new hash, or a missing file
	Removed   int // paths removed
	Unchanged int // paths skipped
	Failed    int // notes that could not be written or removed
	BadAtoms  int // cards whose atom JSON did not parse
	Duration  time.Duration

	// Failures lists every failed note without a path, a title or an error
	// text, so a caller can log one warning per note (research R12).
	Failures []NoteFailure

	// RemovedCardKeys lists the keys ("card:<id>") of the card notes whose
	// files the run removed and whose cards are not in the snapshot any more.
	// The sync mode uses them to write tombstones.
	//
	// @created-by T025
	// @spec FR-018
	RemovedCardKeys []string
}

// ExportOptions switches Export to the sync mode.
//
// @created-by T025
// @spec FR-006
type ExportOptions struct {
	// Sync writes the card notes in the sync format: the machine fields in the
	// frontmatter and the card uid as the file name.
	Sync bool
}

// NoteFailure describes one failed note: its kind, its card, entity or
// project id (0 when the manifest entry has no id) and a stable error class.
// It holds no path, no title and no error text.
//
// @created-by phase-5-review
// @spec FR-016
type NoteFailure struct {
	Kind  string
	ID    int64
	Class string
}

// ErrorClass returns a stable short class of err for logs: permission,
// not_exist, canceled, unsafe_path, or else the type name of the innermost
// error. It never returns the error text.
//
// @created-by phase-5-review
// @spec FR-016
func ErrorClass(err error) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, errUnsafePath):
		return "unsafe_path"
	case errors.Is(err, fs.ErrPermission):
		return "permission"
	case errors.Is(err, fs.ErrNotExist):
		return "not_exist"
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return "canceled"
	}
	for {
		next := errors.Unwrap(err)
		if next == nil {
			return fmt.Sprintf("%T", err)
		}
		err = next
	}
}

// failureOf builds a NoteFailure from a manifest kind, key and an error.
//
// @created-by phase-5-review
func failureOf(kind, key string, err error) NoteFailure {
	if kind == "" {
		kind = "unknown"
	}
	var id int64
	if _, num, ok := strings.Cut(key, ":"); ok {
		id, _ = strconv.ParseInt(num, 10, 64)
	}
	return NoteFailure{Kind: kind, ID: id, Class: ErrorClass(err)}
}

// renameFile moves a finished temp file over its target. It is the last step
// of every note write. It is a package variable only so that tests can make
// the step fail and prove that no half-written note appears (FR-015).
// Production code never changes it.
//
// @created-by T012
// @spec FR-015
var renameFile = os.Rename

// Export syncs the snapshot into the folder dir as Markdown notes.
//
// It compares the hash of every planned note with the manifest and the file
// on disk, and writes only changed or missing notes (research R2). Manifest
// paths that are not planned any more (old keys, old names) are removed with
// their file, then export-made folders that became empty are removed. A path
// that is not in the manifest is never touched. The pending manifest written
// before the writes still lists the old paths, and a path leaves the manifest
// only after its file is gone (research R4). A per-note error counts in
// Report.Failed and does not stop the run.
//
// Report counting: a path that is not in the manifest and is written counts
// as Written; a path that is in the manifest and is written again (new hash
// or missing file) counts as Updated; a removed file counts as Removed (a
// rename is one Written and one Removed); equal hash plus an existing file
// counts as Unchanged; a failed write or removal counts only as Failed.
//
// @created-by T012
// @modified-by T013
// @modified-by T018
// @modified-by T025
// @modified-by phase-5-review
// @spec FR-001
// @spec FR-010
// @spec FR-011
// @spec FR-012
// @spec FR-016
func Export(ctx context.Context, snap store.ExportSnapshot, dir string, opts ...ExportOptions) (Report, error) {
	sync := len(opts) > 0 && opts[0].Sync
	start := time.Now()
	var rep Report

	if err := os.MkdirAll(dir, 0o750); err != nil {
		return rep, fmt.Errorf("obsidian: create export folder: %w", err)
	}

	notes := buildNotes(snap, sync)
	for _, n := range notes {
		if n.BadAtoms {
			rep.BadAtoms++
		}
	}

	old := LoadManifest(dir)
	m := newManifest()
	// Old entries stay in the manifest until their file is removed.
	for p, e := range old.Notes {
		m.Notes[p] = e
	}
	planned := make(map[string]bool, len(notes))
	var todo []Note
	for _, n := range notes {
		planned[n.RelPath] = true
		prev, existed := old.Notes[n.RelPath]
		if existed && prev.State == StateDone && prev.Hash == n.Hash && isRegularFile(dir, n.RelPath) {
			rep.Unchanged++
			m.Notes[n.RelPath] = ManifestEntry{Kind: string(n.Kind), Key: n.Key, Hash: n.Hash, State: StateDone}
			continue
		}
		// A pending path keeps its old hash, so a failed write is retried.
		m.Notes[n.RelPath] = ManifestEntry{Kind: string(n.Kind), Key: n.Key, Hash: prev.Hash, State: StatePending}
		todo = append(todo, n)
	}
	if err := SaveManifest(dir, m); err != nil {
		return rep, err
	}

	finish := func(err error) (Report, error) {
		rep.Duration = time.Since(start)
		if serr := SaveManifest(dir, m); serr != nil && err == nil {
			err = serr
		}
		return rep, err
	}

	for _, n := range todo {
		if err := ctx.Err(); err != nil {
			return finish(err)
		}
		if err := writeNote(dir, n); err != nil {
			rep.Failed++
			rep.Failures = append(rep.Failures, failureOf(string(n.Kind), n.Key, err))
			continue
		}
		if _, existed := old.Notes[n.RelPath]; existed {
			rep.Updated++
		} else {
			rep.Written++
		}
		m.Notes[n.RelPath] = ManifestEntry{Kind: string(n.Kind), Key: n.Key, Hash: n.Hash, State: StateDone}
	}

	removeStale(ctx, dir, old, planned, notes, &m, &rep)
	return finish(ctx.Err())
}

// writeNote writes one note atomically and creates its folder.
//
// @created-by T018
// @spec FR-015
func writeNote(dir string, n Note) error {
	full := filepath.Join(dir, filepath.FromSlash(n.RelPath))
	if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
		return err
	}
	return writeAtomic(full, n.Body, renameFile)
}

// isRegularFile reports whether the manifest path rel exists under dir as a
// regular file.
//
// @created-by T018
// @spec FR-010
func isRegularFile(dir, rel string) bool {
	info, err := os.Stat(filepath.Join(dir, filepath.FromSlash(rel)))
	return err == nil && info.Mode().IsRegular()
}

// removeStale removes every manifest path that is not planned, then the
// export-made folders that became empty. A path leaves the manifest only
// after its file is removed or is already missing. An unsafe path is never
// touched: it counts as Failed and leaves the manifest.
//
// A stale path that is the same file as a planned path (a case-only rename on
// a case-insensitive file system) is not removed: the run wrote or kept that
// file. Its entry leaves the manifest and the file gets the new name casing.
//
// @created-by T018
// @modified-by T025
// @modified-by phase-5-review
// @spec FR-011
// @spec FR-012
func removeStale(ctx context.Context, dir string, old Manifest, planned map[string]bool, notes []Note, m *Manifest, rep *Report) {
	keys := make(map[string]bool, len(notes))
	for _, n := range notes {
		keys[n.Key] = true
	}
	stale := make([]string, 0)
	for p := range old.Notes {
		if !planned[p] {
			stale = append(stale, p)
		}
	}
	sort.Strings(stale)
	byFold := foldIndex(planned)

	var parents []string
	for _, p := range stale {
		if ctx.Err() != nil {
			break
		}
		if keepSameFile(dir, p, byFold) {
			delete(m.Notes, p)
			continue
		}
		removed, err := removeManifestFile(dir, p)
		switch {
		case errors.Is(err, errUnsafePath):
			rep.Failed++
			rep.Failures = append(rep.Failures, failureOf(old.Notes[p].Kind, old.Notes[p].Key, err))
			delete(m.Notes, p)
		case err != nil:
			rep.Failed++
			rep.Failures = append(rep.Failures, failureOf(old.Notes[p].Kind, old.Notes[p].Key, err))
		default:
			if e := old.Notes[p]; e.Kind == string(KindCard) && !keys[e.Key] {
				rep.RemovedCardKeys = append(rep.RemovedCardKeys, e.Key)
			}
			if removed {
				rep.Removed++
				parents = append(parents, path.Dir(p))
			}
			delete(m.Notes, p)
		}
	}
	removeEmptyFolders(dir, parents)
}

// foldIndex maps the lower-case form of every planned path to the planned
// paths with that form. Only these can be the same file as a stale path on a
// case-insensitive file system, so keepSameFile stats them and not every
// planned path (one run stays linear in the number of notes).
//
// @created-by phase-5-review
// @spec FR-011
func foldIndex(planned map[string]bool) map[string][]string {
	idx := make(map[string][]string, len(planned))
	for q := range planned {
		k := strings.ToLower(q)
		idx[k] = append(idx[k], q)
	}
	return idx
}

// keepSameFile reports whether the stale manifest path stale is the same file
// as a planned path. On a case-insensitive file system a case-only rename
// gives two names for one file. It then fixes the name casing on disk to the
// planned one and returns true, so the caller must not remove the file.
//
// @created-by phase-5-review
// @spec FR-011
func keepSameFile(dir, stale string, byFold map[string][]string) bool {
	candidates := byFold[strings.ToLower(stale)]
	if len(candidates) == 0 {
		return false
	}
	full, err := safeFullPath(dir, stale)
	if err != nil {
		return false
	}
	staleInfo, err := os.Stat(full)
	if err != nil {
		return false
	}
	for _, q := range candidates {
		if q == stale {
			continue
		}
		info, err := os.Stat(filepath.Join(dir, filepath.FromSlash(q)))
		if err == nil && os.SameFile(staleInfo, info) {
			fixCasing(dir, q)
			return true
		}
	}
	return false
}

// fixCasing renames every element of the planned path rel to its planned
// casing when the file system kept the old casing. It renames through a temp
// name, because a direct case-only rename is not safe on every system. A
// failure is ignored: the note stays readable under its old casing.
//
// @created-by phase-5-review
func fixCasing(dir, rel string) {
	cur := dir
	for _, want := range strings.Split(rel, "/") {
		entries, err := os.ReadDir(cur)
		if err != nil {
			return
		}
		have := ""
		for _, e := range entries {
			if e.Name() == want {
				have = ""
				break
			}
			if strings.EqualFold(e.Name(), want) {
				have = e.Name()
			}
		}
		if have != "" {
			from := filepath.Join(cur, have)
			tmp, err := os.MkdirTemp(cur, ".memortex-case-*")
			if err != nil {
				return
			}
			mid := filepath.Join(tmp, "x")
			if os.Rename(from, mid) != nil {
				_ = os.Remove(tmp)
				return
			}
			if os.Rename(mid, filepath.Join(cur, want)) != nil {
				_ = os.Rename(mid, from)
				_ = os.Remove(tmp)
				return
			}
			_ = os.Remove(tmp)
		}
		cur = filepath.Join(cur, want)
	}
}

// errUnsafePath marks a manifest path that must not be removed.
//
// @created-by T018
var errUnsafePath = errors.New("obsidian: unsafe manifest path")

// safeFullPath resolves a manifest path under dir. It refuses an empty path,
// the manifest file, an absolute path, a path with a .. element and a path
// that leaves dir after Clean (a manifest file may be edited by hand).
//
// @created-by T018
// @spec FR-012
func safeFullPath(dir, rel string) (string, error) {
	native := filepath.FromSlash(rel)
	if rel == "" || rel == ManifestFile || filepath.IsAbs(native) || filepath.VolumeName(native) != "" ||
		strings.HasPrefix(rel, "/") || strings.HasPrefix(rel, `\`) {
		return "", errUnsafePath
	}
	for _, part := range strings.FieldsFunc(rel, func(r rune) bool { return r == '/' || r == '\\' }) {
		if part == ".." {
			return "", errUnsafePath
		}
	}
	base := filepath.Clean(dir)
	full := filepath.Clean(filepath.Join(base, native))
	back, err := filepath.Rel(base, full)
	if err != nil || back == "." || back == ".." || strings.HasPrefix(back, ".."+string(filepath.Separator)) {
		return "", errUnsafePath
	}
	return full, nil
}

// insideDir reports whether target, with symbolic links resolved, is inside
// dir with symbolic links resolved.
//
// @created-by T018
// @spec FR-012
func insideDir(dir, target string) bool {
	base, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return false
	}
	resolved, err := filepath.EvalSymlinks(target)
	if err != nil {
		return false
	}
	back, err := filepath.Rel(base, resolved)
	return err == nil && back != ".." && !strings.HasPrefix(back, ".."+string(filepath.Separator))
}

// plainParents reports whether every folder between dir and the file full is
// a plain folder. A symbolic link or a Windows junction is not: Go does not
// resolve a junction in EvalSymlinks, so insideDir alone does not catch it.
//
// @created-by phase-5-review
// @spec FR-012
func plainParents(dir, full string) bool {
	back, err := filepath.Rel(filepath.Clean(dir), filepath.Dir(full))
	if err != nil {
		return false
	}
	cur := filepath.Clean(dir)
	if back == "." {
		return true
	}
	for _, part := range strings.Split(back, string(filepath.Separator)) {
		cur = filepath.Join(cur, part)
		info, err := os.Lstat(cur)
		if err != nil || info.Mode().Type() != fs.ModeDir {
			return false
		}
	}
	return true
}

// removeManifestFile removes the regular file of one manifest path. It returns
// true when it removed a file and false when the file was already missing.
// It never removes a folder or a link, and never leaves dir.
//
// @created-by T018
// @modified-by phase-5-review
// @spec FR-012
func removeManifestFile(dir, rel string) (bool, error) {
	full, err := safeFullPath(dir, rel)
	if err != nil {
		return false, err
	}
	info, err := os.Lstat(full)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !info.Mode().IsRegular() || !plainParents(dir, full) || !insideDir(dir, filepath.Dir(full)) {
		return false, errUnsafePath
	}
	if err := os.Remove(full); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return false, nil
		}
		return false, err
	}
	return true, nil
}

// removeEmptyFolders removes the folders of removed notes when they are
// empty, and their empty parents. It never removes dir or a top-level folder
// of dir, and never a folder that is not empty.
//
// @created-by T018
// @spec FR-011
// @spec FR-012
func removeEmptyFolders(dir string, relDirs []string) {
	seen := map[string]bool{}
	for _, rel := range relDirs {
		for strings.Contains(rel, "/") && !seen[rel] {
			seen[rel] = true
			full, err := safeFullPath(dir, rel)
			if err != nil || !insideDir(dir, full) {
				break
			}
			entries, err := os.ReadDir(full)
			if err != nil || len(entries) > 0 {
				break
			}
			if err := os.Remove(full); err != nil {
				break
			}
			rel = path.Dir(rel)
		}
	}
}

// redactSnapshot returns a copy of the snapshot with every text field
// redacted. Note names, file paths and note bodies are built only from this
// copy, so a secret never reaches a file name (research R8, FR-017).
//
// @created-by T016
// @spec FR-017
func redactSnapshot(snap store.ExportSnapshot) store.ExportSnapshot {
	out := store.ExportSnapshot{
		Cards:    make([]store.ExportCard, 0, len(snap.Cards)),
		Entities: make([]store.Entity, 0, len(snap.Entities)),
		Projects: make([]store.ExportProject, 0, len(snap.Projects)),
	}
	for _, c := range snap.Cards {
		c.Card = redactCard(c.Card)
		c.Source = redactSource(c.Source)
		links := make([]store.ExportLink, len(c.Links))
		for i, l := range c.Links {
			l.Relation = redactText(l.Relation)
			links[i] = l
		}
		c.Links = links
		out.Cards = append(out.Cards, c)
	}
	for _, e := range snap.Entities {
		e.Kind = redactText(e.Kind)
		e.Name = redactText(e.Name)
		e.DisplayName = redactText(e.DisplayName)
		out.Entities = append(out.Entities, e)
	}
	for _, p := range snap.Projects {
		p.Slug = redactText(p.Slug)
		p.Name = redactText(p.Name)
		p.Namespace = redactText(p.Namespace)
		out.Projects = append(out.Projects, p)
	}
	return out
}

// buildNotes turns the snapshot into redacted, rendered notes: one note per
// card, per entity and per project. The snapshot is redacted first, then the
// name table is built from the redacted text (FR-009, FR-017).
//
// @created-by T013
// @modified-by T016
// @modified-by T025
// @spec FR-007
// @spec FR-017
func buildNotes(raw store.ExportSnapshot, sync bool) []Note {
	snap := redactSnapshot(raw)
	names := buildNameTable(snap)

	projects := make(map[int64]store.ExportProject, len(snap.Projects))
	for _, p := range snap.Projects {
		projects[p.ID] = p
	}
	entities := make(map[int64]store.Entity, len(snap.Entities))
	for _, e := range snap.Entities {
		entities[e.ID] = e
	}
	titles := make(map[int64]string, len(snap.Cards))
	for _, c := range snap.Cards {
		titles[c.Card.ID] = c.Card.Title
	}

	notes := make([]Note, 0, len(snap.Cards)+len(snap.Entities)+len(snap.Projects))
	for _, c := range snap.Cards {
		v := ExportCardView{Card: c.Card, Source: c.Source}
		if c.ProjectID != nil {
			if p, ok := projects[*c.ProjectID]; ok {
				v.ProjectSlug = p.Slug
				v.ProjectName = p.Name
				v.ProjectLink = names.Projects[p.ID]
			}
		}
		for _, l := range c.Links {
			if sync && l.Outgoing && l.Manual && l.OtherUID != "" {
				v.SyncLinks = append(v.SyncLinks, SyncLink{
					Relation: l.Relation, TargetUID: l.OtherUID, TargetOrigin: l.OtherOrigin,
				})
			}
			// A missing target gives an empty name; the renderer drops it (FR-008).
			v.Related = append(v.Related, RelatedLink{
				LinkName: names.Cards[l.OtherID],
				Title:    titles[l.OtherID],
				Relation: l.Relation,
				Incoming: !l.Outgoing,
			})
		}
		for _, id := range c.EntityIDs {
			if e, ok := entities[id]; ok {
				v.Entities = append(v.Entities, EntityLink{LinkName: names.Entities[id], Display: e.DisplayName, Kind: e.Kind})
			}
		}
		sort.Slice(v.SyncLinks, func(i, j int) bool {
			a, b := v.SyncLinks[i], v.SyncLinks[j]
			return a.Relation+" "+a.TargetUID+"@"+a.TargetOrigin < b.Relation+" "+b.TargetUID+"@"+b.TargetOrigin
		})
		notes = append(notes, RenderCard(v, RenderOptions{Sync: sync}))
	}
	for _, e := range snap.Entities {
		notes = append(notes, RenderEntity(EntityView{
			ID: e.ID, Kind: e.Kind, Display: e.DisplayName, LinkName: names.Entities[e.ID],
		}))
	}
	for _, p := range snap.Projects {
		notes = append(notes, RenderProject(ProjectView{
			ID: p.ID, Slug: p.Slug, Name: p.Name, Namespace: p.Namespace, LinkName: names.Projects[p.ID],
		}))
	}
	return notes
}

// redactText masks secrets in one text field.
//
// @created-by T013
// @spec FR-017
func redactText(s string) string {
	return redact.Default().Redact(s).Text
}

// redactCard returns a copy of the card with every text field redacted.
//
// @created-by T013
// @spec FR-017
func redactCard(c store.Card) store.Card {
	c.Type = redactText(c.Type)
	c.Namespace = redactText(c.Namespace)
	c.Title = redactText(c.Title)
	c.Summary = redactText(c.Summary)
	c.Keywords = redactText(c.Keywords)
	c.Questions = redactText(c.Questions)
	c.AtomsJSON = redactAtomsJSON(c.AtomsJSON)
	c.AtomsText = redactText(c.AtomsText)
	return c
}

// brokenAtomsJSON replaces atom JSON that does not parse. It is invalid JSON
// too, so the renderer sets BadAtoms and the raw text never leaks.
const brokenAtomsJSON = "["

// redactAtomsJSON parses the atom JSON, redacts the type and text of every
// atom and marshals the result again. Redacting the raw JSON would not work:
// a new line is the two characters \n there, so line-anchored rules miss a
// secret inside an atom, and a match could break a JSON escape.
//
// @created-by T013
// @spec FR-017
func redactAtomsJSON(raw string) string {
	if strings.TrimSpace(raw) == "" {
		return raw
	}
	var atoms []cardAtom
	if err := json.Unmarshal([]byte(raw), &atoms); err != nil {
		return brokenAtomsJSON
	}
	for i := range atoms {
		atoms[i].Type = redactText(atoms[i].Type)
		atoms[i].Text = redactText(atoms[i].Text)
	}
	out, err := json.Marshal(atoms)
	if err != nil {
		return brokenAtomsJSON
	}
	return string(out)
}

// redactSource returns a copy of the source record with every text field redacted.
//
// @created-by T013
// @spec FR-017
func redactSource(s store.SourceRef) store.SourceRef {
	s.SourceName = redactText(s.SourceName)
	s.RecordID = redactText(s.RecordID)
	s.RecordKind = redactText(s.RecordKind)
	s.RecordTitle = redactText(s.RecordTitle)
	s.Location = redactText(s.Location)
	return s
}

// writeAtomic writes data to a temp file in the folder of path, syncs it,
// closes it and calls rename as the last step. On any error it removes the
// temp file, so no half-written file stays (research R6, FR-015).
//
// @created-by T013
// @spec FR-015
func writeAtomic(path string, data []byte, rename func(oldpath, newpath string) error) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	fail := func(err error) error {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		return fail(err)
	}
	if err := tmp.Sync(); err != nil {
		return fail(err)
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	if err := rename(tmpName, path); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	return nil
}
