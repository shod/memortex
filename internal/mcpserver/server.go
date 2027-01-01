package mcpserver

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"sort"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/shod/memortex/internal/store"
)

// Opener opens the read-only store. The server calls it lazily on the first tool
// call and again after a failed open.
//
// @created-by T007
type Opener func(ctx context.Context) (*store.Store, error)

// Option configures a Server.
//
// @created-by T007
type Option func(*Server)

// Server is the MCP server with the read-only brain tools and the write tools.
//
// @created-by T007
// @spec FR-005
type Server struct {
	open        Opener
	path        string          // database path, named in the not-found error
	profilePath string          // profile file, read by the about_me tool (T022)
	profileFn   ProfilePathFunc // resolves the profile file at call time; wins over profilePath
	version     string
	log         *slog.Logger
	now         func() time.Time // clock; about_me and recent read it (T022, T025)
	curProject  string           // slug of the working-folder project (find_similar_features default)
	mcp         *mcp.Server
	toolNames   []string    // sorted names of the registered tools (FR-050)
	daemon      Daemon      // write path of record_outcome (T034); nil when not configured
	stderr      io.Writer   // receives the "mcp tool failed" lines (T047); default os.Stderr
	due         DueSettings // [due] settings of the due items tool (T007)
	// derivedTypes are the card types that modules register; the type filter accepts them
	// besides the core types (WithDerivedCardTypes).
	//
	// @created-by T060
	derivedTypes []string
	// defaultScope is the instance default scope of a call without scope (T010, T012).
	defaultScope string
	// clientProfile is the client profile from WithProfile; profile() prefers it (T019).
	clientProfile *Profile
	// teamOnly is true on a team-only instance: the read path hides every item while the
	// allowlist state is not ok (T032).
	teamOnly bool
	// resolveSource, normalizeOrigin and matchAllowlist are read by explain_scope (T038, T039).
	resolveSource   func(path string) (root, origin string, ok bool)
	normalizeOrigin func(url string) string
	matchAllowlist  func(origin string) (scope, rule string)

	// extTools are the tools of extension modules; New registers them last (T020).
	extTools []Tool

	mu    sync.Mutex
	store *store.Store // cached after the first successful open
}

// searchInput is the argument set of the search tool.
type searchInput struct {
	Query   string `json:"query" jsonschema:"words to search for, 1-1000 characters"`
	Project string `json:"project,omitempty" jsonschema:"project slug"`
	Type    string `json:"type,omitempty" jsonschema:"card type: a built-in type (note, decision, task, error_fix, howto, person, idea, run, outcome) or a custom id like incident"`
	Limit   *int   `json:"limit,omitempty" jsonschema:"number of cards, 1-50"`
	// Scope limits the call to personal or team items; it is cut by the profile ceiling.
	//
	// @created-by T012
	Scope string `json:"scope,omitempty" jsonschema:"personal, team or all"`
	// IncludeStale keeps cards of deleted markdown files; nil means true.
	//
	// @created-by T026
	IncludeStale *bool `json:"include_stale,omitempty" jsonschema:"keep cards of deleted files, default true"`
}

// similarInput is the argument set of the find_similar_features tool.
//
// @created-by T020
type similarInput struct {
	Query          string `json:"query" jsonschema:"words describing the feature, 1-1000 characters"`
	ExcludeProject string `json:"exclude_project,omitempty" jsonschema:"project slug to leave out; default is the current project"`
	Limit          *int   `json:"limit,omitempty" jsonschema:"total number of cards, 1-20"`
	// Scope is the common scope argument (T012).
	Scope string `json:"scope,omitempty" jsonschema:"personal, team or all"`
}

// getCardInput is the argument set of the get_card tool.
type getCardInput struct {
	ID int64 `json:"id" jsonschema:"card id, at least 1"`
	// Scope is the common scope argument (T012).
	Scope string `json:"scope,omitempty" jsonschema:"personal, team or all"`
}

// recentInput is the argument set of the recent tool.
type recentInput struct {
	Project string `json:"project,omitempty" jsonschema:"project slug"`
	Days    *int   `json:"days,omitempty" jsonschema:"look back this many days, 1-365"`
	Limit   *int   `json:"limit,omitempty" jsonschema:"number of cards, 1-50"`
	// Scope is the common scope argument (T012).
	Scope string `json:"scope,omitempty" jsonschema:"personal, team or all"`
}

// aboutMeInput is the argument set of the about_me tool: only the common scope argument.
//
// @modified-by T012
type aboutMeInput struct {
	Scope string `json:"scope,omitempty" jsonschema:"personal, team or all"`
}

// WithDerivedCardTypes sets the card types that the enabled modules register as derived card
// types. The type filter of the search tool accepts them besides the core types. Without it the
// filter accepts the core types only.
//
// @created-by T060
func WithDerivedCardTypes(types []string) Option {
	return func(s *Server) { s.derivedTypes = append(s.derivedTypes, types...) }
}

// WithProfilePath sets the profile file that the about_me tool reads.
//
// @created-by T007
func WithProfilePath(p string) Option {
	return func(s *Server) { s.profilePath = p }
}

// ProfilePathFunc resolves the profile file path at call time, for example from
// the profile.path setting of the open store.
//
// @created-by T022
type ProfilePathFunc func(ctx context.Context, st *store.Store) string

// WithProfilePathFunc sets a resolver for the profile file path. The about_me
// tool calls it on each call, so a changed setting applies without a restart.
// It wins over WithProfilePath.
//
// @created-by T022
func WithProfilePathFunc(f ProfilePathFunc) Option {
	return func(s *Server) { s.profileFn = f }
}

// WithClock sets the clock that the tools use for "now". The default is time.Now.
// Tests inject a fixed clock.
//
// @created-by T017
func WithClock(now func() time.Time) Option {
	return func(s *Server) {
		if now != nil {
			s.now = now
		}
	}
}

// WithCurrentProject sets the slug of the project of the server's working
// folder. find_similar_features excludes it by default.
//
// @created-by T014
// @modified-by T020
// @spec FR-031
func WithCurrentProject(slug string) Option {
	return func(s *Server) { s.curProject = slug }
}

// WithDefaultScope sets the instance default scope (`[mcp] default_scope`) that a data tool
// uses when a call has no scope argument. The empty value means "all".
//
// Without WithProfile the server builds its profile with DefaultProfile(scope). When both
// options are set, WithProfile wins and the default scope of the profile is used.
//
// @created-by T010
// @modified-by T012
// @spec FR-004
func WithDefaultScope(scope string) Option {
	return func(s *Server) { s.defaultScope = scope }
}

// WithProfile sets the client profile of this server: the scope ceiling and the default scope.
// Every tool resolves its scope through this profile, rate_card included (FR-012). It wins over
// WithDefaultScope.
//
// @created-by T017
// @modified-by T019
// @spec FR-006
// @spec FR-012
func WithProfile(p Profile) Option {
	return func(s *Server) { s.clientProfile = &p }
}

// WithTeamOnly sets the instance mode of this server. In team-only mode every data tool returns
// no item while the allowlist state is not ok, a missing allowlist included (FR-025).
//
// @created-by T032
// @spec FR-025
func WithTeamOnly(teamOnly bool) Option {
	return func(s *Server) { s.teamOnly = teamOnly }
}

// WithSourceResolver sets the function that maps a local path to the stored root and the origin
// of its repository. explain_scope uses it for the path input (research R9).
//
// The stored root and origin are in the redacted form of the scope tables.
//
// @created-by T035
// @modified-by T038
// @spec FR-026
func WithSourceResolver(f func(path string) (root, origin string, ok bool)) Option {
	return func(s *Server) { s.resolveSource = f }
}

// WithOriginNormalizer sets the function that normalizes a repository URL to host/owner/name.
// explain_scope uses it for the url input (research R9).
//
// An empty result means that the URL is not a repository URL.
//
// @created-by T035
// @modified-by T038
// @spec FR-026
func WithOriginNormalizer(f func(url string) string) Option {
	return func(s *Server) { s.normalizeOrigin = f }
}

// WithAllowlistMatcher sets the function that matches an origin against the live allowlist. It
// gives the scope and the rule of a source that the daemon has not seen (research R9).
//
// A missing or invalid allowlist gives personal and an empty rule (fail closed).
//
// @created-by T035
// @modified-by T038
// @spec FR-026
func WithAllowlistMatcher(f func(origin string) (scope, rule string)) Option {
	return func(s *Server) { s.matchAllowlist = f }
}

// ScopeSourceWired reports whether the three source options (resolver, normalizer and allowlist
// matcher) are all set. A wiring test in internal/app uses it.
//
// @created-by T038
// @spec FR-026
func (s *Server) ScopeSourceWired() bool {
	return s.resolveSource != nil && s.normalizeOrigin != nil && s.matchAllowlist != nil
}

// WithLogger sets the logger for unexpected errors. The default discards logs.
// The server never logs card text.
//
// @created-by T007
func WithLogger(l *slog.Logger) Option {
	return func(s *Server) {
		if l != nil {
			s.log = l
		}
	}
}

// WithStderr sets the writer for the one-line "mcp tool failed tool=<name>
// error=<text>" messages that the failure middleware writes when a report
// cannot be sent. The default is os.Stderr. Tests inject a buffer.
//
// @created-by T047
// @spec FR-052
func WithStderr(w io.Writer) Option {
	return func(s *Server) {
		if w != nil {
			s.stderr = w
		}
	}
}

// scopeDescription is the one sentence about the scope argument in every data tool description.
//
// @created-by T015
// @spec FR-030
const scopeDescription = "Optional scope: personal, team or all; the client profile can narrow it."

// New builds a server. path is the database file, used in error text. The store
// is not opened until the first tool call.
//
// @created-by T007
// @modified-by T006
// @modified-by T001
func New(open Opener, path string, version string, opts ...Option) *Server {
	s := &Server{open: open, path: path, version: version, log: slog.New(slog.NewTextHandler(io.Discard, nil)), now: time.Now, stderr: os.Stderr, due: DefaultDueSettings()}
	for _, o := range opts {
		o(s)
	}
	s.mcp = mcp.NewServer(&mcp.Implementation{Name: "memortex", Version: version}, &mcp.ServerOptions{Instructions: agentInstructions})
	addTool(s, &mcp.Tool{
		Name: "search",
		Description: "Search the user's past work (decisions, fixed errors, how-tos, project context) " +
			"with plain words. Returns short cards, best first. Call get_card for full details. " +
			"A card marked superseded_by is replaced by a newer card; check that card first." +
			" " + scopeDescription,
	}, bind(s, s.searchTool))
	addTool(s, &mcp.Tool{
		Name: "get_card",
		Description: "Get one card in full: exact facts (atoms), keywords, entities, related cards " +
			"and the source it came from. " + "A card marked superseded_by is replaced by a newer card; check that card first." +
			" " + scopeDescription,
	}, bind(s, s.getCardTool))
	addTool(s, &mcp.Tool{
		Name: "recent",
		Description: "List the user's newest cards, newest first, for questions like " +
			"'what did I do last week in project X'. " + "A card marked superseded_by is replaced by a newer card; check that card first." +
			" " + scopeDescription,
	}, bind(s, s.recentTool))
	addTool(s, &mcp.Tool{
		Name: "about_me",
		Description: "Get who the user is (profile) and what they work on now (active projects of the " +
			"last 30 days). Call this first in a new conversation." +
			" " + scopeDescription,
	}, bind(s, s.aboutMeTool))
	// @created-by T016
	addTool(s, &mcp.Tool{
		Name: "list_due",
		Description: "List the user's due items from markdown notes: notes whose next action date has passed, " +
			"is today or comes within N days, and tracked notes with no change for a long time. Use it for " +
			"questions like 'what is due this week', 'what is overdue', 'what does anna have to do'. " +
			"Call get_card with card_id for details." +
			" " + scopeDescription,
	}, bind(s, s.dueTool))
	addTool(s, &mcp.Tool{
		Name: "get_project_summary",
		Description: "Spec Kit specify stage: get one project in depth — path, active period, main " +
			"technologies, agreements (pinned and decision cards) and the latest work. Call it first for the " +
			"current project; use about_me for all projects. " + "A card marked superseded_by is replaced by a newer card; check that card first." +
			" " + scopeDescription,
	}, bind(s, s.getProjectSummaryTool))
	// @created-by T020
	addTool(s, &mcp.Tool{
		Name: "find_similar_features",
		Description: "Spec Kit specify stage: find similar features or fixes in OTHER projects (tasks, error " +
			"fixes, decisions, runs, outcomes), grouped by project. The current project is excluded by default. " +
			"A card marked superseded_by is replaced by a newer card; check that card first." +
			" " + scopeDescription,
	}, bind(s, s.findSimilarTool))
	// @created-by T019
	addTool(s, &mcp.Tool{
		Name: "search_context",
		Description: "Spec Kit specify stage: the same as search — ranked search over past work. Use 2-3 " +
			"short queries about the feature. " + "A card marked superseded_by is replaced by a newer card; check that card first." +
			" " + scopeDescription,
	}, bind(s, s.searchTool))
	// @created-by T027
	addTool(s, &mcp.Tool{
		Name: "get_decisions",
		Description: "Spec Kit plan stage: list the past decisions of a project (or one module) with the " +
			"reason and the rejected options, newest first. Do not propose a rejected option again without a new reason. " +
			"A card marked superseded_by is replaced by a newer card; check that card first." +
			" " + scopeDescription,
	}, bind(s, s.getDecisionsTool))
	// @created-by T039
	addTool(s, &mcp.Tool{Name: "explain_scope", Description: explainDescription}, bind(s, s.explainTool))
	// @created-by T039
	addTool(s, &mcp.Tool{Name: "list_sources", Description: sourcesDescription}, bind(s, s.sourcesTool))
	// @created-by T043
	// record_outcome is not bound: it writes through the daemon and never opens the store.
	recordTool := &mcp.Tool{
		Name:        "record_outcome",
		Description: recordOutcomeDescription,
		InputSchema: outcomeSchema(),
	}
	s.toolNames = append(s.toolNames, recordTool.Name)
	s.mcp.AddTool(recordTool, s.recordOutcomeTool)
	// @created-by T015
	// record_note is not bound either: it writes through the daemon.
	noteTool := &mcp.Tool{
		Name:        "record_note",
		Description: recordNoteDescription,
		InputSchema: noteSchema(),
	}
	s.toolNames = append(s.toolNames, noteTool.Name)
	s.mcp.AddTool(noteTool, s.recordNoteTool)
	// @created-by T025
	// rate_card writes through the daemon too.
	rateTool := &mcp.Tool{
		Name:        "rate_card",
		Description: rateCardDescription,
		InputSchema: rateCardSchema(),
	}
	s.toolNames = append(s.toolNames, rateTool.Name)
	s.mcp.AddTool(rateTool, s.rateCardTool)
	// @created-by T020
	s.registerExtTools()
	sort.Strings(s.toolNames)
	// @created-by T055
	s.mcp.AddReceivingMiddleware(s.failureMiddleware)
	// @created-by T044
	s.mcp.AddReceivingMiddleware(s.usageMiddleware)
	return s
}

// addTool registers a typed tool and records its name, so the FR-050 list is
// always the list of registered tools.
//
// @created-by T055
func addTool[In any](s *Server, t *mcp.Tool, h mcp.ToolHandlerFor[In, any]) {
	s.toolNames = append(s.toolNames, t.Name)
	mcp.AddTool(s.mcp, t, h)
}

// Run serves MCP on the transport until the peer disconnects or ctx ends. When
// it returns, it closes the cached store, so the database file is released.
//
// @created-by T007
// @modified-by T033
func (s *Server) Run(ctx context.Context, t mcp.Transport) error {
	defer s.closeStore()
	return s.mcp.Run(ctx, t)
}

// closeStore closes the cached store, if one was opened. It is safe to call when
// the store was never opened. It holds the mutex, so it does not race with
// getStore. A later call opens the store again.
//
// @created-by T033
func (s *Server) closeStore() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.store == nil {
		return
	}
	if err := s.store.Close(); err != nil {
		s.log.Error("mcp store close failed", "error", err.Error())
	}
	s.store = nil
}

// Close closes the store that the direct methods (Decisions, Recent, Card)
// opened. The CLI calls it after one command. It is safe to call more than once.
//
// @created-by T021
// @spec FR-024
func (s *Server) Close() { s.closeStore() }

// ErrorText maps an error of a direct method to one plain-words line, the same
// text that the MCP tool puts in its error result.
//
// @created-by T021
// @spec FR-021
func (s *Server) ErrorText(err error) string { return s.errorText(err) }

// toolFunc is a tool body that already has an open store.
//
// @created-by T008
type toolFunc[In any] func(ctx context.Context, st *store.Store, in In) (*mcp.CallToolResult, any, error)

// userError is an error whose text is safe to show to the agent as it is, for
// example "invalid limit: must be 1-50".
//
// @created-by T008
type userError string

// Error returns the message.
//
// @created-by T008
func (e userError) Error() string { return string(e) }

// bind wraps a tool body with the shared flow: get the store lazily, map open
// errors to plain words, call the body, map its errors to plain words.
//
// @created-by T008
// @spec FR-005
// @spec FR-006
func bind[In any](s *Server, fn toolFunc[In]) mcp.ToolHandlerFor[In, any] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in In) (*mcp.CallToolResult, any, error) {
		st, err := s.getStore(ctx)
		if err != nil {
			return errorResult(s.errorText(err)), nil, nil
		}
		res, out, err := fn(ctx, st, in)
		if err != nil {
			return errorResult(s.errorText(err)), nil, nil
		}
		return res, out, nil
	}
}

// getStore returns the store, opening it on the first call. Only a successful
// open is cached, so a database created later is picked up by the next call.
//
// @created-by T008
// @spec FR-005
func (s *Server) getStore(ctx context.Context) (*store.Store, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.store != nil {
		return s.store, nil
	}
	st, err := s.open(ctx)
	if err != nil {
		return nil, err
	}
	s.store = st
	return st, nil
}

// profile returns the profile of this server: the client profile from WithProfile, or else the
// built-in profile with the instance default scope. An empty default means "all".
//
// @created-by T012
// @modified-by T019
// @spec FR-012
func (s *Server) profile() Profile {
	if s.clientProfile != nil {
		return *s.clientProfile
	}
	def := s.defaultScope
	if def == "" {
		def = scopeAll
	}
	return DefaultProfile(def)
}

// allowlistUsable reports whether the bundle state needs no allowlist warning. "none" means no
// bundle is configured, so there is nothing to warn about. Any other state than "ok" fails
// closed (FR-017).
//
// @created-by T013
// @spec FR-017
func allowlistUsable(bundleState string) bool {
	return bundleState == "ok" || bundleState == "none" || bundleState == ""
}

// resolveScope applies the effective scope rule to the scope argument of one call. It reads the
// allowlist state of the store for the warning rule. In team-only mode only the state ok is
// usable: a missing allowlist hides all items too (FR-025).
//
// @created-by T012
// @modified-by T013
// @modified-by T032
// @spec FR-025
// @spec FR-003
// @spec FR-004
// @spec FR-010
func (s *Server) resolveScope(ctx context.Context, st *store.Store, requested string) (scopeResult, error) {
	state, err := st.ScopeState(ctx)
	if err != nil {
		return scopeResult{}, err
	}
	usable := allowlistUsable(state.BundleState)
	if s.teamOnly {
		usable = state.BundleState == "ok"
	}
	return effectiveScope(requested, s.profile(), usable, s.teamOnly)
}

// hidesAll reports whether the read path hides every item: the server is in team-only mode and
// the allowlist state is not ok. A missing allowlist counts as not ok (FR-025). The public read
// methods that the CLI calls use it, because they do not resolve a scope.
//
// @created-by T032
// @spec FR-025
func (s *Server) hidesAll(ctx context.Context, st *store.Store) (bool, error) {
	if !s.teamOnly {
		return false, nil
	}
	state, err := st.ScopeState(ctx)
	if err != nil {
		return false, err
	}
	return state.BundleState != "ok", nil
}

// errorText maps an error to one plain-words line. It never includes card
// text or SQL: unknown errors get a fixed safe text.
//
// @created-by T008
// @spec FR-005
func (s *Server) errorText(err error) string {
	var plain userError
	var sm *store.SchemaMismatchError
	switch {
	case errors.As(err, &plain):
		return string(plain)
	case errors.Is(err, ErrInvalidScope):
		return ErrInvalidScope.Error()
	case errors.Is(err, ErrScopeOutsideCeiling):
		// The text names only the requested scope and the ceiling, never an item.
		return err.Error()
	case errors.Is(err, fs.ErrNotExist):
		return fmt.Sprintf("memortex database not found at %s; start the daemon: memortex run", s.path)
	case errors.As(err, &sm):
		return fmt.Sprintf("memortex database schema is version %d, this memortex needs %d; "+
			"update memortex or start the daemon to migrate", sm.Found, sm.Want)
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return "memortex database error: the request was cancelled or timed out"
	default:
		// Log the cause (error text only, never card text) so it is not lost.
		s.log.Error("mcp tool failed", "error_type", fmt.Sprintf("%T", err), "error", err.Error())
		return "memortex database error: could not read the database"
	}
}

// errorResult builds a tool result with isError set and one text line.
//
// @created-by T008
func errorResult(text string) *mcp.CallToolResult {
	return &mcp.CallToolResult{
		IsError: true,
		Content: []mcp.Content{&mcp.TextContent{Text: text}},
	}
}
