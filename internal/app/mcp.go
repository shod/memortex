package app

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"syscall"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/shod/memortex/internal/bundle"
	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/gitrepo"
	"github.com/shod/memortex/internal/mcpserver"
	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/internal/version"
	"github.com/shod/memortex/pkg/redact"
)

// mcpCommand serves the MCP protocol over stdin and stdout. The store opens
// read-only on the first tool call. Stdout carries only protocol messages
// (written by the SDK transport); errors go to stderr. The command never opens
// the log file and never creates the logs folder: only the run daemon owns them.
//
// Exit codes: 0 on EOF or on an interrupt or stop signal, 1 on any other
// transport error, 2 on extra arguments or on an unknown or invalid --profile.
//
// @created-by T050
// @modified-by T012
// @modified-by T020
// @modified-by T022
// @spec FR-006
// @spec FR-011
// @spec FR-027
func mcpCommand(ctx context.Context, env cmdEnv, args []string) int {
	if len(args) > 0 {
		_, _ = fmt.Fprintln(env.Stderr, "usage: memortex mcp takes no arguments")
		return ExitUsage
	}

	srv, msg := newMCPCommandServer(env)
	if msg != "" {
		_, _ = fmt.Fprintln(env.Stderr, msg)
		return ExitUsage
	}

	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()

	err := srv.Run(ctx, &mcp.StdioTransport{})
	if err == nil || ctx.Err() != nil ||
		errors.Is(err, io.EOF) || errors.Is(err, mcp.ErrConnectionClosed) || errors.Is(err, context.Canceled) {
		return ExitOK
	}
	_, _ = fmt.Fprintf(env.Stderr, "mcp: %v\n", err)
	return ExitFailure
}

// newMCPCommandServer builds the MCP server of the mcp command: the --profile flag resolves to
// a client profile before the server exists, so a bad profile serves no tool. A non-empty
// message is the fixed stderr line of a profile error. Logs go to stderr only.
//
// @created-by T022
// @modified-by T020
// @spec FR-006
// @spec FR-011
func newMCPCommandServer(env cmdEnv) (*mcpserver.Server, string) {
	profile, msg := resolveMCPProfile(env.Config, noteFlagValue(env.Flags, "profile"))
	if msg != "" {
		return nil, msg
	}
	opts := []mcpserver.Option{mcpserver.WithProfile(profile)}
	// The tools of the modules join the core tools (T020).
	if tools := moduleTools(env.Host, env.Config, env.Getenv); len(tools) > 0 {
		opts = append(opts, mcpserver.WithTools(tools))
	}
	opts = append(opts, mcpserver.WithDerivedCardTypes(moduleCardTypes(env.Host)))
	if logger, _, err := newLogger(env.Config, env.Stderr, logModeMCP); err == nil {
		opts = append(opts, mcpserver.WithLogger(logger))
		// The session log line holds the profile name only, never call arguments
		// (FR-011). It is a debug line: the stderr of a quiet session stays empty.
		logger.Debug("mcp session", "profile", profile.Name)
	}
	return newMCPServer(env.Config, opts...), ""
}

// newMCPServer builds the MCP server for a config. The database path (named in
// the not-found error) and the profile path are separate values.
//
// @created-by T050
// @modified-by T022
// @modified-by T021
// @modified-by T044
// @modified-by T017
// @modified-by T020
// @modified-by T032
// @modified-by T038
// @modified-by T005
// @spec FR-005
// @spec FR-006
// @spec FR-025
// @spec FR-032
func newMCPServer(cfg config.Config, opts ...mcpserver.Option) *mcpserver.Server {
	dbPath := config.StorePath(cfg.DataDir)
	open := func(ctx context.Context) (*store.Store, error) {
		return store.Open(ctx, dbPath, store.ReadOnly, readOnlyInstanceOpts(cfg)...)
	}
	// The profile.path setting lives in the store, which opens lazily, so the
	// about_me tool resolves the path on each call (T022).
	// The built-in profile carries the instance default scope; a later
	// WithProfile option (the --profile flag) replaces it.
	// A hand-built config without the key keeps the server default.
	var base []mcpserver.Option
	if cfg.MCPDefaultScope != "" {
		base = append(base, mcpserver.WithProfile(mcpserver.DefaultProfile(cfg.MCPDefaultScope)))
	}
	opts = append(append(base, []mcpserver.Option{
		mcpserver.WithTeamOnly(isTeamOnly(cfg)),
		mcpserver.WithDueSettings(dueSettings(cfg.Due)),
		mcpserver.WithProfilePath(config.ResolveProfilePath("", cfg.ConfigPath)),
		mcpserver.WithDaemon(newMCPDaemon(cfg)),
		mcpserver.WithProfilePathFunc(func(ctx context.Context, st *store.Store) string {
			return profilePathFromStore(ctx, st, cfg.ConfigPath)
		}),
		mcpserver.WithSourceResolver(mcpSourceResolver),
		mcpserver.WithOriginNormalizer(mcpOriginNormalizer),
		mcpserver.WithAllowlistMatcher(mcpAllowlistMatcher(cfg)),
	}...), opts...)
	// The working folder gives the current project. A Getwd error or a folder
	// without a project adds no option.
	if cwd, err := os.Getwd(); err == nil {
		home, _ := os.UserHomeDir()
		if slug := currentProjectSlug(cwd, cfg, home); slug != "" {
			opts = append(opts, mcpserver.WithCurrentProject(slug))
		}
	}
	return mcpserver.New(open, dbPath, version.Version, opts...)
}

// mcpSourceResolver maps a local path to the stored root and the origin of its repository, for
// the path input of explain_scope (research R9). The scope tables hold redacted values, so the
// root and the origin are redacted the same way as in the recompute. A path outside a
// repository is a candidate markdown source folder: it gives the cleaned absolute path as the
// root and an empty origin, so the store looks it up in scope_folders. A folder that is not
// stored stays personal (fail closed). A repository without an origin gives the root and an
// empty origin.
//
// @created-by T038
// @modified-by T049
// @spec FR-026
func mcpSourceResolver(path string) (root, origin string, ok bool) {
	found, ok := gitrepo.FindRoot(path)
	if !ok {
		abs, err := filepath.Abs(path)
		if err != nil {
			return "", "", false
		}
		// The folder roots are stored with the secrets redactor (upsertMarkdownFolders).
		return redact.Secrets().Redact(abs).Text, "", true
	}
	root = redact.Default().Redact(found).Text
	return root, redact.Secrets().Redact(readOrigin(found)).Text, true
}

// mcpOriginNormalizer normalizes a repository URL like the recompute does, for the url input of
// explain_scope. A value that is not a repository URL gives "".
//
// @created-by T038
// @spec FR-026
func mcpOriginNormalizer(url string) string {
	n, ok := gitrepo.NormalizeOrigin(url)
	if !ok {
		return ""
	}
	return redact.Secrets().Redact(n).Text
}

// mcpAllowlistMatcher returns the matcher of the live allowlist, for a source that the daemon has
// not seen. It loads the bundle on each call, as the daemon does. A missing or invalid allowlist
// gives personal and no rule (fail closed). A match gives team and the rule "pattern <p>".
//
// @created-by T038
// @spec FR-026
func mcpAllowlistMatcher(cfg config.Config) func(origin string) (scope, rule string) {
	return func(origin string) (string, string) {
		snap := bundle.Load(cfg.BundlePath, cfg.BundleFolders)
		if snap.State != bundle.StateOK {
			return scopePersonal, ""
		}
		if pattern, ok := snap.Match(origin); ok {
			return scopeTeam, scopeReasonPatternPrefix + pattern
		}
		return scopePersonal, scopeReasonNoMatch
	}
}

// dueSettings converts the [due] table of the config to the settings of the MCP server.
//
// @created-by T017
// @spec FR-002
func dueSettings(d config.Due) mcpserver.DueSettings {
	return mcpserver.DueSettings{
		DateField:       d.DateField,
		OwnerField:      d.OwnerField,
		NextActionField: d.NextActionField,
		StatusField:     d.StatusField,
		ClosedStatuses:  d.ClosedStatuses,
		Days:            d.Days,
		StallDays:       d.StallDays,
	}
}

// profilePathFromStore returns the profile file path: the profile.path setting
// when it is set, else the default. A read error gives the default.
//
// @created-by T022
// @spec FR-004
func profilePathFromStore(ctx context.Context, st *store.Store, configPath string) string {
	setting, _, err := st.GetSetting(ctx, profilePathSetting)
	if err != nil {
		setting = ""
	}
	return config.ResolveProfilePath(setting, configPath)
}

// currentProjectSlug returns the project slug of a working folder, or "" when
// the folder has no project. The folder is masked first, so a secret in the
// path never reaches a slug. It uses the same rules as the collector (R11).
//
// @created-by T015
// @modified-by T021
// @spec FR-032
func currentProjectSlug(cwd string, cfg config.Config, home string) string {
	masked := redact.Default().Redact(cwd).Text
	ref, ok := store.ProjectFromCwd(masked, projectRules(cfg, home))
	if !ok {
		return ""
	}
	return ref.Slug
}

// mcpProfileNameRe is the rule for a profile name (same as the config rule).
//
// @created-by T020
// @spec FR-011
var mcpProfileNameRe = regexp.MustCompile(`^[a-z0-9_-]{1,40}$`)

// resolveMCPProfile returns the client profile for the --profile value. An empty
// name or "default" gives the built-in profile with the instance default scope.
// A bad name, an unknown profile or an invalid profile gives a fixed stderr
// message. The message echoes the name only when it passed the name rule.
//
// @created-by T020
// @spec FR-011
func resolveMCPProfile(cfg config.Config, name string) (mcpserver.Profile, string) {
	if name == "" || name == "default" {
		return mcpserver.DefaultProfile(cfg.MCPDefaultScope), ""
	}
	if !mcpProfileNameRe.MatchString(name) {
		return mcpserver.Profile{}, "mcp: profile name is not valid"
	}
	p, ok := cfg.MCPProfiles[name]
	if !ok {
		return mcpserver.Profile{}, fmt.Sprintf("mcp: profile %q: not defined in config", name)
	}
	if p.Problem != "" {
		return mcpserver.Profile{}, fmt.Sprintf("mcp: profile %q: %s", name, p.Problem)
	}
	return mcpserver.Profile{Name: name, MaxScope: p.MaxScope, DefaultScope: p.DefaultScope}, ""
}

// registerMCPFlags registers the flags of the mcp command.
//
// @created-by T018
// @modified-by T020
// @spec FR-006
func registerMCPFlags(fs *flag.FlagSet) {
	fs.String("profile", "", "client profile from [mcp.profiles.<name>]; default is the built-in profile")
}
