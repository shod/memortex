# Code Review: Phase 9

**Date**: 2026-12-02
**Feature**: specs/013-more-agent-collectors
**Scope**: git diff 013-more-agent-collectors...HEAD (tasks T038, T039, T040; T041 and T042 are
manual and stay open; T043 runs separately)
**Files reviewed**: 6
**Rules loaded**: memortex-review
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 1 | 0 |
| Correctness | 0 | 0 | 0 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 1 |
| Test quality | 0 | 0 | 0 |
| Maintainability | 0 | 2 | 1 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **3** | **2** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] README still says that only Claude Code is collected

- **Category**: Maintainability
- **File**: `README.md:7`
- **Problem**: T040 changed the "Planned" line (`README.md:159`) to say that Codex sessions are
  collected. Three other places in the same file still describe Claude Code as the only agent
  source: the intro "A background daemon reads your Claude Code sessions" (`README.md:7`), the
  "How it works" diagram that starts with "Claude Code session files (~/.claude/projects)"
  (`README.md:34`), and the comparison table row "Sources today | Claude Code" (`README.md:58`).
  The table row now contradicts line 159 of the same README.
- **Recommendation**: Name Codex (and Markdown folders) in the intro, the diagram source line
  and the "Sources today" row, or make them agent-neutral.

### [WARNING] Architecture text on the Codex default roots does not match the code

- **Category**: Maintainability
- **File**: `docs/design/architecture.md:100`
- **Problem**: The text says the default roots are `$CODEX_HOME/sessions` and
  `$CODEX_HOME/archived_sessions`, and "Without `CODEX_HOME` the roots are below the user home".
  This reads as: the home roots apply only when `CODEX_HOME` is not set. The code always uses
  four default roots (`internal/collector/codex/config.go:55-68`): both `CODEX_HOME` roots and
  both `<home>/.codex` roots. A root with an unset variable is dropped
  (`internal/collector/claudecode/discover.go:23`), so with `CODEX_HOME` set the home roots are
  watched too. Line 104 also says "Codex roots set `Options.QuietMissingRoots`", but only the
  default roots do (`internal/collector/codex/collector.go:24`); roots set by hand keep the
  `root_missing` warning (research R8).
- **Recommendation**: List the four default roots, say that a root with an unset variable is
  dropped, and say that only the default roots are quiet when missing.

### [WARNING] research.md R16 still says "No change" for downstream consumers

- **Category**: Spec compliance
- **File**: `specs/013-more-agent-collectors/research.md:233`
- **Problem**: R16 records "Decision: No change" for downstream consumers. The Phase 8 review
  found two open gaps there: search results and MCP search answers carry a source name only for
  Markdown cards (FR-024 asks for the `codex` source in search results), and `itemScopeExpr`
  (`internal/store/scope.go:386`) has no `codex` branch, so Codex items never get team scope.
  Phase 9 added these gaps as "Known limits" to `docs/design/architecture.md:110-115`, and added a
  new section to `research.md`, but R16 itself is unchanged. A reader of the feature research
  sees a complete decision that the code does not meet, and FR-024 is still partly open.
- **Recommendation**: The phase runner decides. Either add an "Open items" note to R16 that names
  the two gaps and points to the user decision, or change FR-024 and record the scope decision.

### [INFO] Architecture intro and diagram still list only Claude Code as a source

- **Category**: Maintainability
- **File**: `docs/design/architecture.md:9`
- **Problem**: The "Idea" text says "(Claude Code sessions, later git, mail, Notion)", and the
  components diagram (`docs/design/architecture.md:22-24`) shows only Claude Code on the source
  side. The new section on line 92 describes Codex as collected. Minor inconsistency.
- **Recommendation**: Add Codex (and Markdown) to the idea line and the diagram sources.

### [INFO] First-sync benchmark: peak heap includes the baseline and memory is not bounded

- **Category**: Performance
- **File**: `internal/collector/codex/bench_test.go:146`
- **Problem**: `base` is read with `runtime.ReadMemStats` but never used, so `peak-heap-MB` and
  `peak-heap-B/session` (`:183-184`) are the absolute `HeapInuse`, not the growth during the
  sync. The "about 11 KB per session" figure in `research.md` divides the whole heap by the
  session count, so it is not a per-session cost. The setup registers `b.Cleanup` per iteration
  (`:94`, `:113`); with `b.N > 1` the earlier stores and temp folders stay open until the
  benchmark ends and raise the later peaks. T038 asks for "bounded memory", but the benchmark
  reports the peak and checks no bound (the research text says this openly). The 5 ms sampling
  can miss short peaks (possible).
- **Recommendation**: Report `peak - base.HeapInuse`, close the store and remove the folder at the
  end of each iteration, and describe the per-session figure as an upper bound.

## Checked and found correct

- Dialect methods in the architecture text (`Name`, `NewParser`, `MaxDepth`, `IsSessionFile`,
  `ExternalID`, `Retention`) match `internal/collector/claudecode/dialect.go:54-61`.
- `plan_update` → `TodoWrite` (`internal/collector/codex/items.go:88`, `:191`), legacy
  `event_msg` types, unknown item → generic `tool_use <type>` marker (`items.go:128`),
  `Event.ItemStream` and `Block.Label` all exist as described.
- Wiring: `ensureCodexSource`, `codexSet` on `claudeCodeSet.baseOptions` (gate, probe, wake) and
  the watcher for `claude_code` and `codex` sources (`internal/app/collectors.go:48-127`,
  `:334-349`) match the text. The known limits are true for the code now; no planned item is
  described as done.
- `docs/design/spec-collector-claude-code.md` §1 note is correct and links to the feature spec.
- Benchmarks: the parse benchmark uses the real shape (18 KB `base_instructions` meta line,
  `world_state` snapshots, `response_item` duplicates); the first-sync benchmark syncs 1 000
  sessions in day folders and checks 1 000 new items and no partial result. Benchmarks do not run
  in `go test ./...` without `-bench`. The temp home is short (`os.MkdirTemp("", "kb")`) and
  `Getenv` maps `CODEX_HOME`, `HOME` and `USERPROFILE` to it, so the real home is not read.
- Coverage tests check behavior: the default dialect, `depthBelowRoot` results inside and outside
  the root, the three warning texts, and that `watchBelow` with `record` marks the session file
  dirty and does not watch folders deeper than the dialect depth.
  `TestWatchBelowWarnsOnUnreadableFolders` uses a missing folder, not a permission change, so it
  is stable on Windows and cannot leave a folder locked. The name says "unreadable" but the case
  is "missing"; this is acceptable.
- The coverage numbers (codex 92.7%, claudecode 92.2%) were not re-run in this review; the CHECKS
  step runs the tests.

## Positives

- The new architecture section states the open scope and search-source gaps honestly instead of
  hiding them.
- The benchmark numbers in `research.md` say what they do not prove (one size only).
- The coverage tests reuse the shared `newEnv` helper and inject the fsnotify watcher instead of
  starting a real watch loop.

## Fixed after this review

One fix commit (phase runner, after this report):

- WARNING (README still names only Claude Code): fixed in the intro, the diagram and the
  "Sources today" row.
- WARNING (Codex default roots text): fixed. The doc lists the four default roots, the rule for an
  unset variable, and that only default roots are quiet when missing.
- WARNING (research R16 "No change"): a "Found later" note points to the two open Phase 8 gaps
  (source name on search results, no team scope for codex items). Both stay user decisions.
- INFO (idea line and components diagram): Codex added.
- INFO (peak heap includes the whole heap): the benchmark now reports the heap growth over the
  base and cleans up after each iteration; research.md has the new numbers.
- Found during the fix: with `CODEX_HOME` set to `<home>/.codex`, two pairs of default roots were
  the same folder, and every session file was listed twice. `expandedRoots` now skips a repeated
  root (`filepath.Clean`, no letter case on Windows). New tests in
  `internal/collector/codex/roots_dedup_test.go` fail without the fix.

The counts in the line below are the counts of this review, before these fixes.

REVIEW_RESULT: critical=0 warning=3 info=2 report=specs/013-more-agent-collectors/reviews/phase-9-workflow-kit-review.md
