# Writing a memortex module

A module adds tools, routes, commands, jobs and more to memortex. A module is Go code.
It uses only the public packages `ext`, `ext/extmain`, `ext/exttest` and `pkg/*`.

The reference module is [`examples/module`](../examples/module). Read it first.

## Version note (v0)

The extension API has version v0. A release can change it before v1.
A breaking change in `pkg/*` needs a new major version (FR-019b).
No exported signature of `ext`, `ext/extmain` or `ext/exttest` has a type from `internal/`.
The test `ext/signature_test.go` checks this rule.

## Write a module

A module is a value that implements `ext.Module`:

```go
type Module interface {
    Name() string                    // [a-z][a-z0-9_]*
    Register(r *ext.Registry) error  // declare the items; do no I/O
}
```

In `Register`, call the methods of the `Registry`. The host reads the items and builds the daemon,
the CLI and the MCP process.

| Method | What it adds |
|---|---|
| `Tool` | An MCP tool. A tool that writes data sets `Write` and calls a route of its module. |
| `Route` | An HTTP route on the daemon API. The core middleware runs first. |
| `Command` | A CLI command. |
| `Job` | A background job with an interval, `RunAtStart` and a pause policy. |
| `Migrations` | The migration track of the module (see below). |
| `DerivedKind` | A kind of derived card. |
| `BundleSection` | A folder of the settings bundle that the module reads. |
| `EventType` | The name of an event that the module publishes. |
| `Status` | Lines and JSON for `memortex status`. |
| `OnStart`, `OnCardsStored`, `OnNoteStored`, `OnScopeApply` | Hooks. |
| `Config` | The table `[modules.<name>]` of the config. |

### Migrations

A module has its own migration track. The track has its own version numbers.
A module never adds a core migration and never changes a core table.
Name the files `NNNN_name.sql` and list the owned tables in `MigrationTrack.Tables`.

### Config

The config table is `[modules.<name>]`. The key `enabled = false` turns the module off.
Read the other keys with `Config().Decode`. Return an `*ext.ConfigError` for a bad key.

## Contract rules

- **Own tables only.** The module writes only the tables that it owns. It never changes core tables.
- **Read cards through the API.** Read cards with `Cards()` or the view `ext_cards`.
  Do not read the core tables `cards`, `items` and `segments` directly.
- **Text is masked.** Pass text from a collected source through `pkg/redact` before you store it,
  publish it, send it to an LLM, log it or export it. Mask values by key name too
  (`password`, `token`, `secret`).
- **Fixed log messages.** Log a fixed message. Do not put collected text or file content in a log
  line. Return `*ext.SafeError` from a job or a hook when the message is safe to log.
- **No file content in problems.** A bundle problem has a fixed text. It has no file content.
- **Scope fails closed.** When the scope is unclear, treat the item as private. Use
  `ToolContext.ResolveScope` in tools. `Cards()` of a tool or a command returns only the cards
  inside the scope ceiling of the call. Leave out your own rows that belong to a card outside the
  scope too.
- **Hooks return fast.** A hook runs on the goroutine of the caller (the carder or the note
  request). Do only a short step in it, and wake a job with `Wake`. Do the real work in the job.
- **Respect limits.** Parse files with limits on size, depth and node count. A bad file gives a
  problem record and does not stop the other files.
- **No duplicates.** Two modules cannot use the same name, tool, route, command, table or bundle
  folder. A route also fails when its pattern overlaps another route, has no method, or is `/`.
  The start fails and the error names both owners.

## Test a module

`ext/exttest` starts the real daemon inside the test process. It uses a fake clock, a missing
Claude command and a free loopback port.

```go
func TestNotes(t *testing.T) {
    kit := exttest.Start(t, exttest.Options{Modules: []ext.Module{example.New()}})
    kit.SeedCards(exttest.SeedCard{Title: "first", Summary: "text"})
    res := kit.CLI("example", "list")
    if res.Code != 0 {
        t.Fatalf("code %d: %s", res.Code, res.Stderr)
    }
}
```

Use `exttest.TryStart` when the test expects the start to fail.

| Kit method | Use |
|---|---|
| `CLI` | Run a CLI command. |
| `API`, `URL` | Call the daemon API. |
| `CallTool`, `ToolNames` | Call an MCP tool through the real MCP server. |
| `Events` | Read the events of the daemon. |
| `Clock` | Move the fake clock with `Advance` or `Set`. |
| `Query` | Run a read-only query on the database. |
| `SeedCards`, `RecordNote` | Add test data. |
| `RunJob` | Run one pass of a job. |
| `WriteBundle` | Change the files of the settings bundle. |
| `Restart`, `Stop` | Restart or stop the daemon. |
| `Log` | Read the daemon log. |

Do not use fixed ports. Do not start real external programs or LLMs in tests.

## Build a binary with modules

A module repository has its own `main` package. It calls `extmain.Main`:

```go
package main

import (
    "os"

    "github.com/shod/memortex/ext/extmain"
)

func main() {
    os.Exit(extmain.Main(os.Args[1:], os.Stdout, os.Stderr, os.Getenv, mymodule.New()))
}
```

With no module, `extmain.Main` gives the open-source build.
Use `memortex bundle check` to check a settings bundle against the modules of the build.
