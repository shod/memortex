package store

import "strings"

// ProjectRules holds the inputs of the project rules.
//
// @created-by T002
type ProjectRules struct {
	Home          string   // home folder; a session started there gets no project
	WorktreeRoots []string // folders that hold worktrees as <root>\<repo>\<name>
}

// ProjectRef is the project a session folder belongs to.
//
// @created-by T002
type ProjectRef struct {
	Slug string
	Name string
	// Path is the project folder. For a worktree match (Claude Code, herdr or a
	// configured root) it is the normalized folder up to and including the repo
	// segment. Otherwise it is the session folder, trimmed and with trailing
	// separators removed.
	Path string
}

// ProjectFromCwd derives the project from a session folder.
// Three worktree layouts name the repo instead of the last folder, tried in
// this order: Claude Code (<repo>\.claude\worktrees\<name>), herdr
// (.herdr\worktrees\<repo>\<name>) and the configured roots
// (<root>\<repo>\<name>, the longest root wins). Any other folder uses the
// last-folder rule.
// A Codex Desktop chat folder (<any>\Codex\<YYYY-MM-DD>\<chat>[\...]) gives no
// project.
// It returns ok=false when the folder is not usable (empty, drive root, UNC
// root, home, a Codex chat folder, "." or "..", or a redacted name). A worktree match whose repo is
// not usable (no repo before the marker, a drive, a redacted name, or a repo
// path equal to home) also gives ok=false, with no fallback to the last-folder
// rule. When ok=true, Slug, Name and Path are never empty. When ok=false, all
// fields are empty.
//
// @created-by T002
// @modified-by T003
// @modified-by T002
// @modified-by T006
// @modified-by T018
// @spec FR-001
func ProjectFromCwd(cwd string, rules ProjectRules) (ProjectRef, bool) {
	home := rules.Home
	cwd = strings.TrimSpace(cwd)
	if cwd == "" {
		return ProjectRef{}, false
	}

	windows := isWindowsPath(cwd)
	sep := "/"
	if windows {
		sep = `\`
		cwd = strings.ReplaceAll(cwd, "/", `\`)
	}

	unc := windows && strings.HasPrefix(cwd, `\\`)
	cwd = strings.TrimRight(cwd, sep)

	// A UNC path needs a folder below the share: \\server\share\folder.
	if unc && len(splitNonEmpty(cwd, sep)) < 3 {
		return ProjectRef{}, false
	}

	if homeMatches(cwd, home, windows) {
		return ProjectRef{}, false
	}

	if isCodexChatFolder(splitNonEmpty(cwd, sep)) {
		return ProjectRef{}, false
	}

	if ref, matched, ok := worktreeProject(cwd, sep, rules, windows); matched {
		return ref, ok
	}

	name := cwd
	if i := strings.LastIndex(cwd, sep); i >= 0 {
		name = cwd[i+1:]
	}
	if name == "" || name == "." || name == ".." || isDrive(name) ||
		strings.Contains(name, "[REDACTED:") {
		return ProjectRef{}, false
	}
	return ProjectRef{Slug: strings.ToLower(name), Name: name, Path: cwd}, true
}

// isCodexChatFolder reports whether the path parts name a Codex Desktop chat
// folder: a "Codex" part (any case), then a YYYY-MM-DD date part, then at least
// one more part (the chat name). Sub-folders of a chat folder match too.
//
// @created-by T018
// @spec FR-013a
func isCodexChatFolder(parts []string) bool {
	for i := 0; i+2 < len(parts); i++ {
		if strings.EqualFold(parts[i], "Codex") && isDateFolder(parts[i+1]) {
			return true
		}
	}
	return false
}

// isDateFolder reports whether s has the shape YYYY-MM-DD (digits only).
//
// @created-by T018
func isDateFolder(s string) bool {
	if len(s) != 10 || s[4] != '-' || s[7] != '-' {
		return false
	}
	for i := 0; i < len(s); i++ {
		if i == 4 || i == 7 {
			continue
		}
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// isWindowsPath reports whether the path looks like a Windows path: it has a
// drive letter, a UNC prefix, or a backslash.
//
// @created-by T003
func isWindowsPath(p string) bool {
	return isDrivePrefix(p) || strings.HasPrefix(p, `\\`) ||
		strings.HasPrefix(p, "//") || strings.Contains(p, `\`)
}

// isDrivePrefix reports whether the path starts with a drive letter and a colon.
//
// @created-by T003
func isDrivePrefix(p string) bool {
	if len(p) < 2 || p[1] != ':' {
		return false
	}
	c := p[0]
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
}

// isDrive reports whether the text is only a drive such as "C:".
//
// @created-by T003
func isDrive(s string) bool {
	return len(s) == 2 && isDrivePrefix(s)
}

// homeMatches compares the normalized path with the home folder, ignoring case
// and trailing separators. An empty home never matches.
//
// @created-by T003
func homeMatches(cwd, home string, windows bool) bool {
	home = strings.TrimSpace(home)
	if home == "" {
		return false
	}
	sep := "/"
	if windows {
		sep = `\`
		home = strings.ReplaceAll(home, "/", `\`)
	}
	home = strings.TrimRight(home, sep)
	return home != "" && strings.EqualFold(cwd, home)
}

// splitNonEmpty splits s at sep and drops empty parts.
//
// @created-by T003
func splitNonEmpty(s, sep string) []string {
	var parts []string
	for _, p := range strings.Split(s, sep) {
		if p != "" {
			parts = append(parts, p)
		}
	}
	return parts
}

// pathSegment is one non-empty part of a path and the offset where it ends.
//
// @created-by T006
type pathSegment struct {
	text string
	end  int // offset in the path just after this segment
}

// splitSegments splits a normalized path at sep into non-empty segments and
// keeps the end offset of each one, so a prefix of the path can be cut later.
//
// @created-by T006
func splitSegments(p, sep string) []pathSegment {
	var segs []pathSegment
	pos := 0
	for _, part := range strings.Split(p, sep) {
		pos += len(part)
		if part != "" {
			segs = append(segs, pathSegment{text: part, end: pos})
		}
		pos += len(sep)
	}
	return segs
}

// worktreeProject applies the built-in worktree layouts to a normalized path.
// The Claude Code layout is tried first, then herdr, then the configured roots. matched reports that
// a layout matched; then ok tells whether the repo is usable, and the caller
// must not fall back to the last-folder rule.
//
// @created-by T006
// @modified-by T010
// @spec FR-001
func worktreeProject(cwd, sep string, rules ProjectRules, windows bool) (ref ProjectRef, matched, ok bool) {
	segs := splitSegments(cwd, sep)
	repo, found := claudeWorktreeRepo(segs)
	if !found {
		repo, found = herdrWorktreeRepo(segs)
	}
	if !found {
		repo, found = configuredWorktreeRepo(segs, rules.WorktreeRoots, windows)
	}
	if !found {
		return ProjectRef{}, false, false
	}
	if repo < 0 {
		return ProjectRef{}, true, false
	}
	name := segs[repo].text
	path := cwd[:segs[repo].end]
	if name == "." || name == ".." || isDrive(name) ||
		strings.Contains(name, "[REDACTED:") || homeMatches(path, rules.Home, windows) {
		return ProjectRef{}, true, false
	}
	return ProjectRef{Slug: strings.ToLower(name), Name: name, Path: path}, true, true
}

// claudeWorktreeRepo finds the outermost ".claude\worktrees\<name>" marker and
// returns the index of the repo segment. A marker at the very start has no repo
// before it; the index is then -1 (a match with an unusable repo).
//
// @created-by T006
// @modified-by T010
func claudeWorktreeRepo(segs []pathSegment) (int, bool) {
	for i := 0; i+2 < len(segs); i++ {
		if strings.EqualFold(segs[i].text, ".claude") && strings.EqualFold(segs[i+1].text, "worktrees") {
			return i - 1, true
		}
	}
	return 0, false
}

// herdrWorktreeRepo finds the first ".herdr\worktrees\<repo>\<name>" marker and
// returns the index of the repo segment.
//
// @created-by T006
func herdrWorktreeRepo(segs []pathSegment) (int, bool) {
	for i := 0; i+3 < len(segs); i++ {
		if strings.EqualFold(segs[i].text, ".herdr") && strings.EqualFold(segs[i+1].text, "worktrees") {
			return i + 2, true
		}
	}
	return 0, false
}

// configuredWorktreeRepo matches the cwd segments against the configured roots
// and returns the index of the repo segment, the one after the longest matching
// root. A root matches when its segments are a case-insensitive prefix of the
// cwd segments and at least two more segments follow (repo and name). Empty
// roots are skipped.
//
// @created-by T010
// @spec FR-002
func configuredWorktreeRepo(segs []pathSegment, roots []string, windows bool) (int, bool) {
	sep := "/"
	if windows {
		sep = `\`
	}
	best, found := 0, false
	for _, root := range roots {
		root = strings.TrimSpace(root)
		if windows {
			root = strings.ReplaceAll(root, "/", `\`)
		}
		rs := splitSegments(strings.TrimRight(root, sep), sep)
		if len(rs) == 0 || len(rs)+2 > len(segs) || (found && len(rs) <= best) {
			continue
		}
		if segmentsHavePrefix(segs, rs) {
			best, found = len(rs), true
		}
	}
	return best, found
}

// segmentsHavePrefix reports whether prefix is a case-insensitive prefix of segs.
// The caller guarantees len(prefix) <= len(segs).
//
// @created-by T010
func segmentsHavePrefix(segs, prefix []pathSegment) bool {
	for i, p := range prefix {
		if !strings.EqualFold(segs[i].text, p.text) {
			return false
		}
	}
	return true
}
