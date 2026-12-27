# Code Review: Phase 8

**Date**: 2026-11-18
**Feature**: specs/028-card-quality-feedback
**Scope**: git diff 028-card-quality-feedback...HEAD (commits b764ed3 T051, 60f9105 T052; T053 is a check run with no file change)
**Files reviewed**: 3 (`docs/prd.md`, `docs/design/architecture.md`, `docs/mcp-setup.md`)
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 2 |
| Correctness | 0 | 0 | 3 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 0 |
| Maintainability | 0 | 2 | 0 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **2** | **5** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] Edited migration 0002 block is half Russian, half English

- **Category**: Maintainability (AGENTS.md rule: English only; translate a non-English block you change)
- **File**: `docs/design/architecture.md:75`
- **Problem**: T052 rewrote the end of the "Migration 0002" bullet (lines 77-79) in English, but the first part of the same bullet (lines 75-77, "Migration 0002. Adds ..." (originally in Russian)) stays in Russian. AGENTS.md says that a changed block of older non-English text must be translated.
- **Recommendation**: Translate the whole "Migration 0002" bullet to English.

### [WARNING] Changed lines of the "State" section stay in Russian

- **Category**: Maintainability (AGENTS.md rule: English only)
- **File**: `docs/design/architecture.md:293`, `docs/design/architecture.md:307`
- **Problem**: Line 293 ("Ten features are ready, the MCP extension (018) and card quality (028):", originally in Russian) and line 307 ("The M2 stage completes the interface ...", originally in Russian) were changed in this phase but are still Russian. Line 293 also keeps the old count "ten features" next to the new item.
- **Recommendation**: Translate the changed lines (or the whole list) to English and fix the feature count wording.

### [INFO] FR-03 points to search.sql, but search.sql has no feedback factor

- **Category**: Spec compliance
- **File**: `docs/prd.md:34`
- **Problem**: FR-03 now describes the feedback factor and links `design/search.sql` as the reference. `docs/design/search.sql` has no feedback term; the factor is applied in Go (`internal/search/rank.go:62`, `feedbackFactor`). A reader of the SQL file does not see the factor.
- **Recommendation**: Add a comment to `docs/design/search.sql` that the feedback factor is applied in Go, or link `internal/search/rank.go` in FR-03.

### [INFO] Usage diagram names only two tools

- **Category**: Correctness
- **File**: `docs/design/architecture.md:273`
- **Problem**: The diagram shows `search, get_card -> POST /usage`. The real middleware (`internal/mcpserver/middleware.go:191`, `usageIDs`) reports usage for `search`, `search_context`, `recent`, `get_decisions`, `find_similar_features`, `get_project_summary` and `get_card`. The bullet text ("a tool that shows cards") is correct; the diagram is incomplete.
- **Recommendation**: Write "search, get_card, ... (tools that show cards)" in the diagram.

### [INFO] "One row per mark" ignores the 10-minute dedup

- **Category**: Correctness
- **File**: `docs/design/architecture.md:264`
- **Problem**: Possible inaccuracy: `card_feedback` is described as "one row per mark", but a repeated mark with the same uid, verdict, source and client within 10 minutes is not stored (`internal/store/migrations/0007_card_quality.sql:18`, dedup index).
- **Recommendation**: Mention the 10-minute dedup in one short clause.

### [INFO] FR-01 still says schema version 1

- **Category**: Correctness
- **File**: `docs/prd.md:32`
- **Problem**: FR-01 says "schema version 1" (originally in Russian), while `docs/design/schema.sql:11` and migration 0007 give version 7. The line is older than this phase (out of scope), but it now conflicts with the updated `docs/mcp-setup.md:157` and `docs/design/architecture.md:77`.
- **Recommendation**: In a later doc change, drop the version number from FR-01 or set it to 7 and translate the line.

### [INFO] Phase 8 tasks are not ticked; no record of the T053 check run

- **Category**: Spec compliance
- **File**: `specs/028-card-quality-feedback/tasks.md:177`
- **Problem**: T051-T053 are still `[ ]`, and the branch has no trace of the T053 run (`mise run check`, `go test -p 2`, `graphify update .`). The reviewer cannot confirm T053 from the diff.
- **Recommendation**: Tick T051-T053 after the phase passes, and confirm the T053 check output in the phase log.

## Verified against the code (no finding)

- Setting keys and defaults: `quality.thin_chars`, `quality.dup_threshold_pct` (80), `search.feedback_wrong_pct` (30), `search.feedback_useful_pct` (120), `feedback.reason_max` (500) match `internal/store/migrations/0007_card_quality.sql:54-61`.
- Tool count and names: eleven tools in `internal/mcpserver/server.go:166-233`; three writers (`record_outcome`, `record_note`, `rate_card`); "Eight tools only read data" is correct; the tool table in `docs/mcp-setup.md` has 11 rows.
- Unknown-tool message: the sorted list in `docs/mcp-setup.md:131-132` matches `sort.Strings(s.toolNames)` and `middleware.go:26`.
- `rate_card` input `id`, `verdict`, `reason` matches `internal/mcpserver/ratecard.go:68-70`.
- API paths: `POST /feedback`, `POST /usage`, `GET /quality`, `POST /quality/rebuild` (`internal/api/deps.go:156-184`); panel `GET /quality` and `POST /cards/{id}/feedback` (`internal/panel/page_quality.go:204`, `internal/panel/page_card.go:220`); the panel posts through `internal/apiclient`.
- Events and payloads: `feedback.recorded` (`card_id`, `verdict`) and `quality.built` (`built_at`, `status`) match `internal/apiproto/events.go:22-23`, `internal/app/feedbackapi.go:101`, `internal/app/quality.go:163-164`.
- Schema version 7: `docs/design/schema.sql:11` and migration 0007.
- Runner timing: first build after 1 minute, then every 60 minutes, plus `Wake` / `RequestRebuild` (`internal/app/quality.go:21-23,109-119`); error classes only `store_read` / `store_write` (`quality.go:180,209`).
- Table names and keys: `card_quality` (card_id, FK cascade), `quality_state`, `card_feedback`, `card_feedback_counts`, `card_usage` (card_uid, no FK) match migration 0007.
- Feedback factor: `wrong > useful` -> WrongPct, `useful > wrong` -> UsefulPct, else 1; pinned cards get the factor (`internal/search/rank.go:62-70,86-89`).
- CLI: `rate <card-id> useful|wrong [--reason]` (`internal/app/cli.go:135-137`); `status` prints a `Quality` line (`internal/app/status.go:714`).
- Architecture rule: component `quality` may depend on `store` and `redact` only (`.go-arch-lint.yml:87-88`); only `internal/app` imports `internal/quality`.
- Traceability: the §5 row 028 IDs in `docs/prd.md:143` match the `## Traceability` IDs of `spec.md` exactly.

## Positives

- All new text is English, short and in A2-B1 style; the PRD lines FR-03, FR-10, FR-50, FR-60, FR-61, FR-73 were translated when touched.
- Every fact checked (keys, tools, paths, events, timing, schema version, tables) matches the code.
- The PRD version and changelog line were updated together with the content.
- `docs/mcp-setup.md` gives agents a ready instruction line for `rate_card`.

REVIEW_RESULT: critical=0 warning=2 info=5 report=specs/028-card-quality-feedback/reviews/phase-8-workflow-kit-review.md

## Resolution (phase-runner)

- WARNING Russian text in the changed "Migration 0002" bullet: fixed, the whole bullet is English now.
- WARNING Russian "State" section: fixed, the heading, intro and list are English now; the intro no
  longer counts the features.
- INFO FR-03 link: the PRD now says that the factor is applied in `internal/search/rank.go`.
- INFO usage diagram: it now says `search and 6 more tools`.
- INFO dedup: the `card_feedback` text now names the 10-minute dedup.
- INFO T053 record: `mise run check` passed (exit 0; the renovate step printed only a local RE2
  warning and validated the config), `go test -p 2 ./...` passed, the p95 tests passed with `-p 1`,
  and `graphify update .` ran. The graph output is not tracked, so T053 has no commit.
- INFO tasks.md checkboxes: marked after this review (T054 stays open: manual).
- INFO FR-01 schema version 1: left as it is; the line is older than this feature.

REVIEW_RESULT: WARN
