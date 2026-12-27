package app

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"slices"

	"github.com/shod/memortex/internal/bundle"
	"github.com/shod/memortex/pkg/redact"
)

// bundleUsage is the synopsis of the bundle command group.
//
// @created-by T032
const bundleUsage = "bundle check [--json]"

// bundleCheckHelp is the help text of `bundle check`. It documents the JSON shape.
//
// @created-by T032
const bundleCheckHelp = `Usage: memortex [global flags] bundle check [--json]

Load the configured bundle and print its problems. The command does not need the daemon and
does not write the database. A module section reports its problems through a dry run of its
Load function.

Text output has one line for each problem:

  error|warning: file:line:col: message

and one line for each top-level bundle folder that the core and the modules do not know:

  skipped: <folder>/ (no module in this build reads it)

Flags:
  --json  print the same data as one JSON object:
          {"problems":[{"level":"error|warning","file":"<path>","line":1,"column":1,"message":"<text>"}],
           "skipped":["<folder>"]}
          "problems" and "skipped" are always lists, never null.

Exit codes: 0 (no error-level problem), 1 (an error-level problem), 3 (no bundle is configured
or the config is wrong).
`

// bundleProblemJSON is one problem in the output of `bundle check --json`.
//
// @created-by T032
type bundleProblemJSON struct {
	Level   string `json:"level"`
	File    string `json:"file"`
	Line    int    `json:"line"`
	Column  int    `json:"column"`
	Message string `json:"message"`
}

// bundleCheckJSON is the output of `bundle check --json`.
//
// @created-by T032
type bundleCheckJSON struct {
	Problems []bundleProblemJSON `json:"problems"`
	Skipped  []string            `json:"skipped"`
}

// bundleCommand runs the bundle command group. A missing or unknown subcommand gives exit 2.
//
// @created-by T032
// @spec FR-019
func bundleCommand(ctx context.Context, env cmdEnv, args []string) int {
	if len(args) == 0 {
		_, _ = fmt.Fprintf(env.Stderr, "bundle: need a subcommand; usage: memortex %s\n", bundleUsage)
		return ExitUsage
	}
	if args[0] != "check" {
		_, _ = fmt.Fprintf(env.Stderr, "bundle: unknown subcommand %q; usage: memortex %s\n", args[0], bundleUsage)
		return ExitUsage
	}
	return bundleCheckCommand(ctx, env, args[1:])
}

// bundleCheckCommand loads the configured bundle and prints its problems (contracts/build-surface.md
// section 4). It opens no database: the module sections run with a daemon that refuses writes.
//
// @created-by T032
// @spec FR-019
func bundleCheckCommand(ctx context.Context, env cmdEnv, args []string) int {
	fs := flag.NewFlagSet("bundle check", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	asJSON := fs.Bool("json", false, "")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			_, _ = io.WriteString(env.Stdout, bundleCheckHelp)
			return ExitOK
		}
		_, _ = fmt.Fprintf(env.Stderr, "bundle check: %v; usage: memortex %s\n", err, bundleUsage)
		return ExitUsage
	}
	if fs.NArg() > 0 {
		_, _ = fmt.Fprintf(env.Stderr, "bundle check: unexpected argument %q; usage: memortex %s\n", fs.Arg(0), bundleUsage)
		return ExitUsage
	}
	if env.Config.BundlePath == "" {
		_, _ = fmt.Fprintln(env.Stderr, "memortex: no bundle is configured (set bundle.path in the config)")
		return ExitConfig
	}
	out := checkBundle(ctx, env)
	if *asJSON {
		enc := json.NewEncoder(env.Stdout)
		if err := enc.Encode(out); err != nil {
			fail(env.Stderr, err)
			return ExitFailure
		}
	} else {
		for _, p := range out.Problems {
			_, _ = fmt.Fprintf(env.Stdout, "%s: %s:%d:%d: %s\n", p.Level, p.File, p.Line, p.Column, p.Message)
		}
		for _, f := range out.Skipped {
			_, _ = fmt.Fprintf(env.Stdout, "skipped: %s/ (no module in this build reads it)\n", f)
		}
	}
	for _, p := range out.Problems {
		if p.Level == "error" {
			return ExitFailure
		}
	}
	return ExitOK
}

// checkBundle collects the problems of the bundle: the allowlist files, the catalog and
// the dry run of the module sections. The lists are never nil.
//
// @created-by T032
// @spec FR-019
func checkBundle(ctx context.Context, env cmdEnv) bundleCheckJSON {
	cfg := env.Config
	snap := bundle.Load(cfg.BundlePath, cfg.BundleFolders)
	root := snap.Root
	secrets, text := redact.Secrets(), redact.Default()

	out := bundleCheckJSON{Problems: []bundleProblemJSON{}, Skipped: []string{}}
	seen := map[bundleProblemJSON]bool{}
	add := func(p bundleProblemJSON) {
		if !seen[p] {
			seen[p] = true
			out.Problems = append(out.Problems, p)
		}
	}
	addCore := func(ps []bundle.Problem) {
		for _, p := range ps {
			add(bundleProblemJSON{
				Level: level(p.Warning), File: secrets.Redact(p.File).Text, Line: p.Line, Column: p.Column,
				Message: text.Redact(p.Message).Text,
			})
		}
	}
	addCore(snap.Problems)
	addCore(bundle.LoadCatalog(root, moduleCardTypes(env.Host)...).Problems)

	var known []string
	if env.Host != nil {
		res := env.Host.CheckSections(ctx, root)
		known = res.Folders
		for _, p := range res.Problems {
			add(bundleProblemJSON{
				Level: level(p.Warning), File: p.File, Line: p.Line, Column: p.Column,
				Message: text.Redact(p.Message).Text,
			})
		}
	}
	slices.SortStableFunc(out.Problems, func(a, b bundleProblemJSON) int {
		return cmp.Or(cmp.Compare(a.File, b.File), cmp.Compare(a.Line, b.Line), cmp.Compare(a.Column, b.Column))
	})
	out.Skipped = append(out.Skipped, bundle.UnknownFolders(root, known)...)
	return out
}

// level returns the problem level word.
func level(warning bool) string {
	if warning {
		return "warning"
	}
	return "error"
}
