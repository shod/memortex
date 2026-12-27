package app

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"runtime"
	"slices"
	"strings"

	"github.com/shod/memortex/ext"
	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/exthost"
	"github.com/shod/memortex/internal/platform"
)

// Process exit codes of memortex (contracts/cli.md, research R12).
//
// @created-by T014
// @spec FR-001
// @spec FR-002
// @spec FR-007
const (
	ExitOK             = 0
	ExitFailure        = 1
	ExitUsage          = 2
	ExitConfig         = 3
	ExitAlreadyRunning = 4
	ExitNotRunning     = 5
	ExitForced         = 130
)

// cmdEnv is what a command body receives: the streams, the environment lookup
// and the resolved configuration. Config is the zero value for a command that
// does not need it (needsConfig is false).
//
// @created-by T015
// @modified-by T021
// @modified-by T041
// @spec FR-001
type cmdEnv struct {
	Stdout io.Writer
	Stderr io.Writer
	Getenv func(string) string
	Config config.Config
	Flags  *flag.FlagSet // the parsed flag set of the command

	// Host holds the enabled modules. It is nil when no module is built in or the
	// command needs no config.
	//
	// @created-by T016
	Host *exthost.Host
	// ModuleNames lists the names of the built-in modules (all of them, enabled or not).
	//
	// @created-by T016
	ModuleNames []string

	// Autostart and Executable replace the platform autostart and os.Executable
	// in tests. A nil value means the real one.
	Autostart  platform.Autostart
	Executable func() (string, error)
}

// command describes one memortex command. A later task replaces the stub
// run function of its command; the dispatcher does not change.
//
// @created-by T015
// @modified-by T022
// @spec FR-001
// @spec FR-002
type command struct {
	name        string
	summary     string
	usage       string // synopsis after "memortex [global flags]"
	needsConfig bool
	flags       func(fs *flag.FlagSet) // registers the command flags; may be nil
	run         func(ctx context.Context, env cmdEnv, args []string) int
	// module is the name of the module that owns the command. It is empty for a core command.
	// A module command parses its own flags; the core takes only the global flags out of its arguments.
	//
	// @created-by T022
	module string
}

// commands lists the commands in help order.
//
// @created-by T015
// @modified-by T020
// @modified-by T021
// @modified-by T041
// @modified-by T049
// @modified-by T050
// @modified-by T013
// @modified-by T023
// @modified-by T056
// @modified-by T016
// @modified-by T032
// @modified-by T010
// @modified-by T041
// @modified-by T018
// @modified-by T008
// @modified-by T032
// @modified-by T002
// @spec FR-001
func commands() []command {
	return []command{
		{
			name:        "run",
			summary:     "run the daemon in the foreground until it is stopped",
			usage:       "run",
			needsConfig: true,
			run:         runCommand,
		},
		{
			name:        "status",
			summary:     "report whether the daemon is running (exit 5 if not)",
			usage:       "status [--json]",
			needsConfig: true,
			flags: func(fs *flag.FlagSet) {
				fs.Bool("json", false, "print the report as JSON")
			},
			run: statusCommand,
		},
		{
			name:        "stop",
			summary:     "stop the running daemon (exit 5 if not running)",
			usage:       "stop",
			needsConfig: true,
			run:         stopCommand,
		},
		{
			name:        "search",
			summary:     "search the cards in the store",
			usage:       "search [flags] <query...>",
			needsConfig: true,
			flags: func(fs *flag.FlagSet) {
				fs.String("project", "", "limit to a project slug")
				fs.String("type", "", "limit to a card type")
				fs.String("namespace", "personal", "namespace to search")
				fs.String("scope", "all", "scope to search: personal, team or all")
				fs.String("since", "", "earliest date, YYYY-MM-DD")
				fs.String("until", "", "latest date, YYYY-MM-DD")
				fs.Int("limit", 0, "maximum number of results (default: store setting search.top_k)")
				fs.Bool("no-stale", false, "leave out cards of deleted files")
				fs.Bool("json", false, "print the results as JSON")
			},
			run: searchCommand,
		},
		{
			name:        "note",
			summary:     "record a short decision or note in memortex",
			usage:       "note [flags] <text...>",
			needsConfig: true,
			flags:       registerNoteFlags,
			run:         noteCommand,
		},
		{
			name:        "reject-link",
			summary:     "remove the automatic contradiction links between two cards",
			usage:       "reject-link [--json] <id> <id>",
			needsConfig: true,
			flags:       registerRejectLinkFlags,
			run:         rejectLinkCommand,
		},
		{
			name:        "rate",
			summary:     "mark a card as useful or wrong",
			usage:       `rate <card-id> useful|wrong [--reason "<text>"]`,
			needsConfig: true,
			flags:       registerRateFlags,
			run:         rateCommand,
		},
		{
			name:        "bundle",
			summary:     "check the configured bundle (bundle check; bundle check -h shows the JSON shape)",
			usage:       bundleUsage,
			needsConfig: true,
			run:         bundleCommand,
		},
		{
			name:        "decisions",
			summary:     "print the decisions of a project, newest first",
			usage:       "decisions [flags]",
			needsConfig: true,
			flags:       registerDecisionsFlags,
			run:         decisionsCommand,
		},
		{
			name:        "recent",
			summary:     "print the latest cards of all projects or one project",
			usage:       "recent [flags]",
			needsConfig: true,
			flags:       registerRecentFlags,
			run:         recentCommand,
		},
		{
			name:        "due",
			summary:     "print the due and late items of the markdown notes",
			usage:       "due [--days N] [--owner NAME] [--scope personal|team|all] [--limit N] [--json]",
			needsConfig: true,
			flags:       registerDueFlags,
			run:         dueCommand,
		},
		{
			name:        "card",
			summary:     "print one full card by its id",
			usage:       "card [--json] <id>",
			needsConfig: true,
			flags:       registerCardFlags,
			run:         cardCommand,
		},
		{
			name:        "mcp",
			summary:     "serve the MCP protocol on stdin and stdout",
			usage:       "mcp [--profile <name>]",
			needsConfig: true,
			flags:       registerMCPFlags,
			run:         mcpCommand,
		},
		{
			name:        "backfill-projects",
			summary:     "link existing sessions and cards to projects (stop the daemon first)",
			usage:       "backfill-projects [--dry-run] [--json]",
			needsConfig: true,
			flags: func(fs *flag.FlagSet) {
				fs.Bool("dry-run", false, "print the report and write nothing")
				fs.Bool("json", false, "print the report as JSON")
			},
			run: backfillProjectsCommand,
		},
		{
			name:        "export",
			summary:     "export the cards to an Obsidian folder",
			usage:       "export [--dir <path>] [--json]",
			needsConfig: true,
			flags: func(fs *flag.FlagSet) {
				fs.String("dir", "", "export folder for this run (default: [export] obsidian_dir)")
				fs.Bool("json", false, "print the report as JSON")
			},
			run: exportCommand,
		},
		{
			name:        "exchange",
			summary:     "run the card exchange with the other instances now",
			usage:       "exchange [--json]",
			needsConfig: true,
			flags: func(fs *flag.FlagSet) {
				fs.Bool("json", false, "print the result as JSON")
			},
			run: exchangeCommand,
		},
		{
			name:        "doctor",
			summary:     "check the memortex setup and report problems",
			usage:       "doctor [--json] [--llm]",
			needsConfig: true,
			flags:       registerDoctorFlags,
			run:         doctorCommand,
		},
		{
			name:    "version",
			summary: "print the version and exit",
			usage:   "version",
			run:     runVersion,
		},
		{
			name:        "install-autostart",
			summary:     "start the daemon at user logon",
			usage:       "install-autostart",
			needsConfig: true,
			run:         installAutostartCommand,
		},
		{
			name:        "uninstall-autostart",
			summary:     "remove the start at user logon",
			usage:       "uninstall-autostart",
			needsConfig: true,
			run:         uninstallAutostartCommand,
		},
	}
}

// Main runs memortex with the given arguments and returns the exit code.
// Global flags are accepted before and after the command name. Usage errors
// return ExitUsage; a configuration error returns ExitConfig.
//
// @created-by T014
// @modified-by T015
// @modified-by T021
// @modified-by T016
// @spec FR-001
// @spec FR-002
// @spec FR-007
func Main(args []string, stdout, stderr io.Writer, env func(string) string) int {
	return MainWith(args, stdout, stderr, env, nil)
}

// MainWith is Main for a build with modules. It builds the host of the enabled
// modules before a command that needs the config runs. A config error of a
// module returns ExitConfig; any other build error returns ExitFailure.
//
// @created-by T016
// @modified-by T022
// @spec FR-018
// @spec FR-007
func MainWith(args []string, stdout, stderr io.Writer, env func(string) string, modules []ext.Module) int {
	core := commands()
	var overrides config.Overrides

	global := newFlagSet("memortex", stderr, &overrides)
	global.Usage = func() {}
	err := global.Parse(args)
	// The commands of the modules follow the core commands; a core name wins. The table comes
	// from the host that is built with the real config, so a module that is switched off adds
	// no entry and Register runs once with the real config.
	early := buildEarlyHost(modules, core, overrides, env)
	cmds := append(slices.Clone(core), early.commands...)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			printUsage(stdout, cmds)
			return ExitOK
		}
		printUsage(stderr, cmds)
		return ExitUsage
	}
	rest := global.Args()
	if len(rest) == 0 {
		_, _ = fmt.Fprintln(stderr, "memortex: no command given")
		printUsage(stderr, cmds)
		return ExitUsage
	}

	cmd, ok := find(cmds, rest[0])
	if !ok {
		_, _ = fmt.Fprintf(stderr, "memortex: unknown command %q\n", rest[0])
		printUsage(stderr, cmds)
		return ExitUsage
	}

	fs := newFlagSet(cmd.name, stderr, &overrides)
	if cmd.flags != nil {
		cmd.flags(fs)
	}
	fs.Usage = func() {} // help is printed below, so it goes to the right stream
	cmdArgs, err := parseCommandArgs(cmd, fs, rest[1:], &overrides)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			printCommandHelp(stdout, cmd, fs)
			return ExitOK
		}
		// The flag package prints the reason for a core command; nothing does for a module command.
		if cmd.module != "" {
			_, _ = fmt.Fprintf(stderr, "%s: %v\n", cmd.name, err)
		}
		printCommandHelp(stderr, cmd, fs)
		return ExitUsage
	}

	cenv := cmdEnv{Stdout: stdout, Stderr: stderr, Getenv: env, Flags: fs}
	if cmd.needsConfig {
		// An unknown home gives "": DefaultPaths then reports "HOME is not set"
		// when an XDG fallback needs it.
		home, _ := os.UserHomeDir()
		cfg, err := config.Resolve(overrides, env, runtime.GOOS, home)
		if err != nil {
			_, _ = fmt.Fprintln(stderr, configMessage(err))
			return ExitConfig
		}
		cenv.Config = cfg
		if len(modules) > 0 {
			host := early.hostFor(overrides)
			if host == nil {
				host, err = exthost.Build(modules, cfg, coreNames(core))
				if err != nil {
					_, _ = fmt.Fprintln(stderr, "memortex: "+moduleBuildMessage(err))
					return moduleBuildExit(err)
				}
			}
			cenv.Host = host
		}
	}
	for _, m := range modules {
		cenv.ModuleNames = append(cenv.ModuleNames, m.Name())
	}
	return cmd.run(context.Background(), cenv, cmdArgs)
}

// newFlagSet returns a FlagSet with the global flags bound to overrides. The
// same variables are bound on the global set and on every command set, so a
// flag works before and after the command name.
//
// @created-by T015
// @spec FR-002
func newFlagSet(name string, out io.Writer, overrides *config.Overrides) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(out)
	fs.StringVar(&overrides.ConfigPath, "config", overrides.ConfigPath, "path of the config file")
	fs.StringVar(&overrides.DataDir, "data-dir", overrides.DataDir, "folder for the store, the logs and the lock")
	fs.StringVar(&overrides.LogLevel, "log-level", overrides.LogLevel, "log level: debug, info, warn or error")
	return fs
}

// find returns the command with the given name.
//
// @created-by T015
// @spec FR-001
func find(cmds []command, name string) (command, bool) {
	for _, c := range cmds {
		if c.name == name {
			return c, true
		}
	}
	return command{}, false
}

// configMessage returns the "config error: ..." line for err.
//
// @created-by T015
// @spec FR-010
// @spec FR-002
func configMessage(err error) string {
	var cerr *config.Error
	if errors.As(err, &cerr) {
		return cerr.Error()
	}
	return "config error: " + err.Error()
}

// printUsage writes the top-level help.
//
// @created-by T015
// @spec FR-001
func printUsage(w io.Writer, cmds []command) {
	var b strings.Builder
	b.WriteString("Usage: memortex [global flags] <command> [command flags] [args]\n\n")
	b.WriteString("Commands:\n")
	for _, c := range cmds {
		_, _ = fmt.Fprintf(&b, "  %-20s %s\n", c.name, c.summary)
	}
	b.WriteString("\nGlobal flags (also accepted after the command):\n")
	b.WriteString("  --config <path>      path of the config file\n")
	b.WriteString("  --data-dir <path>    folder for the store, the logs and the lock\n")
	b.WriteString("  --log-level <level>  debug, info, warn or error\n")
	b.WriteString("  -h, --help           show help\n")
	b.WriteString("\nRun \"memortex <command> -h\" for help on a command.\n")
	_, _ = io.WriteString(w, b.String())
}

// printCommandHelp writes the help of one command.
//
// @created-by T015
// @spec FR-001
func printCommandHelp(w io.Writer, cmd command, fs *flag.FlagSet) {
	_, _ = fmt.Fprintf(w, "Usage: memortex [global flags] %s\n\n%s.\n\nFlags:\n", cmd.usage, capitalize(cmd.summary))
	out := fs.Output()
	fs.SetOutput(w)
	fs.PrintDefaults()
	fs.SetOutput(out)
}

// capitalize upper-cases the first letter of s.
//
// @created-by T015
// @spec FR-001
func capitalize(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}
