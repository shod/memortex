package markdown

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"
)

// Rules are the selection rules for one walk of a source root.
//
// Exclude holds the compiled exclude globs. SkipRoots are folders that are
// skipped at any depth (the bundle, the Obsidian export and the card exchange
// folder). OtherSources are roots of other configured sources; a path inside
// one of them is skipped (FR-006). Mask masks a relative slash path before
// the compare (research R5); a nil Mask means no masking.
//
// @created-by T014
type Rules struct {
	Exclude      Globs
	SkipRoots    []string
	OtherSources []string
	Mask         func(string) string
	// MaskDir masks the path of a folder that cannot be listed. A nil MaskDir uses Mask. A folder
	// path has no hash suffix, so it stays a prefix of the masked paths of the files under it.
	MaskDir func(string) string
}

// Candidate is one file that the walk selected.
//
// Rel is the slash path relative to the root. Masked is Rel after Rules.Mask
// and is the key for the compare with stored paths. A masked path already
// carries the hash suffix that Collector.maskPath adds, so Conflict is true only
// when an earlier candidate has the same Masked text after the suffix (a hash
// collision).
//
// @created-by T014
// @modified-by T004
type Candidate struct {
	Rel      string
	Masked   string
	Size     int64
	MTime    time.Time
	Conflict bool
}

// readDir lists one folder. Tests replace it to make a folder unreadable; production code
// always uses os.ReadDir.
//
// @created-by phase-7-review
var readDir = os.ReadDir

// errRootUnreadable marks a walk that could not list the root folder itself (FR-033).
var errRootUnreadable = errors.New("markdown: root folder cannot be read")

// walked is the outcome of one walk: the selected files and the masked relative paths of the
// folders that could not be listed (they are skipped, with all their files).
//
// @created-by phase-7-review
type walked struct {
	Cands      []Candidate
	Unreadable []string
}

// Walk lists the files of root that pass the rules, sorted by Rel.
//
// The rules follow research R5: skip links and junctions, skip .git folders,
// skip SkipRoots and OtherSources, skip exclude globs, and keep regular files
// with the extension .md or .txt in any case. A canceled context ends the walk
// with an error. A subfolder that cannot be listed is skipped; use walkTree to
// learn which ones. A root that cannot be listed gives errRootUnreadable.
//
// @created-by T014
// @modified-by T017
// @modified-by phase-7-review
func Walk(ctx context.Context, root string, rules Rules) ([]Candidate, error) {
	w, err := walkTree(ctx, root, rules)

	return w.Cands, err
}

// walkTree is Walk that also reports the folders it could not list.
//
// @created-by phase-7-review
// @spec FR-033
func walkTree(ctx context.Context, root string, rules Rules) (walked, error) {
	var out walked

	// A parent or the same folder is not a nested source: ignore it, or the
	// walk would skip every subfolder of root.
	rules.OtherSources = nestedRoots(root, rules.OtherSources)

	err := walkDir(root, func(p string, d fs.DirEntry, err error) error {
		if cerr := ctx.Err(); cerr != nil {
			return cerr
		}

		if err != nil {
			return walkDirError(root, p, err, rules, &out)
		}

		if p == root {
			return nil
		}

		// Rule 1: a symbolic link or a junction.
		if isLink(p, d) {
			return skipEntry(d)
		}

		rel, relErr := filepath.Rel(root, p)
		if relErr != nil {
			return relErr
		}

		rel = filepath.ToSlash(rel)

		if d.IsDir() {
			if skipDir(p, d.Name(), rel, rules) {
				return filepath.SkipDir
			}

			return nil
		}

		if !d.Type().IsRegular() || !wantedExtension(d.Name()) {
			return nil
		}

		if rules.Exclude.Match(rel, false) {
			return nil
		}

		info, infoErr := d.Info()
		if infoErr != nil {
			return infoErr
		}

		masked := rel
		if rules.Mask != nil {
			masked = rules.Mask(rel)
		}

		out.Cands = append(out.Cands, Candidate{Rel: rel, Masked: masked, Size: info.Size(), MTime: info.ModTime()})

		return nil
	})
	if err != nil {
		if errors.Is(err, errRootUnreadable) {
			return walked{}, err
		}

		// The root path is not part of the text: the OS error holds it as well, so callers
		// log only the error class (see errClass).
		return walked{}, fmt.Errorf("markdown: walk: %w", err)
	}

	slices.SortFunc(out.Cands, func(a, b Candidate) int { return strings.Compare(a.Rel, b.Rel) })
	markConflicts(out.Cands)

	return out, nil
}

// walkDirError handles an error that walkDir reports for a folder it cannot list. The root
// gives errRootUnreadable. A subfolder is recorded (masked, relative) and skipped, unless the
// rules skip it anyway. Other errors stop the walk.
//
// @created-by phase-7-review
// @spec FR-033
func walkDirError(root, p string, err error, rules Rules, out *walked) error {
	if p == root {
		return fmt.Errorf("%w: %w", errRootUnreadable, err)
	}

	rel, relErr := filepath.Rel(root, p)
	if relErr != nil {
		return relErr
	}

	rel = filepath.ToSlash(rel)

	if skipDir(p, filepath.Base(p), rel, rules) {
		return filepath.SkipDir
	}

	masked := rel

	switch {
	case rules.MaskDir != nil:
		masked = rules.MaskDir(rel)
	case rules.Mask != nil:
		masked = rules.Mask(rel)
	}

	out.Unreadable = append(out.Unreadable, masked)

	return filepath.SkipDir
}

// walkDir is filepath.WalkDir over the readDir hook. A folder that readDir cannot list is
// reported to fn a second time with the error, as filepath.WalkDir does. The root is not
// followed when it is a link, as in filepath.WalkDir.
//
// @created-by phase-7-review
func walkDir(root string, fn fs.WalkDirFunc) error {
	info, err := os.Lstat(root)
	if err != nil {
		err = fn(root, nil, err)
	} else {
		err = walkEntry(root, fs.FileInfoToDirEntry(info), fn)
	}

	if errors.Is(err, filepath.SkipDir) || errors.Is(err, filepath.SkipAll) {
		return nil
	}

	return err
}

// walkEntry visits one entry and, for a folder, its children in name order.
//
// @created-by phase-7-review
func walkEntry(p string, d fs.DirEntry, fn fs.WalkDirFunc) error {
	if err := fn(p, d, nil); err != nil || !d.IsDir() {
		if errors.Is(err, filepath.SkipDir) && d.IsDir() {
			err = nil
		}

		return err
	}

	entries, err := readDir(p)
	if err != nil {
		if err = fn(p, d, err); err != nil {
			if errors.Is(err, filepath.SkipDir) {
				err = nil
			}

			return err
		}
	}

	for _, e := range entries {
		if err := walkEntry(filepath.Join(p, e.Name()), e, fn); err != nil {
			if errors.Is(err, filepath.SkipDir) {
				break
			}

			return err
		}
	}

	return nil
}

// nestedRoots returns the roots that lie strictly inside root. A root that
// equals root or contains it is dropped. The input slice stays unchanged.
func nestedRoots(root string, roots []string) []string {
	var out []string

	for _, r := range roots {
		if r == "" || insideRoot(root, r) {
			continue
		}

		out = append(out, r)
	}

	return out
}

// skipEntry skips a directory entry that the walk refuses to follow.
//
// @created-by T017
func skipEntry(d fs.DirEntry) error {
	if d.IsDir() {
		return filepath.SkipDir
	}

	return nil
}

// isLink reports whether the entry is a symbolic link or a junction. The
// entry type comes from the directory listing; os.Lstat repeats the check,
// because a junction on Windows shows up as an irregular file, not a link.
//
// @created-by T017
func isLink(p string, d fs.DirEntry) bool {
	if d.Type()&(fs.ModeSymlink|fs.ModeIrregular) != 0 {
		return true
	}

	if runtime.GOOS != "windows" {
		return false
	}

	info, err := os.Lstat(p)

	return err == nil && info.Mode()&(fs.ModeSymlink|fs.ModeIrregular) != 0
}

// skipDir reports whether the walk must not enter the folder.
//
// @created-by T017
func skipDir(p, name, rel string, rules Rules) bool {
	if name == ".git" {
		return true
	}

	if insideAny(p, rules.SkipRoots) || insideAny(p, rules.OtherSources) {
		return true
	}

	return rules.Exclude.Match(rel, true)
}

// wantedExtension reports whether the file name ends with .md or .txt in any
// case.
//
// @created-by T017
func wantedExtension(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".md", ".txt":
		return true
	default:
		return false
	}
}

// markConflicts sets Conflict on every candidate whose Masked text equals the
// Masked text of an earlier candidate. The list must be sorted by Rel. A masked
// path already carries the hash suffix, so only a hash collision (or two equal
// paths) sets Conflict. It is the guard for that rare case.
//
// @created-by T017
// @modified-by T004
func markConflicts(list []Candidate) {
	seen := make(map[string]struct{}, len(list))

	for i := range list {
		if _, dup := seen[list[i].Masked]; dup {
			list[i].Conflict = true

			continue
		}

		seen[list[i].Masked] = struct{}{}
	}
}

// insideAny reports whether p equals one of the roots or lies inside it.
//
// @created-by T017
func insideAny(p string, roots []string) bool {
	for _, r := range roots {
		if r != "" && insideRoot(p, r) {
			return true
		}
	}

	return false
}

// insideRoot reports whether p is the folder root or a path under it. Both
// paths are cleaned, and on Windows the compare ignores case (the idea of
// sameRoot in internal/app/scope.go; the package cannot import it).
//
// @created-by T017
func insideRoot(p, root string) bool {
	p, root = filepath.Clean(p), filepath.Clean(root)
	if runtime.GOOS == "windows" {
		p, root = strings.ToLower(p), strings.ToLower(root)
	}

	if p == root {
		return true
	}

	prefix := root
	if !strings.HasSuffix(prefix, string(filepath.Separator)) {
		prefix += string(filepath.Separator)
	}

	return strings.HasPrefix(p, prefix)
}
