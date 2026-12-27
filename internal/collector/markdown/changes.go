package markdown

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/pkg/redact"
)

// scan is the set of files that one Sync looks at.
//
// Cands are the files that exist and pass the walk rules. Missing holds the
// masked paths that the watcher reported but that no longer exist; it is used
// only by a dirty pass. A full pass leaves it empty and treats every stored
// path that is not a candidate as gone.
//
// @created-by T029
// @modified-by phase-7-review
type scan struct {
	Cands   []Candidate
	Missing []string
	// Unreadable holds the masked relative folders that the walk could not list. Their
	// files are neither candidates nor gone: nothing is known about them (FR-033).
	Unreadable []string
}

// MarkDirty gives the Collector the absolute paths that the watcher saw
// change. The next Sync with SyncDirty processes only these paths and the move
// check for them. It is safe for concurrent use: the watcher goroutine calls it
// while a Sync may run.
//
// @created-by T024
// @modified-by T029
func (c *Collector) MarkDirty(paths []string) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.dirty == nil {
		c.dirty = make(map[string]struct{}, len(paths))
	}

	for _, p := range paths {
		c.dirty[p] = struct{}{}
	}
}

// takeDirty returns the dirty paths and clears the set.
//
// @created-by T029
func (c *Collector) takeDirty() []string {
	c.mu.Lock()
	defer c.mu.Unlock()

	out := make([]string, 0, len(c.dirty))
	for p := range c.dirty {
		out = append(out, p)
	}

	c.dirty = nil

	slices.Sort(out)

	return out
}

// now returns the time of the clock option or the system time.
//
// @created-by T029
func (c *Collector) now() time.Time {
	if c.opts.Clock != nil {
		return c.opts.Clock()
	}

	return time.Now()
}

// rules builds the walk rules of this Collector.
//
// @created-by T029
func (c *Collector) rules(globs Globs) Rules {
	return Rules{Exclude: globs, SkipRoots: c.opts.SkipRoots, OtherSources: c.opts.OtherSources, Mask: c.maskPath, MaskDir: c.maskDirPath}
}

// WatchRules returns the walk rules of this Collector for a watcher: the same
// excludes, skipped folders and other sources that a sync uses. A bad exclude
// pattern is dropped, as in Sync.
//
// @created-by T032
func (c *Collector) WatchRules() Rules {
	globs, _ := CompileGlobs(c.opts.Config.Exclude, runtime.GOOS == "windows")

	return c.rules(globs)
}

// Root returns the root folder of this Collector.
//
// @created-by T032
func (c *Collector) Root() string { return c.opts.Root }

// scanFull walks the whole root.
//
// @created-by T029
// @modified-by phase-7-review
func (c *Collector) scanFull(ctx context.Context, rules Rules) (scan, error) {
	w, err := walkTree(ctx, c.opts.Root, rules)

	return scan{Cands: w.Cands, Unreadable: w.Unreadable}, err
}

// scanDirty turns the dirty absolute paths into candidates and missing paths.
// A dirty folder stands for every candidate under it.
//
// @created-by T029
func (c *Collector) scanDirty(ctx context.Context, rules Rules, dirty []string) (scan, error) {
	var (
		out  scan
		dirs []string
		seen = make(map[string]struct{}, len(dirty))
	)

	rules.OtherSources = nestedRoots(c.opts.Root, rules.OtherSources)

	for _, abs := range dirty {
		rel, ok := c.relOf(abs)
		if !ok {
			continue
		}

		info, err := os.Lstat(abs)
		if err != nil {
			// A missing path can be a file or a folder: list the path with and without the
			// suffix, so the files under a missing folder match as well.
			out.Missing = append(out.Missing, c.maskPath(rel))
			if plain := c.maskDirPath(rel); plain != rel {
				out.Missing = append(out.Missing, plain)
			}

			continue
		}

		if info.IsDir() {
			dirs = append(dirs, rel)

			continue
		}

		cand, keep := c.fileCandidate(rel, info, rules)
		if _, dup := seen[rel]; keep && !dup {
			seen[rel] = struct{}{}
			out.Cands = append(out.Cands, cand)
		}
	}

	if len(dirs) > 0 {
		if err := c.addDirCandidates(ctx, rules, dirs, seen, &out); err != nil {
			return out, err
		}
	}

	slices.SortFunc(out.Cands, func(a, b Candidate) int { return strings.Compare(a.Rel, b.Rel) })
	markConflicts(out.Cands)

	return out, nil
}

// addDirCandidates adds the candidates that lie under the dirty folders. It
// walks the whole root, because the exclude globs need the path from the root.
//
// @created-by T029
// @modified-by phase-7-review
func (c *Collector) addDirCandidates(ctx context.Context, rules Rules, dirs []string, seen map[string]struct{}, out *scan) error {
	w, err := walkTree(ctx, c.opts.Root, rules)
	if err != nil {
		return err
	}

	out.Unreadable = append(out.Unreadable, w.Unreadable...)

	for _, cand := range w.Cands {
		if _, dup := seen[cand.Rel]; dup {
			continue
		}

		for _, d := range dirs {
			if strings.HasPrefix(cand.Rel, d+"/") {
				seen[cand.Rel] = struct{}{}
				out.Cands = append(out.Cands, cand)

				break
			}
		}
	}

	return nil
}

// relOf returns the slash path of abs relative to the root. It reports false
// for the root itself and for a path outside the root.
//
// @created-by T029
func (c *Collector) relOf(abs string) (string, bool) {
	rel, err := filepath.Rel(c.opts.Root, abs)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", false
	}

	return filepath.ToSlash(rel), true
}

// fileCandidate applies the walk rules to one existing file path. The folders
// above it must pass the folder rules and no part of the path may be a link.
//
// @created-by T029
func (c *Collector) fileCandidate(rel string, info fs.FileInfo, rules Rules) (Candidate, bool) {
	if !c.ancestorsPass(rel, rules) {
		return Candidate{}, false
	}

	abs := filepath.Join(c.opts.Root, filepath.FromSlash(rel))

	if isLink(abs, fs.FileInfoToDirEntry(info)) || !info.Mode().IsRegular() || !wantedExtension(info.Name()) {
		return Candidate{}, false
	}

	if rules.Exclude.Match(rel, false) {
		return Candidate{}, false
	}

	return Candidate{Rel: rel, Masked: c.maskPath(rel), Size: info.Size(), MTime: info.ModTime()}, true
}

// ancestorsPass reports whether every folder above rel is a real folder that
// the folder rules do not skip.
//
// @created-by T029
func (c *Collector) ancestorsPass(rel string, rules Rules) bool {
	names := strings.Split(rel, "/")
	p := c.opts.Root

	for i := range len(names) - 1 {
		p = filepath.Join(p, names[i])

		info, err := os.Lstat(p)
		if err != nil || !info.IsDir() || isLink(p, fs.FileInfoToDirEntry(info)) {
			return false
		}

		if skipDir(p, names[i], strings.Join(names[:i+1], "/"), rules) {
			return false
		}
	}

	return true
}

// goneFiles returns the stored files that the pass found missing: not
// "gone" yet and without a candidate at the same masked path. A dirty pass
// limits them to the missing paths (and the files under a missing folder).
//
// A file under an unreadable folder is not gone: the pass could not look there.
//
// @created-by T029
// @modified-by phase-7-review
func goneFiles(files []store.SourceFile, sc scan, full bool) []store.SourceFile {
	present := make(map[string]struct{}, len(sc.Cands))
	for _, cand := range sc.Cands {
		present[cand.Masked] = struct{}{}
	}

	var out []store.SourceFile

	for _, f := range files {
		if f.State == "gone" {
			continue
		}

		if _, ok := present[f.Path]; ok {
			continue
		}

		if underMissing(f.Path, sc.Unreadable) {
			continue
		}

		if full || underMissing(f.Path, sc.Missing) {
			out = append(out, f)
		}
	}

	return out
}

// underMissing reports whether p equals a missing path or lies under one.
//
// @created-by T029
func underMissing(p string, missing []string) bool {
	for _, m := range missing {
		if p == m || strings.HasPrefix(p, m+"/") {
			return true
		}
	}

	return false
}

// gonePool holds the files of this pass that disappeared and can still be
// matched to a new path by hash (research R12).
//
// @created-by T029
type gonePool struct {
	files []store.SourceFile
	taken map[string]struct{}
}

// newGonePool builds the pool from the gone files that have an item and a hash.
//
// @created-by T029
func newGonePool(gone []store.SourceFile) *gonePool {
	p := &gonePool{taken: map[string]struct{}{}}

	for _, f := range gone {
		if f.ItemID != nil && f.FileHash != "" {
			p.files = append(p.files, f)
		}
	}

	return p
}

// take removes and returns the pool file with the hash. A file with the same
// base name wins; otherwise the oldest item (lowest id) does.
//
// @created-by T029
func (p *gonePool) take(hash, name string) (store.SourceFile, bool) {
	best := -1

	for i, f := range p.files {
		if _, used := p.taken[f.Path]; used || f.FileHash != hash {
			continue
		}

		if best < 0 || betterMatch(f, p.files[best], name) {
			best = i
		}
	}

	if best < 0 {
		return store.SourceFile{}, false
	}

	f := p.files[best]
	p.taken[f.Path] = struct{}{}

	return f, true
}

// betterMatch reports whether a is a better move source than b for the name.
//
// @created-by T029
func betterMatch(a, b store.SourceFile, name string) bool {
	aSame, bSame := path.Base(a.Path) == name, path.Base(b.Path) == name
	if aSame != bSame {
		return aSame
	}

	return *a.ItemID < *b.ItemID
}

// remaining returns the masked paths of the gone files that no move took.
//
// @created-by T029
func (p *gonePool) remaining(gone []store.SourceFile) []string {
	var out []string

	for _, f := range gone {
		if _, used := p.taken[f.Path]; !used {
			out = append(out, f.Path)
		}
	}

	return out
}

// moveSource is the stored document that a new path takes over.
//
// @created-by T029
// @modified-by T002
type moveSource struct {
	ItemID   int64
	SourceID int64
	// Path is the masked path that the item had before this pass.
	Path string
}

// findMove looks for the item that a new or revived file continues: first the
// files that disappeared in this pass, then the gone files and stale items of
// any markdown source in the store, last the active files whose file vanished.
//
// @created-by T029
// @modified-by phase-4-review, T002
func (c *Collector) findMove(ctx context.Context, cand Candidate, hash string, pool *gonePool) (moveSource, bool, error) {
	name := path.Base(cand.Masked)

	if f, ok := pool.take(hash, name); ok {
		return moveSource{ItemID: *f.ItemID, SourceID: f.SourceID, Path: f.Path}, true, nil
	}

	ref, ok, err := c.opts.Store.FindDocByHash(ctx, hash, name)
	if err != nil {
		return moveSource{}, false, fmt.Errorf("find doc by hash: %w", err)
	}

	if ok {
		return moveSource{ItemID: ref.ItemID, SourceID: ref.SourceID, Path: ref.Path}, true, nil
	}

	return c.findVanished(ctx, cand, hash, name)
}

// findVanished looks for an active stored file with the same hash whose file
// no longer exists on disk. This is a move whose old path was not reported
// yet (a moved folder, or an event order where the new path comes first). A
// file that still exists is a copy and is not a move source (research R12).
//
// @created-by phase-4-review
// @modified-by T002
// @spec FR-015
func (c *Collector) findVanished(ctx context.Context, cand Candidate, hash, name string) (moveSource, bool, error) {
	refs, err := c.opts.Store.FindActiveDocsByHash(ctx, hash, name)
	if err != nil {
		return moveSource{}, false, fmt.Errorf("find active doc by hash: %w", err)
	}

	roots := map[int64]string{}

	for _, ref := range refs {
		if ref.SourceID == c.opts.SourceID && ref.Path == cand.Masked {
			continue
		}

		root, ok := c.rootOfSource(ctx, ref.SourceID, roots)
		if ok && fileVanished(root, ref.Path) {
			return moveSource{ItemID: ref.ItemID, SourceID: ref.SourceID, Path: ref.Path}, true, nil
		}
	}

	return moveSource{}, false, nil
}

// rootOfSource returns the root folder of a markdown source: its own root for
// this Collector, else the "root" of the stored source config. It reports
// false when the root is unknown. The cache holds the answers of one pass.
//
// @created-by phase-4-review
func (c *Collector) rootOfSource(ctx context.Context, id int64, cache map[int64]string) (string, bool) {
	if id == c.opts.SourceID {
		return c.opts.Root, true
	}

	if root, ok := cache[id]; ok {
		return root, root != ""
	}

	root := ""

	if list, err := c.opts.Store.ListSources(ctx); err == nil {
		for _, s := range list {
			var cfg struct {
				Root string `json:"root"`
			}

			if s.ID == id && json.Unmarshal([]byte(s.ConfigJSON), &cfg) == nil {
				root = cfg.Root
			}
		}
	}

	cache[id] = root

	return root, root != ""
}

// fileVanished reports whether the file at the masked path under root is
// missing. The root itself must be a readable folder, so an unmounted drive
// does not make every file look gone. Any error but "not exist" counts as
// "still there".
//
// @created-by phase-4-review
func fileVanished(root, masked string) bool {
	if info, err := os.Stat(root); err != nil || !info.IsDir() {
		return false
	}

	_, err := os.Lstat(filepath.Join(root, filepath.FromSlash(masked)))

	return errors.Is(err, fs.ErrNotExist)
}

// moveFile moves the stored item to the candidate path and refreshes the
// stat fields of its file row. It logs the move with masked data only; a file that comes
// back to its own source and path is logged as restored.
//
// @created-by T029
// @modified-by T002
func (c *Collector) moveFile(ctx context.Context, cand Candidate, hash string, from moveSource) error {
	abs := filepath.Join(c.opts.Root, filepath.FromSlash(cand.Rel))
	root, origin := c.repoOf(abs)

	if err := c.opts.Store.MoveDoc(ctx, from.ItemID, c.opts.SourceID, cand.Masked, root, origin); err != nil {
		return fmt.Errorf("move doc: %w", err)
	}

	mtime := cand.MTime.UTC()
	itemID := from.ItemID

	_, err := c.opts.Store.UpsertSourceFile(ctx, store.SourceFile{
		SourceID: c.opts.SourceID, Path: cand.Masked, SizeBytes: cand.Size, MTime: &mtime,
		ItemID: &itemID, State: "active", FileHash: hash,
	})
	if err != nil {
		return fmt.Errorf("update moved file: %w", err)
	}

	names := c.sourceNames(ctx)

	if from.SourceID == c.opts.SourceID && from.Path == cand.Masked {
		c.logger().Info("markdown file restored", "path", cand.Masked, "source", nameOf(names, c.opts.SourceID))

		return nil
	}

	c.logger().Info("markdown file moved", "path", cand.Masked,
		"from_source", nameOf(names, from.SourceID), "to_source", nameOf(names, c.opts.SourceID))

	return nil
}

// repoOf returns the repo root and origin of a file path, or empty text.
//
// @created-by T029
// @modified-by phase-6-review
func (c *Collector) repoOf(abs string) (string, string) {
	if c.opts.Repos == nil {
		return "", ""
	}

	root, origin, ok := c.opts.Repos.Root(abs)
	if !ok {
		return "", ""
	}

	return redactKey(root), redactKey(origin)
}

// redactKey masks secrets in a repository root or an origin. It skips the high_entropy rule, as
// the Claude Code collector does: the value is a key and must stay equal to the real path, or
// the scope runner cannot find the repository. Paths for logs use c.mask.
//
// @created-by phase-6-review
// @spec FR-026
func redactKey(text string) string {
	if text == "" {
		return ""
	}

	return redact.Secrets().Redact(text).Text
}

// sourceNames maps source ids to names. A store error gives an empty map; the
// log then shows the ids.
//
// @created-by T029
func (c *Collector) sourceNames(ctx context.Context) map[int64]string {
	list, err := c.opts.Store.ListSources(ctx)
	if err != nil {
		return nil
	}

	out := make(map[int64]string, len(list))
	for _, s := range list {
		out[s.ID] = s.Name
	}

	return out
}

// nameOf returns the name of the source, or its id as text when it is unknown.
//
// @created-by T029
func nameOf(names map[int64]string, id int64) string {
	if n, ok := names[id]; ok {
		return n
	}

	return strconv.FormatInt(id, 10)
}

// touchFile stores the new size and mtime of a file whose bytes did not change.
//
// @created-by T029
func (c *Collector) touchFile(ctx context.Context, known store.SourceFile, cand Candidate) error {
	mtime := cand.MTime.UTC()
	known.SizeBytes, known.MTime = cand.Size, &mtime

	if _, err := c.opts.Store.UpsertSourceFile(ctx, known); err != nil {
		return fmt.Errorf("update file stat: %w", err)
	}

	return nil
}

// unchanged reports whether the stored file has the size and mtime of the
// candidate, so the pass does not need to read it. The store keeps the mtime
// with millisecond precision, so the compare truncates both times.
//
// @created-by T029
func unchanged(known store.SourceFile, cand Candidate) bool {
	return known.ItemID != nil && known.State == "active" && known.MTime != nil &&
		known.SizeBytes == cand.Size &&
		known.MTime.Truncate(time.Millisecond).Equal(cand.MTime.Truncate(time.Millisecond))
}

// skipTracked reports whether the stored row is a file that the scope gate skipped: active,
// without an item, with a stored mtime, and the same size and mtime as the candidate. Only the
// gate writes such a row for a file that was read.
//
// @created-by T029
// @spec FR-021
func skipTracked(known store.SourceFile, cand Candidate) bool {
	return known.ItemID == nil && known.State == "active" && known.MTime != nil &&
		known.SizeBytes == cand.Size &&
		known.MTime.Truncate(time.Millisecond).Equal(cand.MTime.Truncate(time.Millisecond))
}
