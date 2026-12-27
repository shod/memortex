# Contract: collector seam and Codex package API

Go API between `internal/collector/claudecode` (the shared engine), the new
`internal/collector/codex` package and `internal/app`. Research: R1, R5, R7, R8, R11, R12.

## Changes in `internal/collector/claudecode`

All additions are exported; nothing that exists changes its meaning. A nil `Options.Dialect` is the
Claude Code dialect, so the Claude Code collector behaves exactly as before (FR-026).

```go
// LineKind is the class of one line (was the unexported lineKind).
type LineKind int

const (
	LineOK LineKind = iota
	LineIgnored
	LineUnrecognized
	LineParseError
)

// ParserSeed holds the stored values a parser starts from (research R5).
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
type LineParser interface {
	Parse(line []byte, start int64) ([]Event, LineKind)
}

// Dialect describes the session files of one agent.
type Dialect interface {
	Name() string                                  // "Claude Code", "Codex": warnings and logs
	NewParser(seed ParserSeed) LineParser          // one per pass and per idle re-read
	MaxDepth() int                                 // folder depth of session files below a root
	IsSessionFile(rel []string, cfg Config) bool   // rel: path parts below the root
	ExternalID(events []Event, path string) string // session id of a file
	Retention(root string) string                  // "" = no problem or no check
}
```

| Item | Change |
|---|---|
| `Options.Dialect Dialect` | new; nil = Claude Code |
| `Options.QuietMissingRoots bool` | new; true = a missing root raises no `root_missing` warning (Codex default roots) |
| `Config.ExcludeCwdGlob []string` | new; patterns on the last folder name of the session cwd, a match marks the session excluded; Claude Code never fills it |
| `Block.Label string` | new; the default marker branch prints `[<ToolName>: <Label>]` when it is set |
| `Discover`, `isSessionPath`, `Watcher` | walk and watch to `Dialect.MaxDepth()`; the watcher adds a new folder at any depth below the limit |
| `readFrom`, `rereadSegment` | use `Dialect.NewParser(seed)`; the seed comes from the stored item |
| `checkFormat`, log texts | use `Dialect.Name()`; the Claude Code texts stay the same |
| `checkRetention` | runs only when `Dialect.Retention` reports a problem; the Codex dialect returns "" |

The Claude Code dialect wraps the existing `parseLine` (one event per line, state-free), depth 1,
the existing `*.jsonl` + `exclude_projects_glob` folder rule, `externalID` and `RetentionProblem`.

## Package `internal/collector/codex`

```go
// ParseConfig reads sources.config_json of a codex source
// (contracts/source-config.md). defaultRoots is true when "roots" is absent.
func ParseConfig(raw string, goos string) (cfg claudecode.Config, defaultRoots bool, err error)

// DefaultConfigJSON is the config_json of the default codex source row.
const DefaultConfigJSON = "{}"

// NewDialect returns the Codex dialect (contracts/codex-format.md).
func NewDialect() claudecode.Dialect

// New builds a Collector for a codex source: it parses the config, sets the
// dialect and QuietMissingRoots, and calls claudecode.New.
func New(opts claudecode.Options, rawConfig string) (*claudecode.Collector, error)
```

The package imports only `claudecode`, `store` and `redact` (component `collector` in
`.go-arch-lint.yml`, no rule change).

## Changes in `internal/store`

- `ProjectFromCwd`: a folder `<any>\Codex\<YYYY-MM-DD>\<chat>[\...]` gives `ok = false` (research
  R9). Table tests with Windows and POSIX paths, a date folder outside `Codex`, and a project folder
  named `Codex`.

## Changes in `internal/app`

- `ensureCodexSource` next to `ensureClaudeCodeSource`: kind `codex`, name `codex`, enabled,
  `config_json = {}` (FR-002).
- The collector set and the job adapter serve both kinds: `registerCollectors` registers `codex`
  with a factory that calls `codex.New`, so the scheduler stops logging "no job factory" for it
  (FR-001).
- `startClaudeCodeWatchers` starts a watcher for every enabled `claude_code` or `codex` source.
