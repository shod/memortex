package claudecode

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/shod/memortex/internal/store"
)

// LineKind is the class of one line (was the unexported lineKind).
//
// @created-by T003
// @spec FR-026
type LineKind int

// Line classes. The values match the unexported lineKind constants.
//
// @created-by T003
const (
	LineOK LineKind = iota
	LineIgnored
	LineUnrecognized
	LineParseError
)

// ParserSeed holds the stored values a parser starts from (research R5).
//
// @created-by T003
type ParserSeed struct {
	SessionID string
	Cwd       string // item meta_json.cwd (redacted)
	Version   string
	// ItemStream is item meta_json.item_stream: the session already has item
	// lines, so a parser that has a second event stream ignores it (research R3).
	ItemStream bool
}

// LineParser parses the complete lines of one pass in file order. It may keep
// state between lines. It never puts line content into an error or a log.
//
// @created-by T003
type LineParser interface {
	Parse(line []byte, start int64) ([]Event, LineKind)
}

// Dialect describes the session files of one agent.
//
// @created-by T003
type Dialect interface {
	Name() string                                  // "Claude Code", "Codex": warnings and logs
	NewParser(seed ParserSeed) LineParser          // one per pass and per idle re-read
	MaxDepth() int                                 // folder depth of session files below a root
	IsSessionFile(rel []string, cfg Config) bool   // rel: path parts below the root
	ExternalID(events []Event, path string) string // session id of a file
	Retention(root string) string                  // "" = no problem or no check
}

// claudeDialect is the Claude Code dialect: <root>/<project folder>/<file>.jsonl.
//
// @created-by T003
// @modified-by T004
type claudeDialect struct{}

// Name returns the agent name for warnings and logs.
//
// @created-by T003
// @modified-by T004
func (claudeDialect) Name() string { return "Claude Code" }

// NewParser returns a parser that wraps parseLine. It keeps no state.
//
// @created-by T003
// @modified-by T004
func (claudeDialect) NewParser(ParserSeed) LineParser { return claudeParser{} }

// MaxDepth is the folder depth of session files below a root: one project
// folder, then the file.
//
// @created-by T003
// @modified-by T004
func (claudeDialect) MaxDepth() int { return 1 }

// IsSessionFile tells whether rel is <project folder>/<file>.jsonl and the
// project folder is not excluded by exclude_projects_glob.
//
// @created-by T003
// @modified-by T004
func (claudeDialect) IsSessionFile(rel []string, cfg Config) bool {
	if len(rel) != 2 || rel[0] == ".." || !strings.EqualFold(filepath.Ext(rel[1]), sessionExt) {
		return false
	}
	for _, pattern := range cfg.ExcludeProjectsGlob {
		if ok, err := filepath.Match(pattern, rel[0]); err == nil && ok {
			return false
		}
	}
	return true
}

// ExternalID is the sessionId of the lines, or the file name without extension.
//
// @created-by T003
// @modified-by T004
func (claudeDialect) ExternalID(events []Event, path string) string {
	return externalID(events, path)
}

// Retention returns why the Claude Code retention of root is too short. A root
// that does not end with .claude/projects gets no check.
//
// @created-by T003
// @modified-by T004, T019
func (claudeDialect) Retention(root string) string {
	// Only a .claude/projects root has a settings.json next to it.
	if !isClaudeProjects(root) {
		return ""
	}
	return RetentionProblem(root)
}

// claudeParser parses one Claude Code line with parseLine.
//
// @created-by T003
// @modified-by T004
type claudeParser struct{}

// Parse returns one event for a good line and no event for any other kind.
//
// @created-by T003
// @modified-by T004
func (claudeParser) Parse(line []byte, _ int64) ([]Event, LineKind) {
	ev, kind := parseLine(line)
	if kind != LineOK {
		return nil, kind
	}
	return []Event{ev}, LineOK
}

// dialect returns the dialect of the collector: Options.Dialect, or the
// Claude Code dialect when it is nil (contracts/collector-api.md). Unexported
// because the contract names no accessor.
//
// @created-by T003
func (c *Collector) dialect() Dialect {
	if c.opts.Dialect != nil {
		return c.opts.Dialect
	}
	return claudeDialect{}
}

// logName is the dialect name in lower case, the start of the log texts
// ("claude code file failed"). The Claude Code texts stay as they were.
//
// @created-by T007
// @spec FR-004, FR-026
func (c *Collector) logName() string { return strings.ToLower(c.dialect().Name()) }

// parserFor creates the parser of one pass. The seed comes from the stored item
// (meta_json cwd, cli_version and item_stream, and the external id), because a
// pass starts at open_offset, after the lines that gave this state (research R5).
// A file without an item yet gets an empty seed.
//
// @created-by T005
// @spec FR-015a, FR-026
func (c *Collector) parserFor(ctx context.Context, itemID *int64) (LineParser, error) {
	var seed ParserSeed
	if itemID != nil {
		it, err := c.opts.Store.GetItem(ctx, *itemID)
		switch {
		case errors.Is(err, store.ErrNotFound):
		case err != nil:
			return nil, fmt.Errorf("claudecode: load item: %w", withClass(classStore, err))
		default:
			var meta map[string]string
			_ = json.Unmarshal([]byte(it.MetaJSON), &meta) // an unreadable value gives an empty seed
			seed = ParserSeed{
				SessionID:  it.ExternalID,
				Cwd:        meta["cwd"],
				Version:    meta["cli_version"],
				ItemStream: meta[metaItemStream] == "true",
			}
		}
	}
	return c.dialect().NewParser(seed), nil
}
