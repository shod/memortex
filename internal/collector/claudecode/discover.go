package claudecode

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
)

// sessionExt is the extension of a Claude Code session file.
const sessionExt = ".jsonl"

// expandedRoots returns the configured roots with environment variables expanded.
// A root with an unknown variable is left out (research R11). A root that names
// the same folder as an earlier root is left out too: the paths are compared
// after filepath.Clean, and without letter case on Windows. The first one stays.
//
// @created-by T020
// @modified-by T043
// @spec FR-001, FR-003
func (c *Collector) expandedRoots() []string {
	roots := make([]string, 0, len(c.opts.Config.Roots))
	seen := make(map[string]bool, len(c.opts.Config.Roots))
	for _, r := range c.opts.Config.Roots {
		p, ok := expandEnv(r, c.opts.Getenv)
		if !ok || strings.TrimSpace(p) == "" {
			continue
		}
		key := filepath.Clean(p)
		if runtime.GOOS == "windows" {
			key = strings.ToLower(key) // EqualFold on a map key: lower case is the same test
		}
		if seen[key] {
			continue
		}
		seen[key] = true
		roots = append(roots, p)
	}
	return roots
}

// Roots returns the configured roots with environment variables expanded, the
// same list Discover walks. The watcher watches these folders.
//
// @created-by T031
// @spec FR-003
func (c *Collector) Roots() []string { return c.expandedRoots() }

// rootOf returns the expanded root that holds path, or "" when none does.
//
// @created-by T020
func rootOf(path string, roots []string) string {
	best := ""
	for _, r := range roots {
		if isUnder(path, r) && len(r) > len(best) {
			best = r
		}
	}
	return best
}

// Discover walks each root down to the dialect depth and returns the files the
// dialect accepts (Claude Code: root -> project folder -> *.jsonl). Files in
// deeper folders (sub-agents, tool results) and project folders that match
// exclude_projects_glob are left out. A missing root gives no files and no error.
//
// @created-by T020
// @modified-by T006
// @spec FR-001, FR-003, FR-005
func (c *Collector) Discover(ctx context.Context) ([]string, error) {
	var files []string
	d := c.dialect()
	for _, root := range c.expandedRoots() {
		if err := ctx.Err(); err != nil {
			return nil, fmt.Errorf("discover: %w", err)
		}
		files = c.walkDir(ctx, d, root, nil, files)
	}
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("discover: %w", err)
	}
	return files, nil
}

// walkDir lists dir, whose path below the root is rel. It adds the session
// files of the dialect to files and walks the sub-folders while their depth is
// at most the dialect depth. An unreadable folder is skipped.
//
// @created-by T006
// @spec FR-005
func (c *Collector) walkDir(ctx context.Context, d Dialect, dir string, rel, files []string) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return files // a missing or unreadable root is reported by the warnings task
	}
	for _, e := range entries {
		if ctx.Err() != nil {
			return files
		}
		childRel := append(slices.Clone(rel), e.Name())
		switch {
		case e.IsDir():
			if len(childRel) <= d.MaxDepth() && !c.excludedAtTop(childRel) {
				files = c.walkDir(ctx, d, filepath.Join(dir, e.Name()), childRel, files)
			}
		case e.Type().IsRegular():
			if d.IsSessionFile(childRel, c.opts.Config) {
				files = append(files, filepath.Join(dir, e.Name()))
			}
		}
	}
	return files
}

// excludedAtTop tells whether rel is a first-level folder that matches
// exclude_projects_glob. Discover does not read such a folder.
//
// @created-by T006
// @spec FR-003
func (c *Collector) excludedAtTop(rel []string) bool {
	return len(rel) == 1 && c.excludedFolder(rel[0])
}

// excludedFolder tells whether the project folder name matches exclude_projects_glob.
//
// @created-by T020
// @spec FR-003
func (c *Collector) excludedFolder(name string) bool {
	for _, pattern := range c.opts.Config.ExcludeProjectsGlob {
		if ok, err := filepath.Match(pattern, name); err == nil && ok {
			return true
		}
	}
	return false
}

// warnRootMissing is the warning kind of a root that is not a folder.
const warnRootMissing = "root_missing"

// checkRoots raises the root_missing warning with every configured root that
// is not an existing folder, and clears it when all roots exist. The other
// roots still run; this never makes a run partial (FR-025). A raised warning
// is also logged once (US5 scenario 5).
//
// @created-by T044
// @modified-by T044
// @spec FR-025, FR-026
func (c *Collector) checkRoots(ctx context.Context) error {
	if c.opts.QuietMissingRoots {
		return c.clearWarning(ctx, warnRootMissing)
	}
	var missing []string
	for _, root := range c.expandedRoots() {
		if !rootExists(root) {
			missing = append(missing, filepath.Clean(root))
		}
	}
	if len(missing) == 0 {
		return c.clearWarning(ctx, warnRootMissing)
	}
	return c.raiseWarning(ctx, warnRootMissing, "root folder not found or not readable: "+strings.Join(missing, "; "))
}
