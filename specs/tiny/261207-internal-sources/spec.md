# Tiny Fix: Show internal sources apart from collectors

**Date**: 2026-12-07
**Type**: feat
**Branch**: feat/internal-sources
**Scope**: large — user chose tiny-fix (about 7 files: store, apiproto, API, panel, status)
**Issue**: #76

## What

Four sources are written on demand, not by the scheduler: `manual` (notes), `Agent outcomes`,
`cases` and `sync:<id>` (`brain_sync`). The panel and `memortex status` show them like
collectors: an interval, `never synced` and a **Sync now** button that does nothing. A user
cannot tell a broken collector from a healthy internal source. This change marks these sources
as internal and shows the last write time and the card count for them.

## Root Cause

- `internal/api/handlers_read.go` `handleSources` and `internal/app/status.go` build every
  source the same way. Nothing marks a source that has no scheduler job.
- `internal/app/scheduler/scheduler.go` `start` never runs `brain_sync`, has no factory for
  `outcome` and `case`, and `profileFactory` refuses every `manual` source except `profile`.
  So these sources never get a sync run, and the panel shows `never synced`.

## Context

| File | Role |
|------|------|
| `internal/store/internalsources.go` | Change (new) — the internal rule and the write stats per source |
| `internal/apiproto/types.go` | Change — `Source` gets `internal`, `cards`, `last_write_at` |
| `internal/api/handlers_read.go` | Change — `GET /sources` fills the new fields |
| `internal/panel/page_sources.go`, `internal/panel/web/templates/sources.html` | Change — separate "Internal sources" panel |
| `internal/panel/web/templates/summary.html` | Change — summary row of an internal source |
| `internal/app/status.go` | Change — `SourceStatus` fields and the status text line |
| `docs/design/panel-visual.md` | Change — the sources page layout |
| `internal/store/note.go`, `outcome.go`, `cases.go`, `syncimport.go` | Context — the names and kinds of the internal sources |
| `internal/app/profile.go` | Context — `manual`/`profile` is a real collector |
| `internal/tui/status.go`, `internal/tray/state.go` | Context — no source list with an interval or Sync now; no change |

## Requirements

1. A source is internal when its kind is `outcome`, `case` or `brain_sync`, or its kind is
   `manual` and its name is not `profile`. One store function holds this rule.
2. `GET /sources` marks an internal source with `"internal": true` and sends its card count
   (`cards`) and the time of its last write (`last_write_at`, the newest `items.updated_at`).
   A collector source has none of these fields. `interval_s` stays in the answer for old clients.
3. When the read endpoints hide every item (`hidesAll`, fail closed), `cards` and
   `last_write_at` are left out. `internal` stays.
4. The panel `/sources` page shows collectors in the "Collectors" panel and internal sources in
   a separate "Internal sources" panel. An internal row has an `internal` badge, the card count
   and the last write time. It has no interval, no `never synced` and no **Sync now** button.
   An internal source with no write shows `no writes yet`.
5. The panel summary shows an internal source with an `internal` badge and
   `last write {time} · {N} cards` (or `no writes yet`), not `never synced`.
6. `memortex status` (text and JSON) marks an internal source the same way. The text line shows
   `internal` and the last write and the card count, not `every 900s` and `last sync never`.
   In team-only mode with a bundle state that is not `ok`, the counts are hidden.
7. Collectors, including `manual`/`profile` and an off collector, keep their current output.

## Plan

1. Add the store rule and a read of the write stats per internal source, with tests.
2. Add the fields to `apiproto.Source` and fill them in `handleSources`, with an API test on a
   real store that holds a note and an outcome.
3. Split the panel `/sources` rows and render the "Internal sources" panel; add the acceptance
   test; update the goldens and `docs/design/panel-visual.md`.
4. Change the summary row of an internal source, with a test.
5. Add the fields to `SourceStatus` and the text line in `sourcesLines`, with tests.

## Out of Scope

- A link from the `brain_sync` row to the exchange state.
- A change of `POST /sync` for an internal source name.
- The TUI and the tray: they show no source list with an interval or **Sync now**.
- A database migration: the change reads existing columns only.

## Done When

- All tasks in `tasks.md` are `[x]`.
- The project checks pass (phase CHECKS).
- The review has no CRITICAL findings, or the user accepted them.
