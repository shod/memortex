package app

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"runtime"
	"strings"

	"github.com/shod/memortex/ext"
	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/exthost"
	"github.com/shod/memortex/internal/mcpserver"
	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/pkg/apiclient"
)

// moduleCommandFailedText is the line of a module command that panics.
const moduleCommandFailedText = "memortex: the command failed"

// earlyHost is the host that MainWith builds before it picks the command, and the command
// table entries of its modules.
//
// @created-by T022
type earlyHost struct {
	host      *exthost.Host
	overrides config.Overrides
	commands  []command
}

// hostFor returns the early host when it was built with the same global flags, or nil. A flag
// after the command name (for example --config) can change the config; then the caller builds
// the host again.
func (e earlyHost) hostFor(overrides config.Overrides) *exthost.Host {
	if e.host != nil && e.overrides == overrides {
		return e.host
	}
	return nil
}

// buildEarlyHost builds the host of the modules with the config of the global flags and returns
// the command table entries of the enabled modules. The table is needed before the command is
// known, so it is built before the command runs. Register is called once with the real config
// and the same host serves the command (contract section 1). When the config or the build
// fails, the table comes from a scan with an empty config, so the command still finds its entry
// and the build error is reported when a command that needs the config runs. A module that is
// switched off in the config has no entry.
//
// @created-by T022
// @spec FR-007
func buildEarlyHost(modules []ext.Module, core []command, overrides config.Overrides, env func(string) string) earlyHost {
	if len(modules) == 0 {
		return earlyHost{}
	}
	home, _ := os.UserHomeDir()
	cfg, err := config.Resolve(overrides, env, runtime.GOOS, home)
	if err == nil {
		host, err := exthost.Build(modules, cfg, coreNames(core))
		if err == nil {
			var out []command
			for _, it := range host.Modules() {
				out = append(out, commandsOf(it)...)
			}
			return earlyHost{host: host, overrides: overrides, commands: out}
		}
	}
	return earlyHost{commands: scanModuleCommands(modules)}
}

// commandsOf returns the command table entries of one module.
func commandsOf(it ext.RegistryItems) []command {
	var out []command
	for _, c := range it.Commands {
		out = append(out, command{
			name: c.Name, summary: c.Summary, usage: c.Usage, needsConfig: true,
			module: it.Module, run: moduleCommandRun(it.Module, c.Name),
		})
	}
	return out
}

// scanModuleCommands reads the commands with an empty module config. It is the fallback when
// the config or the host build fails. A module that fails here adds no entry.
//
// @created-by T022
func scanModuleCommands(modules []ext.Module) []command {
	var out []command
	for _, m := range modules {
		reg, err := ext.NewRegistry(m.Name(), nil)
		if err != nil || m.Register(reg) != nil {
			continue
		}
		out = append(out, commandsOf(reg.Items())...)
	}
	return out
}

// parseCommandArgs parses the arguments after the command name. A core command parses all of
// them with its flag set. A module command owns its flags: the core takes only the global flags,
// from any position, and passes all other arguments to the command in the same order. The search
// ends at "--", which stays with all arguments after it. The core reads -h and --help only before
// the first argument of the command. A core command reads flags only up to its first positional
// argument (the rule of the flag package); a module command gets its global flags from any
// position before "--".
//
// @created-by T022
// @modified-by T002
// @spec FR-007
func parseCommandArgs(cmd command, fs *flag.FlagSet, args []string, overrides *config.Overrides) ([]string, error) {
	if cmd.module == "" {
		err := fs.Parse(args)
		return fs.Args(), err
	}
	rest := make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		if args[i] == "--" {
			return append(rest, args[i:]...), nil
		}
		name, value, hasValue := splitFlag(args[i])
		target := globalFlagTarget(name, overrides)
		if target == nil {
			if len(rest) == 0 && (name == "h" || name == "help") {
				return nil, flag.ErrHelp
			}
			rest = append(rest, args[i])
			continue
		}
		if !hasValue {
			i++
			if i == len(args) {
				return nil, fmt.Errorf("flag needs an argument: -%s", name)
			}
			value = args[i]
		}
		*target = value
	}
	return rest, nil
}

// globalFlagTarget returns the field of overrides that the global flag name sets, or nil when
// the name is not a global flag.
//
// @created-by T002
func globalFlagTarget(name string, overrides *config.Overrides) *string {
	switch name {
	case "config":
		return &overrides.ConfigPath
	case "data-dir":
		return &overrides.DataDir
	case "log-level":
		return &overrides.LogLevel
	}
	return nil
}

// splitFlag splits "-name=value" or "--name" into its parts. An argument that is not a flag
// gives an empty name.
func splitFlag(arg string) (name, value string, hasValue bool) {
	if len(arg) < 2 || arg[0] != '-' {
		return "", "", false
	}
	name = strings.TrimPrefix(strings.TrimPrefix(arg, "-"), "-")
	name, value, hasValue = strings.Cut(name, "=")
	return name, value, hasValue
}

// moduleCommandRun returns the run function of one module command. It finds the command in the
// host, so a module that is switched off gives an unknown command. It builds the command
// context over the read-only store, the scope rule of the core and the daemon client, and it
// keeps a panic text out of the output.
//
// @created-by T022
// @spec FR-007
func moduleCommandRun(module, name string) func(ctx context.Context, env cmdEnv, args []string) int {
	return func(ctx context.Context, env cmdEnv, args []string) (code int) {
		run := findModuleCommand(env.Host, module, name)
		if run == nil {
			_, _ = fmt.Fprintf(env.Stderr, "memortex: unknown command %q\n", name)
			return ExitUsage
		}
		// The server owns the read-only store and the scope rule; Close ends the store.
		srv := newMCPServer(env.Config)
		defer srv.Close()
		call := srv.ExtCall()
		storePath := config.StorePath(env.Config.DataDir)
		cc, err := env.Host.CommandContext(module, exthost.CommandDeps{
			Stdout: env.Stdout, Stderr: env.Stderr,
			Store: func(ctx context.Context) (*store.Store, error) {
				st, err := call.Store(ctx)
				return st, commandReadError(err, storePath)
			},
			ResolveScope: func(ctx context.Context, requested string) (ext.ScopeDecision, error) {
				s, err := call.ResolveScope(ctx, requested)
				return ext.ScopeDecision{Scope: s.Scope, Capped: s.Capped}, commandReadError(err, storePath)
			},
			Daemon: func() *apiclient.Client { return moduleDaemonClientEnv(env.Config, env.Getenv) },
			Now:    call.Now,
		})
		if err != nil {
			_, _ = fmt.Fprintln(env.Stderr, "memortex: "+err.Error())
			return ExitFailure
		}
		defer func() {
			// The panic value may hold text of a collected source, so it is not printed.
			if recover() != nil {
				_, _ = fmt.Fprintln(env.Stderr, moduleCommandFailedText)
				code = ExitFailure
			}
		}()
		return run(ctx, cc, args)
	}
}

// commandReadError maps the errors of the core that a module command must tell apart: the hidden
// scope of a team-only instance becomes ext.ErrScopeHidden, and a missing database file becomes
// *ext.StoreNotFoundError with the path, the text of the core read commands. Other errors pass.
func commandReadError(err error, storePath string) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, mcpserver.ErrToolScopeHidden):
		return ext.ErrScopeHidden
	case errors.Is(err, fs.ErrNotExist):
		return &ext.StoreNotFoundError{Path: storePath}
	}
	return err
}

// findModuleCommand returns the Run function of a command of an enabled module, or nil.
func findModuleCommand(host *exthost.Host, module, name string) func(context.Context, ext.CommandContext, []string) int {
	if host == nil {
		return nil
	}
	for _, it := range host.Modules() {
		if it.Module != module {
			continue
		}
		for _, c := range it.Commands {
			if c.Name == name {
				return c.Run
			}
		}
	}
	return nil
}

// moduleDaemonClientEnv returns the API client of the running daemon, found with the given
// environment lookup. When the daemon is not found, the client points to an address with no
// server, so its calls fail with the not-running error.
//
// @created-by T022
func moduleDaemonClientEnv(cfg config.Config, getenv func(string) string) *apiclient.Client {
	ep, err := apiclient.Discover(apiclient.DiscoverOptions{ConfigPath: cfg.ConfigPath, DataDir: cfg.DataDir, Getenv: getenv})
	if err != nil {
		return apiclient.New(apiclient.Endpoint{Addr: notRunningAddr})
	}
	return apiclient.New(ep)
}
