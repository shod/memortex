package ext

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"time"

	"github.com/shod/memortex/pkg/apiclient"
)

// Tool is an MCP tool of a module.
//
// @created-by T009
type Tool struct {
	Name, Description string
	InputSchema       json.RawMessage
	// Write marks a tool that changes data; it calls a route of its module
	// through ToolContext.Daemon.
	Write   bool
	Handler func(ctx context.Context, c ToolContext, args json.RawMessage) (ToolResult, error)
}

// ToolResult is the answer of a tool.
//
// @created-by T009
type ToolResult struct {
	// Text is the text content of the answer.
	Text string
	// IsError marks an answer that reports a failure of the tool call.
	IsError bool
}

// ToolContext is what a tool handler may use.
//
// @created-by T009
type ToolContext interface {
	Read(ctx context.Context, fn func(q Queryer) error) error
	Cards() CardReader
	// ResolveScope applies the client scope ceiling to the requested scope.
	ResolveScope(ctx context.Context, requested string) (ScopeDecision, error)
	// Daemon returns the API client of the running daemon.
	Daemon() *apiclient.Client
	Now() time.Time
	Config() Config
}

// ScopeDecision is the result of ResolveScope.
//
// @created-by T009
type ScopeDecision struct {
	// Scope is the effective scope for the call.
	Scope string
	// Capped is true when the ceiling lowered the requested scope.
	Capped bool
}

// ErrScopeHidden is the error of ResolveScope of a command when the instance is team-only and has
// no valid allowlist: every item is hidden. A command shows what a client with no access sees
// (an empty list, or a missing case).
var ErrScopeHidden = errors.New("allowlist not valid: team items are hidden")

// StoreNotFoundError is the error of Read of a command when the database file does not exist.
type StoreNotFoundError struct {
	// Path is the path of the missing database file.
	Path string
}

// Error returns the fixed text of the core read commands.
func (e *StoreNotFoundError) Error() string { return "store not found: " + e.Path }

// Unwrap lets errors.Is match fs.ErrNotExist.
func (e *StoreNotFoundError) Unwrap() error { return fs.ErrNotExist }

// Route is an HTTP route of a module. The core middleware runs first.
//
// @created-by T009
type Route struct {
	// Method is an HTTP method; Pattern is a Go 1.22 mux pattern without the method.
	Method, Pattern string
	Handler         http.Handler
}

// Exit codes of a command.
const (
	// ExitOK means success.
	ExitOK = 0
	// ExitFailure means a failed run.
	ExitFailure = 1
	// ExitUsage means a wrong command line.
	ExitUsage = 2
	// ExitConfig means a wrong config.
	ExitConfig = 3
	// ExitAlreadyRunning means the daemon already runs.
	ExitAlreadyRunning = 4
	// ExitNotRunning means the daemon does not run.
	ExitNotRunning = 5
)

// Command is a CLI command of a module.
//
// @created-by T009
type Command struct {
	Name, Summary, Usage string
	// Run returns an exit code (see ExitOK and the other Exit constants).
	Run func(ctx context.Context, c CommandContext, args []string) int
}

// CommandContext is what a command may use.
//
// @created-by T009
type CommandContext interface {
	Stdout() io.Writer
	Stderr() io.Writer
	Read(ctx context.Context, fn func(q Queryer) error) error
	Cards() CardReader
	ResolveScope(ctx context.Context, requested string) (ScopeDecision, error)
	Daemon() *apiclient.Client
	Now() time.Time
	Config() Config
}

// PausePolicy tells a job what to do while the daemon is paused.
//
// @created-by T009
type PausePolicy int

const (
	// PauseSkip skips the pass while paused. It is the default.
	PauseSkip PausePolicy = iota
	// PauseRun runs the pass while paused.
	PauseRun
)

// Job is a background job of a module.
//
// @created-by T009
type Job struct {
	Name string
	// Interval is the pass period. 0 means only Wake and RunAtStart.
	Interval   time.Duration
	RunAtStart bool
	Pause      PausePolicy
	Run        func(ctx context.Context, d Daemon) error
}

// MigrationTrack is the database migration track of a module.
//
// @created-by T009
type MigrationTrack struct {
	// FS and Dir locate the files NNNN_name.sql.
	FS  fs.FS
	Dir string
	// Tables are the tables that the module owns and may write.
	Tables []string
	// Adopt is optional. It finds the version of an existing database.
	Adopt func(ctx context.Context, q Queryer) (version int, err error)
}

// BundleSection is a folder of the bundle that a module reads.
//
// @created-by T009
type BundleSection struct {
	Folder string
	Load   func(ctx context.Context, d Daemon, in BundleLoad) error
}

// BundleLoad is the input of BundleSection.Load.
//
// @created-by T009
type BundleLoad struct {
	// Files are in layer order: low layer first.
	Files []BundleFile
	// Problems are core findings. A problem text has no file content.
	Problems []BundleProblem
}

// BundleFile is one file of a bundle section.
//
// @created-by T009
type BundleFile struct {
	Layer string
	Order int
	Path  string
	Data  []byte // at most 256 KiB
}

// BundleProblem is a core finding about a bundle file.
//
// @created-by T009
type BundleProblem struct {
	Layer   string
	Path    string
	Message string
}

// Status adds module data to the status output.
//
// @created-by T009
type Status struct {
	// Lines go to the text of `memortex status`, after the core lines.
	Lines func(ctx context.Context, c StatusContext) ([]string, error)
	// JSON goes to modules.<name> of `status --json` and `GET /status`.
	JSON func(ctx context.Context, c StatusContext) (any, error)
}

// StatusContext is what a status function may use.
//
// @created-by T009
type StatusContext interface {
	Read(ctx context.Context, fn func(q Queryer) error) error
	Now() time.Time
	Config() Config
}

// CardsStored is the payload of the OnCardsStored hook.
//
// @created-by T009
type CardsStored struct{ CardIDs []int64 }

// NoteStored is the payload of the OnNoteStored hook.
//
// @created-by T009
type NoteStored struct {
	CardID                      int64
	Title, Text, Project, Scope string
}

// ScopeChange is the payload of the OnScopeApply hook. The hook runs after the core item,
// segment and card steps, so it sees the new card scope. The core steps run again after the hook.
//
// @created-by T009
type ScopeChange struct{ ItemIDs []int64 } // empty: all items
