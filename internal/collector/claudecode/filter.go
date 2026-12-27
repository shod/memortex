package claudecode

import (
	"path"
	"strings"
)

// Skip reasons of a closed segment (FR-019).
const (
	skipTooShort     = "too_short"
	skipExcluded     = "excluded"
	skipCommandsOnly = "commands_only"
)

// filterConfig holds the settings that decide whether a segment is skipped.
// MinUserTurns and MinChars are the cc.min_user_turns and cc.min_chars
// settings; ExcludeCwd comes from the source config.
type filterConfig struct {
	MinUserTurns int
	MinChars     int
	ExcludeCwd   []string
	// ExcludeCwdGlob holds path.Match patterns on the last folder name of the
	// cwd. Case sensitive, like exclude_projects_glob (research R11).
	ExcludeCwdGlob []string
	// LLMWorkDir is the working folder of the LLM subprocess. It always counts
	// as excluded, so the daemon never reads its own sessions.
	LLMWorkDir string
}

// sessionInfo describes the session up to and including the segment that is
// being closed (FR-019: the decision is made when the segment closes).
type sessionInfo struct {
	// Excluded is the decision taken on the raw cwd. The stored cwd is redacted
	// and can no longer match an excluded folder.
	Excluded  bool
	UserTurns int // real user messages so far
	Chars     int // characters of the session text so far
}

// skipReason returns why a closed segment must be skipped, or "" when it
// goes to the card queue. Priority: excluded, too_short, commands_only.
//
// @created-by T018
// @modified-by T039
// @spec FR-019, FR-020
func skipReason(seg segment, sess sessionInfo, cfg filterConfig) string {
	switch {
	case sess.Excluded:
		return skipExcluded
	case sess.UserTurns < cfg.MinUserTurns && sess.Chars < cfg.MinChars:
		return skipTooShort
	case isCommandsOnly(seg):
		return skipCommandsOnly
	}
	return ""
}

// isExcludedCwd reports whether cwd is in the exclude list or under one of
// its folders. The LLM work folder always counts as excluded.
func isExcludedCwd(cwd string, cfg filterConfig) bool {
	if isUnder(cwd, cfg.LLMWorkDir) {
		return true
	}
	for _, dir := range cfg.ExcludeCwd {
		if isUnder(cwd, dir) {
			return true
		}
	}
	if len(cfg.ExcludeCwdGlob) > 0 {
		name := lastFolderName(cwd)
		for _, pattern := range cfg.ExcludeCwdGlob {
			if ok, err := path.Match(pattern, name); err == nil && ok && name != "" {
				return true
			}
		}
	}
	return false
}

// lastFolderName returns the last folder of a Windows or POSIX path. It splits
// on both separators whatever the host OS is and ignores trailing separators.
//
// @created-by T008
func lastFolderName(p string) string {
	p = strings.TrimRight(p, `/\`)
	if i := strings.LastIndexAny(p, `/\`); i >= 0 {
		return p[i+1:]
	}
	return p
}

// isCommandsOnly reports whether the segment has slash commands but no
// other text: no real user message and no assistant text.
func isCommandsOnly(seg segment) bool {
	hasCommand := false
	for _, ev := range seg.Events {
		var texts []string
		for _, b := range ev.Blocks {
			if b.Kind == "text" && strings.TrimSpace(b.Text) != "" {
				texts = append(texts, b.Text)
			}
		}
		if len(texts) == 0 || ev.IsMeta {
			continue
		}
		text := strings.Join(texts, "\n")
		switch {
		case ev.Type != "user" || ev.IsCompactSummary:
			return false
		case strings.Contains(text, "<local-command-"):
		case commandNameRe.MatchString(text):
			hasCommand = true
		default:
			return false
		}
	}
	return hasCommand
}
