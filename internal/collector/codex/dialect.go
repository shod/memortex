package codex

import (
	"path/filepath"
	"strings"

	"github.com/shod/memortex/internal/collector/claudecode"
)

const (
	rolloutPrefix = "rollout-"
	sessionExt    = ".jsonl"
	uuidLen       = 36
)

// codexDialect is the Codex dialect: <root>[/YYYY[/MM[/DD]]]/rollout-*.jsonl
// (research R7).
//
// @created-by T012
type codexDialect struct{}

var _ claudecode.Dialect = codexDialect{}

// NewDialect returns the Codex dialect (contracts/codex-format.md).
//
// @created-by T012
// @spec FR-005
func NewDialect() claudecode.Dialect { return codexDialect{} }

// Name returns the agent name for warnings and logs.
//
// @created-by T012
func (codexDialect) Name() string { return "Codex" }

// NewParser returns a stateful Codex parser started from seed.
//
// @created-by T012
func (codexDialect) NewParser(seed claudecode.ParserSeed) claudecode.LineParser {
	return newParser(seed)
}

// MaxDepth is the folder depth below a root: YYYY/MM/DD.
//
// @created-by T012
func (codexDialect) MaxDepth() int { return 3 }

// IsSessionFile tells whether rel is rollout-*.jsonl at folder depth 0 to 3.
// exclude_projects_glob is not used: the folders are dates, and the cwd filter
// does the work of this rule for Codex.
//
// @created-by T012
func (codexDialect) IsSessionFile(rel []string, _ claudecode.Config) bool {
	if len(rel) < 1 || len(rel) > 4 {
		return false
	}
	for _, part := range rel {
		if part == ".." {
			return false
		}
	}
	name := rel[len(rel)-1]
	return strings.HasPrefix(name, rolloutPrefix) && strings.EqualFold(filepath.Ext(name), sessionExt)
}

// ExternalID is the first session id of the events. Without one it is the uuid
// at the end of the file name; if the name has no uuid, it is the name without
// extension (the same fallback as Claude Code, so the id stays stable).
//
// @created-by T012
func (codexDialect) ExternalID(events []claudecode.Event, path string) string {
	for _, ev := range events {
		if ev.SessionID != "" {
			return ev.SessionID
		}
	}
	base := filepath.Base(strings.ReplaceAll(path, `\`, "/"))
	stem := strings.TrimSuffix(base, filepath.Ext(base))
	if len(stem) > uuidLen {
		if tail := stem[len(stem)-uuidLen:]; stem[len(stem)-uuidLen-1] == '-' && isUUID(tail) {
			return tail
		}
	}
	return stem
}

// Retention is always empty: Codex has no retention check.
//
// @created-by T012
func (codexDialect) Retention(string) string { return "" }

// isUUID checks the 8-4-4-4-12 hex shape.
//
// @created-by T012
func isUUID(s string) bool {
	if len(s) != uuidLen {
		return false
	}
	for i := 0; i < len(s); i++ {
		switch i {
		case 8, 13, 18, 23:
			if s[i] != '-' {
				return false
			}
		default:
			c := s[i]
			if (c < '0' || c > '9') && (c < 'a' || c > 'f') && (c < 'A' || c > 'F') {
				return false
			}
		}
	}
	return true
}
