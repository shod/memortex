package config

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/pelletier/go-toml/v2"
)

// Default log rotation settings. They are exported so a hand-built Config with
// zero values can fall back to the same defaults as Resolve.
const (
	// DefaultLogMaxSizeMB is the default log_max_size_mb.
	DefaultLogMaxSizeMB = 10
	// DefaultLogMaxFiles is the default log_max_files.
	DefaultLogMaxFiles = 5
	// DefaultAPIPort is the default api_port.
	DefaultAPIPort = 47821
	// DefaultPanelPort is the default panel_port.
	DefaultPanelPort = 47822
)

const (
	defaultLogLevel = "info"
	// DefaultShutdownTimeout is the stop wait of the daemon when no value is set.
	DefaultShutdownTimeout = 10 * time.Second

	minLogMaxSizeMB = 1
	maxLogMaxSizeMB = 1024
	minLogMaxFiles  = 1
	maxLogMaxFiles  = 100
	minShutdown     = time.Second
	maxShutdown     = 120 * time.Second
	minAPIPort      = 1024
	maxAPIPort      = 65535
	minPanelPort    = 1024
	maxPanelPort    = 65535

	maxInstanceNameLen = 64
)

// StopLimit is the time limit of the whole stop sequence of the daemon:
// 3 x shutdownTimeout + 15 s. The daemon and every client that waits for its
// stop use this one formula.
//
// @created-by T002
func StopLimit(shutdownTimeout time.Duration) time.Duration {
	return 3*shutdownTimeout + 15*time.Second
}

// File is the decoded configuration file. A nil field means the key is not set,
// so "not set" is different from a zero value.
//
// @created-by T008
// @spec FR-009
type File struct {
	DataDir         *string
	LogLevel        *string
	LogMaxSizeMB    *int
	LogMaxFiles     *int
	ShutdownTimeout *time.Duration
	// APIPort is api_port: 0 (API off) or 1024..65535.
	//
	// @created-by T002
	// @spec FR-001
	APIPort *int
	// PanelPort is panel_port: 1024..65535.
	//
	// @created-by T006
	// @spec FR-004
	PanelPort *int
	// WorktreeRoots is projects.worktree_roots: absolute folders, blank entries
	// dropped.
	//
	// @created-by T007
	// @modified-by T009
	// @spec FR-004
	WorktreeRoots []string
	// ObsidianDir is export.obsidian_dir as written; "" means the export is off.
	//
	// @created-by T005
	// @spec FR-001
	ObsidianDir string
	// InstanceName is instance.name, trimmed; "" means the key is not set.
	//
	// @created-by T013
	// @spec FR-002
	InstanceName string
	// InstanceMode is instance.mode as written; "" means the key is not set.
	//
	// @created-by T004
	// @spec FR-023
	InstanceMode string
	// MCPDefaultScope is mcp.default_scope as written; "" means the key is not set.
	//
	// @created-by T004
	// @spec FR-011
	MCPDefaultScope string
	// MCPProfiles is the [mcp.profiles.<name>] tables by name; nil when none.
	//
	// @created-by T004
	// @spec FR-011
	MCPProfiles map[string]MCPProfile
	// LLMProvider is llm.provider as written; "" means the key is not set.
	//
	// @created-by T001
	LLMProvider string
	// SyncDir is sync.dir as written; "" means the exchange is off.
	//
	// @created-by T013
	// @spec FR-001
	SyncDir string
	// SyncImportProjects is sync.import_projects.
	//
	// @created-by T013
	// @spec FR-014
	SyncImportProjects []string
	// SyncImportNamespaces is sync.import_namespaces.
	//
	// @created-by T013
	// @spec FR-014
	SyncImportNamespaces []string
	// SyncExportProjects is sync.export_projects: project slugs the export
	// writes; empty means all.
	//
	// @created-by T004
	SyncExportProjects []string
	// BundlePath is bundle.path as written; "" means no bundle.
	//
	// @created-by T012
	// @spec FR-001
	BundlePath string
	// BundleFolders is bundle.folders: logical folder names mapped to absolute
	// paths; nil when the table is absent.
	//
	// @created-by T012
	// @spec FR-001
	BundleFolders map[string]string

	// obsidianLine and obsidianColumn are the position of the obsidian_dir key
	// (0 when unknown). Resolve uses them for the data_dir check.
	obsidianLine, obsidianColumn int
	// syncLine and syncColumn are the position of the sync dir key. Resolve
	// uses them for the data_dir and export folder checks.
	syncLine, syncColumn int
	// markdown is the [markdown] table with key positions; Resolve checks it.
	//
	// @created-by T007
	// @spec FR-007
	markdown markdownFile
	// due is the checked [due] table with defaults applied. It is nil when the
	// file has no [due] table.
	//
	// @created-by T004
	// @spec FR-002
	due *Due
	// collectors is the switches of the [collectors] table; collectorProblems
	// is its unknown keys.
	//
	// @created-by T003
	// @spec FR-001
	// @spec FR-010
	collectors        Collectors
	collectorProblems []*Error
	// modules is the [modules.<name>] tables; moduleProblems is the config
	// problems that belong to them (empty for now, T030).
	//
	// @created-by T015
	// @spec FR-018
	modules        map[string]map[string]any
	moduleProblems []*Error
	// legacy is the old top-level tables as free maps (see Config.Legacy).
	//
	// @created-by T051
	legacy map[string]map[string]any
}

// Overrides holds the command-line flag values. An empty string means the flag
// is not set.
//
// @created-by T008
// @spec FR-009
type Overrides struct {
	ConfigPath string
	DataDir    string
	LogLevel   string
}

// Config is the resolved configuration, read once at start. LogLevel is one of
// "debug", "info", "warn", "error" (a plain string; the logger maps it to a
// slog level).
//
// @created-by T008
// @spec FR-009
// @spec FR-010
type Config struct {
	ConfigPath      string
	DataDir         string
	LogLevel        string
	LogMaxSizeMB    int
	LogMaxFiles     int
	ShutdownTimeout time.Duration
	// APIPort is the local API port; 0 means the API is off.
	//
	// @created-by T002
	// @spec FR-001
	APIPort int
	// PanelPort is the local port of the panel (memortex-panel serve and open).
	//
	// @created-by T005
	// @spec FR-004
	PanelPort int
	// WorktreeRoots is the list of configured worktree folders (default empty).
	//
	// @created-by T007
	// @modified-by T009
	// @spec FR-004
	WorktreeRoots []string
	// ObsidianDir is export.obsidian_dir: the export folder; empty means the
	// export is off.
	//
	// @created-by T004
	ObsidianDir string
	// InstanceName is instance.name: the display name of this machine (default:
	// the host name).
	//
	// @created-by T012
	// @modified-by T013
	// @spec FR-002
	InstanceName string
	// InstanceMode is instance.mode: "normal" (default) or "team-only".
	//
	// @created-by T003
	// @spec FR-023
	InstanceMode string
	// MCPDefaultScope is mcp.default_scope: "personal", "team" or "all" (default).
	//
	// @created-by T003
	// @spec FR-011
	MCPDefaultScope string
	// MCPProfiles is the [mcp.profiles.<name>] tables by profile name.
	//
	// @created-by T003
	// @spec FR-011
	MCPProfiles map[string]MCPProfile
	// LLMProvider is llm.provider: "claude-cli", "anthropic-api" or
	// "codex-cli"; empty means the key is not set. It has no default here.
	//
	// @created-by T001
	LLMProvider string
	// SyncDir is sync.dir: the exchange folder; empty means the exchange is
	// off.
	//
	// @created-by T012
	// @modified-by T013
	// @spec FR-001
	SyncDir string
	// SyncImportProjects is sync.import_projects: project slugs the import
	// accepts; empty means all.
	//
	// @created-by T012
	// @modified-by T013
	// @spec FR-014
	SyncImportProjects []string
	// SyncImportNamespaces is sync.import_namespaces: namespaces the import
	// accepts; empty means all.
	//
	// @created-by T012
	// @modified-by T013
	// @spec FR-014
	SyncImportNamespaces []string
	// SyncExportProjects is sync.export_projects: project slugs the export
	// writes; empty means all.
	//
	// @created-by T004
	SyncExportProjects []string
	// BundlePath is bundle.path resolved to an absolute path (a relative value is
	// resolved against the config folder); empty means no bundle.
	//
	// @created-by T011
	BundlePath string
	// BundleFolders is bundle.folders: logical folder names mapped to absolute
	// local paths; nil when the table is absent.
	//
	// @created-by T011
	BundleFolders map[string]string
	// MarkdownSources is the valid [[markdown.sources]] entries, in file order.
	// A broken entry is left out and reported in MarkdownProblems.
	//
	// @created-by T006
	// @spec FR-007
	MarkdownSources []MarkdownSource
	// MarkdownMaxSegmentChars is markdown.max_segment_chars (default 8000).
	//
	// @created-by T006
	// @spec FR-007
	MarkdownMaxSegmentChars int
	// MarkdownMaxFileBytes is markdown.max_file_bytes (default 1048576).
	//
	// @created-by T006
	// @spec FR-007
	MarkdownMaxFileBytes int
	// MarkdownProblems is the problems of the markdown settings, each with the
	// file position. They do not stop the start: the bad value or entry is
	// skipped.
	//
	// @created-by T006
	// @spec FR-007
	MarkdownProblems []*Error
	// MarkdownSyncOffNames is the names of the [[markdown.sources]] entries that a problem
	// disables and that have a sync key which is not the boolean true (a false, or a value
	// of a wrong type). It is derived, not a TOML key. The sync export keeps these sources
	// out of the sync folder (fail closed). Documented limit: when no name can be resolved
	// (no valid name and no usable path), the entry is not listed.
	//
	// @created-by phase-1-review
	// @spec FR-006
	MarkdownSyncOffNames []string
	// Due is the [due] table with defaults applied.
	//
	// @created-by T003
	// @spec FR-002
	Due Due
	// Collectors is the switches of the [collectors] table. The zero value
	// means all collectors are on.
	//
	// @created-by T002
	// @spec FR-001
	Collectors Collectors
	// CollectorProblems is the unknown keys of the [collectors] table, each with
	// the file position. They do not stop the start.
	//
	// @created-by T002
	// @spec FR-010
	CollectorProblems []*Error
	// Modules is the raw [modules.<name>] tables. The core checks only the key
	// `enabled`; a module reads its other keys with ModuleTable.
	//
	// @created-by T015
	// @spec FR-018
	Modules map[string]map[string]any
	// Legacy is the old top-level tables that a module may declare with
	// ext.Registry.LegacyConfig, as free maps. Today it holds [cases]; the core does not read
	// its keys. Read it with LegacyTable.
	//
	// @created-by T051
	Legacy map[string]map[string]any
	// ModuleProblems is the module-level problems that do not stop the start.
	// It is empty for now: T030 fills it and the status report reads it. A
	// core config error of a module table (an `enabled` that is not a bool)
	// fails the load instead.
	//
	// @created-by T015
	// @spec FR-018
	ModuleProblems []*Error
}

// MarkdownSource is one valid [[markdown.sources]] entry after defaults and
// path expansion.
//
// @created-by T006
// @modified-by T001
// @spec FR-007
type MarkdownSource struct {
	Name      string
	Path      string
	Namespace string
	Exclude   []string
	// Sync is true by default. With false, the sync export keeps the cards of this source
	// out of the sync folder.
	//
	// @created-by T001
	Sync bool
}

// Error describes an invalid setting. Line and Column are 1-based; Line 0
// means the position is unknown (for example a value from a flag or from the
// environment).
//
// @created-by T008
// @modified-by T009
// @spec FR-010
type Error struct {
	Path   string
	Line   int
	Column int
	Msg    string
}

// Error formats the error as "config error: <path>:<line>:<column>: <problem>",
// without ":<line>:<column>" when Line is 0.
//
// @created-by T008
// @spec FR-010
func (e *Error) Error() string {
	if e.Line == 0 {
		return fmt.Sprintf("config error: %s: %s", e.Path, e.Msg)
	}
	return fmt.Sprintf("config error: %s:%d:%d: %s", e.Path, e.Line, e.Column, e.Msg)
}

// rawFile is the TOML shape. The duration is a string until it is parsed.
//
// @created-by T009
// @spec FR-009
type rawFile struct {
	DataDir         *string      `toml:"data_dir"`
	LogLevel        *string      `toml:"log_level"`
	LogMaxSizeMB    *int         `toml:"log_max_size_mb"`
	LogMaxFiles     *int         `toml:"log_max_files"`
	ShutdownTimeout *string      `toml:"shutdown_timeout"`
	APIPort         *int         `toml:"api_port"`
	PanelPort       *int         `toml:"panel_port"`
	Projects        *rawProjects `toml:"projects"`
	Export          *rawExport   `toml:"export"`
	Instance        *rawInstance `toml:"instance"`
	Sync            *rawSync     `toml:"sync"`
	Bundle          *rawBundle   `toml:"bundle"`   // @created-by T012
	Markdown        *rawMarkdown `toml:"markdown"` // @created-by T007
	Due             *rawDue      `toml:"due"`      // @created-by T004
	MCP             *rawMCP      `toml:"mcp"`      // @created-by T004
	LLM             *rawLLM      `toml:"llm"`      // @created-by T001
	// Collectors is the [collectors] table. It has no toml tag on purpose:
	// go-toml matches the key "collectors" by field name, an unknown key in a
	// free map does not stop the load, and the template key test lists only
	// tagged fields.
	//
	// @created-by T003
	// @spec FR-010
	Collectors map[string]any
	// Cases is the old [cases] table. It has no toml tag, like Collectors: go-toml matches the
	// key "cases" by field name, so the keys inside stay out of the strict unknown-key check of
	// the core. A module reads it with Config.Legacy after it declared it; a build with no such
	// module gives a warning (T052).
	//
	// @created-by T052
	Cases map[string]any
	// Modules is the [modules.<name>] tables. It has no toml tag, like
	// Collectors: go-toml matches the key "modules" by field name, so the keys
	// inside stay out of the strict unknown-key check of the core.
	//
	// @created-by T015
	// @spec FR-018
	Modules map[string]map[string]any
}

// MCPProfile is one [mcp.profiles.<name>] table. Problem is empty when the
// profile is valid; an invalid profile does not stop the config from loading.
//
// @created-by T003
// @spec FR-011
type MCPProfile struct {
	MaxScope     string
	DefaultScope string
	Problem      string
}

// rawLLM is the [llm] table.
//
// @created-by T001
type rawLLM struct {
	Provider *string `toml:"provider"`
}

// llmProviders names the allowed values of llm.provider in error texts. The list
// must stay equal to the values of the setting llm.provider in ReadSettings
// (internal/carder/settings.go); the config package does not import carder.
//
// @created-by T001
const llmProviders = "claude-cli, anthropic-api or codex-cli"

// ValidLLMProvider reports whether v is an allowed value of llm.provider.
//
// @created-by T001
func ValidLLMProvider(v string) bool {
	switch v {
	case "claude-cli", "anthropic-api", "codex-cli":
		return true
	}

	return false
}

// applyLLMKeys checks the [llm] table and copies it to f.
//
// @created-by T001
func applyLLMKeys(path string, data []byte, raw *rawLLM, f *File) error {
	if raw == nil || raw.Provider == nil {
		return nil
	}
	v := *raw.Provider
	if !ValidLLMProvider(v) {
		line, col := tableKeyPosition(data, "llm", "provider")
		return &Error{Path: path, Line: line, Column: col, Msg: fmt.Sprintf("llm.provider: must be %s, got %q", llmProviders, v)}
	}
	f.LLMProvider = v

	return nil
}

// rawBundle is the [bundle] table.
//
// @created-by T012
// @spec FR-001
type rawBundle struct {
	Path *string `toml:"path"`
	// Folders is the [bundle.folders] table. It has no toml tag on purpose:
	// go-toml matches the key "folders" by field name, and the template key test
	// lists only tagged fields, because the keys of this table are user names.
	Folders map[string]string
}

// rawInstance is the [instance] table.
//
// @created-by T013
// @spec FR-002
type rawInstance struct {
	Name *string `toml:"name"`
	Mode *string `toml:"mode"` // @created-by T004
}

// rawSync is the [sync] table.
//
// @created-by T013
// @spec FR-001
type rawSync struct {
	Dir              *string  `toml:"dir"`
	ImportProjects   []string `toml:"import_projects"`
	ImportNamespaces []string `toml:"import_namespaces"`
	ExportProjects   []string `toml:"export_projects"` // @created-by T005
}

// rawExport is the [export] table.
//
// @created-by T005
// @spec FR-001
type rawExport struct {
	ObsidianDir *string `toml:"obsidian_dir"`
}

// rawProjects is the [projects] table.
//
// @created-by T009
// @spec FR-004
type rawProjects struct {
	WorktreeRoots []string `toml:"worktree_roots"`
}

// Load reads the configuration file at path. A missing file gives a zero File
// and no error. Unknown keys, wrong types, syntax errors and out-of-range
// values give a *Error.
//
// @created-by T008
// @modified-by T009
// @spec FR-009
func Load(path string) (File, error) {
	data, err := os.ReadFile(filepath.Clean(path))
	if errors.Is(err, os.ErrNotExist) {
		return File{}, nil
	}
	if err != nil {
		return File{}, &Error{Path: path, Msg: err.Error()}
	}

	var raw rawFile
	dec := toml.NewDecoder(bytes.NewReader(data)).DisallowUnknownFields()
	if err := dec.Decode(&raw); err != nil {
		return File{}, decodeError(path, err)
	}
	f, err := validate(path, data, raw)
	if err != nil {
		return File{}, err
	}
	f.legacy = legacyTables(raw)
	return f, nil
}

// legacyTables returns the old top-level tables of the file as free maps, so a module that
// declares one with ext.Registry.LegacyConfig can read it. It returns nil when the file has none.
//
// @created-by T051
// @modified-by T052
func legacyTables(raw rawFile) map[string]map[string]any {
	if len(raw.Cases) == 0 {
		return nil
	}
	return map[string]map[string]any{"cases": raw.Cases}
}

// decodeError maps a go-toml error to an *Error with its position.
//
// @created-by T009
// @modified-by T001
// @spec FR-009
func decodeError(path string, err error) error {
	var strict *toml.StrictMissingError
	if errors.As(err, &strict) && len(strict.Errors) > 0 {
		de := strict.Errors[0]
		line, col := de.Position()
		msg := "unknown key " + strings.Join(de.Key(), ".")
		if key := de.Key(); len(key) > 1 && key[0] == "llm" {
			msg += " (the only key in [llm] is provider: " + llmProviders + ")"
		}
		return &Error{Path: path, Line: line, Column: col, Msg: msg}
	}
	var de *toml.DecodeError
	if errors.As(err, &de) {
		line, col := de.Position()
		msg := de.Error()
		if k := strings.Join(de.Key(), "."); k != "" {
			msg = fmt.Sprintf("invalid value for %s: %s", k, msg)
		}
		return &Error{Path: path, Line: line, Column: col, Msg: msg}
	}
	return &Error{Path: path, Msg: err.Error()}
}

// validate checks ranges and converts the raw values to a File.
//
// @created-by T009
// @modified-by T003
// @modified-by T001
// @spec FR-009
func validate(path string, data []byte, raw rawFile) (File, error) {
	fail := func(key, problem string) error {
		line, col := keyPosition(data, key)
		return &Error{Path: path, Line: line, Column: col, Msg: key + ": " + problem}
	}
	f := File{DataDir: raw.DataDir, LogLevel: raw.LogLevel, LogMaxSizeMB: raw.LogMaxSizeMB, LogMaxFiles: raw.LogMaxFiles, APIPort: raw.APIPort, PanelPort: raw.PanelPort}
	if raw.LogLevel != nil && !validLevel(*raw.LogLevel) {
		return File{}, fail("log_level", fmt.Sprintf("must be debug, info, warn or error, got %q", *raw.LogLevel))
	}
	if v := raw.LogMaxSizeMB; v != nil && (*v < minLogMaxSizeMB || *v > maxLogMaxSizeMB) {
		return File{}, fail("log_max_size_mb", fmt.Sprintf("must be %d..%d, got %d", minLogMaxSizeMB, maxLogMaxSizeMB, *v))
	}
	if v := raw.LogMaxFiles; v != nil && (*v < minLogMaxFiles || *v > maxLogMaxFiles) {
		return File{}, fail("log_max_files", fmt.Sprintf("must be %d..%d, got %d", minLogMaxFiles, maxLogMaxFiles, *v))
	}
	if v := raw.APIPort; v != nil && *v != 0 && (*v < minAPIPort || *v > maxAPIPort) {
		return File{}, fail("api_port", fmt.Sprintf("must be 0 (API off) or %d..%d, got %d", minAPIPort, maxAPIPort, *v))
	}
	if v := raw.PanelPort; v != nil && (*v < minPanelPort || *v > maxPanelPort) {
		return File{}, fail("panel_port", fmt.Sprintf("must be %d..%d, got %d", minPanelPort, maxPanelPort, *v))
	}
	if raw.Projects != nil {
		roots, problem := checkWorktreeRoots(raw.Projects.WorktreeRoots)
		if problem != "" {
			line, col := keyPosition(data, "worktree_roots")
			return File{}, &Error{Path: path, Line: line, Column: col, Msg: "projects.worktree_roots: " + problem}
		}
		f.WorktreeRoots = roots
	}
	if raw.Export != nil && raw.Export.ObsidianDir != nil {
		dir := *raw.Export.ObsidianDir
		line, col := keyPosition(data, "obsidian_dir")
		if problem := checkExportShape(dir); problem != "" {
			return File{}, &Error{Path: path, Line: line, Column: col, Msg: "export.obsidian_dir " + problem}
		}
		f.ObsidianDir, f.obsidianLine, f.obsidianColumn = dir, line, col
	}
	if raw.Instance != nil && raw.Instance.Name != nil {
		name := strings.TrimSpace(*raw.Instance.Name)
		if n := utf8.RuneCountInString(name); n < 1 || n > maxInstanceNameLen {
			return File{}, fail("name", fmt.Sprintf("instance.name must be 1..%d characters after trim, got %d", maxInstanceNameLen, n))
		}
		f.InstanceName = name
	}
	if raw.Sync != nil {
		f.SyncImportProjects = raw.Sync.ImportProjects
		f.SyncImportNamespaces = raw.Sync.ImportNamespaces
		f.SyncExportProjects = raw.Sync.ExportProjects
		if raw.Sync.Dir != nil {
			dir := *raw.Sync.Dir
			line, col := keyPosition(data, "dir")
			if problem := checkExportShape(dir); problem != "" {
				return File{}, &Error{Path: path, Line: line, Column: col, Msg: "sync.dir " + problem}
			}
			f.SyncDir, f.syncLine, f.syncColumn = dir, line, col
		}
	}
	if raw.Bundle != nil {
		if raw.Bundle.Path != nil {
			f.BundlePath = *raw.Bundle.Path
		}
		if len(raw.Bundle.Folders) > 0 {
			names := make([]string, 0, len(raw.Bundle.Folders))
			for name := range raw.Bundle.Folders {
				names = append(names, name)
			}
			sort.Strings(names)
			for _, name := range names {
				value := raw.Bundle.Folders[name]
				if abs, _ := classifyRoot(value); strings.TrimSpace(value) == "" || !abs {
					line, col := tableKeyPosition(data, "bundle.folders", name)
					return File{}, &Error{Path: path, Line: line, Column: col, Msg: "bundle.folders." + name + " must be an absolute path"}
				}
			}
			f.BundleFolders = raw.Bundle.Folders
		}
	}
	if err := applyScopeKeys(path, data, raw, &f); err != nil {
		return File{}, err
	}
	if err := applyLLMKeys(path, data, raw.LLM, &f); err != nil {
		return File{}, err
	}
	f.markdown = newMarkdownFile(data, raw.Markdown)
	if raw.Due != nil {
		due, err := resolveDue(path, data, raw.Due)
		if err != nil {
			return File{}, err
		}
		f.due = &due
	}
	if err := applyCollectorKeys(path, data, raw.Collectors, &f); err != nil {
		return File{}, err
	}
	if err := applyModuleTables(path, data, raw.Modules, &f); err != nil {
		return File{}, err
	}
	if raw.ShutdownTimeout != nil {
		d, err := time.ParseDuration(*raw.ShutdownTimeout)
		if err != nil {
			return File{}, fail("shutdown_timeout", fmt.Sprintf("not a duration: %q", *raw.ShutdownTimeout))
		}
		if d < minShutdown || d > maxShutdown {
			return File{}, fail("shutdown_timeout", fmt.Sprintf("must be 1s..120s, got %s", d))
		}
		f.ShutdownTimeout = &d
	}
	return f, nil
}

// checkExportShape checks the form of an export folder: absolute and not a
// drive root. An empty dir is valid (export off). It returns a problem text
// that continues the sentence "export folder ...", or "".
//
// @created-by T023
// @spec FR-001
func checkExportShape(dir string) string {
	if dir == "" {
		return ""
	}
	abs, isRoot := classifyRoot(dir)
	switch {
	case !abs:
		return "must be an absolute path"
	case isRoot:
		return "must not be a drive root"
	}
	return ""
}

// CheckExportDir applies the rules of export.obsidian_dir to dir: absolute,
// not a drive root and not inside dataDir. An empty dir is valid. It returns a
// problem text such as "must be an absolute path", or "" when dir is fine.
// The export command uses it for --dir.
//
// @created-by T023
// @spec FR-001
func CheckExportDir(dir, dataDir string) string {
	if problem := checkExportShape(dir); problem != "" {
		return problem
	}
	if dir != "" && dataDir != "" && insideDir(dir, dataDir) {
		return "must not be inside data_dir"
	}
	return ""
}

// checkSyncDir applies the rules of sync.dir to dir: the export folder rules
// (absolute, not a drive root, not inside dataDir) and not equal to or inside
// exportDir. An empty dir is valid (exchange off). It returns a problem text,
// or "".
//
// @created-by T013
// @spec FR-001
func checkSyncDir(dir, dataDir, exportDir string) string {
	if problem := CheckExportDir(dir, dataDir); problem != "" {
		return problem
	}
	if dir != "" && exportDir != "" && insideDir(dir, exportDir) {
		return "must not be equal to or inside export.obsidian_dir"
	}
	return ""
}

// defaultInstanceName returns the host name cut to the allowed length, or ""
// when the host name is not known.
//
// @created-by T013
// @spec FR-002
func defaultInstanceName() string {
	host, err := os.Hostname()
	if err != nil {
		return ""
	}
	host = strings.TrimSpace(host)
	if utf8.RuneCountInString(host) > maxInstanceNameLen {
		host = string([]rune(host)[:maxInstanceNameLen])
	}
	return host
}

// checkWorktreeRoots drops blank entries and checks the rest. It returns the
// kept entries as written, or a problem text for the first bad entry.
//
// @created-by T009
// @spec FR-004
// @spec FR-010
func checkWorktreeRoots(entries []string) (roots []string, problem string) {
	for _, e := range entries {
		if strings.TrimSpace(e) == "" {
			continue
		}
		abs, isRoot := classifyRoot(strings.TrimSpace(e))
		switch {
		case !abs:
			return nil, `"` + e + `" is not an absolute path`
		case isRoot:
			return nil, `"` + e + `" is a drive root`
		}
		roots = append(roots, e)
	}
	return roots, ""
}

// classifyRoot tells whether s is an absolute path and whether it is only a
// drive or filesystem root. It does not use filepath.IsAbs, so the answer is
// the same on every OS. Only a leading two backslashes or "//" start a UNC
// path, where the root is "server\share" (fewer than three segments). A single
// leading backslash is drive-relative, so it is not absolute.
//
// @created-by T009
// @spec FR-004
func classifyRoot(s string) (abs, isRoot bool) {
	isSep := func(r rune) bool { return r == '/' || r == '\\' }
	segments := func(p string) int { return len(strings.FieldsFunc(p, isSep)) }
	for _, seg := range strings.FieldsFunc(s, isSep) {
		if seg == "." || seg == ".." {
			return false, false
		}
	}
	switch {
	case len(s) >= 2 && s[1] == ':' && (s[0]|0x20 >= 'a' && s[0]|0x20 <= 'z'):
		rest := s[2:]
		if rest == "" {
			return true, true
		}
		if !isSep(rune(rest[0])) {
			return false, false
		}
		return true, segments(rest) == 0
	case strings.HasPrefix(s, `\\`) || strings.HasPrefix(s, "//"):
		return true, segments(s) < 3
	case s != "" && s[0] == '/':
		return true, segments(s) == 0
	}
	return false, false
}

// keyPosition finds the 1-based line and column of a top-level key in the
// document. The key may be bare or quoted ("key" or 'key'). It returns 0, 0
// when the key line is not found, so the error omits the position.
//
// @created-by T009
// @spec FR-009
// @spec FR-010
func keyPosition(data []byte, key string) (line, col int) {
	forms := []string{key, `"` + key + `"`, "'" + key + "'"}
	for i, l := range strings.Split(string(data), "\n") {
		trimmed := strings.TrimLeft(l, " \t")
		for _, form := range forms {
			rest, ok := strings.CutPrefix(trimmed, form)
			if ok && strings.HasPrefix(strings.TrimLeft(rest, " \t"), "=") {
				return i + 1, len(l) - len(trimmed) + 1
			}
		}
	}
	return 0, 0
}

// tableKeyPosition finds the 1-based line and column of key inside the table
// [table]. The key may be bare or quoted. It returns 0, 0 when it is not found,
// so the error omits the position.
//
// @created-by T012
// @spec FR-001
func tableKeyPosition(data []byte, table, key string) (line, col int) {
	lines := strings.Split(string(data), "\n")
	inTable := false
	forms := []string{key, `"` + key + `"`, "'" + key + "'"}
	for i, l := range lines {
		trimmed := strings.TrimSpace(l)
		if strings.HasPrefix(trimmed, "[") {
			inTable = strings.Join(strings.Fields(strings.Trim(trimmed, "[] 	")), "") == table
			continue
		}
		if !inTable {
			continue
		}
		t := strings.TrimLeft(l, " 	")
		for _, form := range forms {
			if rest, ok := strings.CutPrefix(t, form); ok && strings.HasPrefix(strings.TrimLeft(rest, " 	"), "=") {
				return i + 1, len(l) - len(t) + 1
			}
		}
	}
	return 0, 0
}

// resolveBundlePath returns the absolute bundle path. An absolute value is kept
// as written; a relative one is resolved against the config folder.
//
// @created-by T012
// @spec FR-001
func resolveBundlePath(setting, configPath string) string {
	if setting == "" {
		return ""
	}
	if abs, _ := classifyRoot(setting); abs {
		return setting
	}
	return ResolveProfilePath(setting, configPath)
}

// validLevel reports whether s is an accepted log level.
//
// @created-by T009
// @spec FR-009
func validLevel(s string) bool {
	switch s {
	case "debug", "info", "warn", "error":
		return true
	}
	return false
}

// Resolve merges flags, environment, file and defaults (in this priority) into
// a Config.
//
// @created-by T008
// @modified-by T009
// @modified-by T015
// @modified-by T013
// @modified-by T012
// @modified-by T007
// @modified-by T003
// @modified-by T001
// @spec FR-009
// @spec FR-010
func Resolve(flags Overrides, env func(string) string, goos, home string) (Config, error) {
	// A missing default location is an error only when a setting needs it, so
	// an explicit --config and data folder work without APPDATA.
	defConfig, defData, defErr := DefaultPaths(goos, env, home)
	cfg := Config{
		ConfigPath:      firstSet(flags.ConfigPath, env("MEMORTEX_CONFIG"), defConfig),
		LogLevel:        defaultLogLevel,
		LogMaxSizeMB:    DefaultLogMaxSizeMB,
		LogMaxFiles:     DefaultLogMaxFiles,
		ShutdownTimeout: DefaultShutdownTimeout,
		APIPort:         DefaultAPIPort,
		PanelPort:       DefaultPanelPort,
	}
	if cfg.ConfigPath == "" {
		return Config{}, &Error{Path: "default paths", Msg: defErr.Error()}
	}
	file, err := Load(cfg.ConfigPath)
	if err != nil {
		return Config{}, err
	}
	if file.LogMaxSizeMB != nil {
		cfg.LogMaxSizeMB = *file.LogMaxSizeMB
	}
	if file.LogMaxFiles != nil {
		cfg.LogMaxFiles = *file.LogMaxFiles
	}
	if file.APIPort != nil {
		cfg.APIPort = *file.APIPort
	}
	if file.PanelPort != nil {
		cfg.PanelPort = *file.PanelPort
	}
	cfg.WorktreeRoots = file.WorktreeRoots
	if cfg.PanelPort == cfg.APIPort {
		return Config{}, &Error{Path: cfg.ConfigPath, Msg: "panel_port must differ from api_port"}
	}
	if file.ShutdownTimeout != nil {
		cfg.ShutdownTimeout = *file.ShutdownTimeout
	}

	fileDir, fileLevel := "", ""
	if file.DataDir != nil {
		fileDir = *file.DataDir
	}
	if file.LogLevel != nil {
		fileLevel = *file.LogLevel
	}
	cfg.DataDir = firstSet(flags.DataDir, env("MEMORTEX_DATA_DIR"), fileDir, defData)
	if cfg.DataDir == "" {
		return Config{}, &Error{Path: "default paths", Msg: defErr.Error()}
	}
	if problem := CheckExportDir(file.ObsidianDir, cfg.DataDir); problem != "" {
		return Config{}, &Error{Path: cfg.ConfigPath, Line: file.obsidianLine, Column: file.obsidianColumn, Msg: "export.obsidian_dir " + problem}
	}
	cfg.ObsidianDir = file.ObsidianDir
	if problem := checkSyncDir(file.SyncDir, cfg.DataDir, cfg.ObsidianDir); problem != "" {
		return Config{}, &Error{Path: cfg.ConfigPath, Line: file.syncLine, Column: file.syncColumn, Msg: "sync.dir " + problem}
	}
	cfg.SyncDir = file.SyncDir
	cfg.SyncImportProjects = file.SyncImportProjects
	cfg.SyncImportNamespaces = file.SyncImportNamespaces
	cfg.SyncExportProjects = file.SyncExportProjects
	cfg.BundlePath = resolveBundlePath(file.BundlePath, cfg.ConfigPath)
	cfg.BundleFolders = file.BundleFolders
	cfg.InstanceMode = firstSet(file.InstanceMode, instanceModeNormal)
	cfg.MCPDefaultScope = firstSet(file.MCPDefaultScope, scopeAll)
	cfg.MCPProfiles = file.MCPProfiles
	cfg.LLMProvider = file.LLMProvider
	cfg.InstanceName = file.InstanceName
	if cfg.InstanceName == "" {
		cfg.InstanceName = defaultInstanceName()
	}
	resolveMarkdown(&cfg, file.markdown, env, goos, home)
	cfg.Due = defaultDue()
	if file.due != nil {
		cfg.Due = *file.due
	}
	cfg.Collectors = file.collectors
	cfg.CollectorProblems = file.collectorProblems
	cfg.Modules = file.modules
	cfg.Legacy = file.legacy
	cfg.ModuleProblems = file.moduleProblems
	cfg.LogLevel = firstSet(fileLevel, cfg.LogLevel)
	for _, src := range []struct{ name, value string }{
		{"MEMORTEX_LOG_LEVEL", env("MEMORTEX_LOG_LEVEL")},
		{"--log-level", flags.LogLevel},
	} {
		if src.value == "" {
			continue
		}
		if !validLevel(src.value) {
			return Config{}, &Error{Path: src.name, Msg: fmt.Sprintf("invalid log level %q (want debug, info, warn or error)", src.value)}
		}
		cfg.LogLevel = src.value
	}
	return cfg, nil
}

// insideDir reports whether path is dir or lies below it. It treats both
// separators alike and ignores a trailing separator, so the answer is the same
// on every OS. A drive-letter path is compared without case.
//
// @created-by T005
// @spec FR-001
func insideDir(path, dir string) bool {
	norm := func(p string) string {
		p = strings.TrimRight(strings.ReplaceAll(p, `\`, "/"), "/")
		if len(p) >= 2 && p[1] == ':' {
			p = strings.ToLower(p)
		}
		return p
	}
	p, d := norm(path), norm(dir)
	return p == d || strings.HasPrefix(p, d+"/")
}

// firstSet returns the first non-empty value, or "" when all are empty.
//
// @created-by T009
// @spec FR-010
func firstSet(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}
