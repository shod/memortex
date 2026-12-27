# Code Review: Phase 8

**Date**: 2026-11-09
**Feature**: specs/009-panel
**Scope**: git diff 009-panel...HEAD (T037, T038, T039, T040, T041)
**Files reviewed**: 8
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 2 |
| Correctness | 0 | 0 | 0 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 2 | 6 |
| Maintainability | 0 | 1 | 0 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **3** | **8** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] The perf test passes when every search fails

- **Category**: Test quality
- **File**: `internal/panel/perf_test.go:213` (checks at lines 213–218)
- **Problem**: The timed call checks only `200` and `</html>`. The search page answers 200 also when the daemon call fails: `loadView` (`internal/panel/views.go:186`) returns a page with a banner, and `page_search.go:190` renders it with status 200. So a broken API path (wrong token, wrong Host port, a store error) gives fast 200 pages with "No cards found" or a banner, and the p95 check passes. The test then proves nothing about SC-002. A failed search is also faster than a real one, so a regression can look like an improvement.
- **Recommendation**: In `call`, also require `<ol class="hits">` in the body and the absence of the banner texts (`bannerDaemonDown`, `bannerRefused` via `PageView.BannerText()` constants). All 20 control queries return hits over the fixture, so this check is stable. Optionally count `<li` in the hits list and require at least 1.

### [WARNING] The secret test never gives the token to the code that holds it in production

- **Category**: Test quality
- **File**: `internal/panel/secrets_test.go:147` (and the case table at line 337)
- **Problem**: In the "healthy daemon" case the token goes only into `fakeBackend.Token`, a field that no panel code reads. In the error cases it goes into error values that the test builds by hand. The real token holder is `apiBackend` (it reads `api.token`, sets `Authorization`, and wraps `net/http` and `apiclient` errors). No case runs `apiBackend`, so a leak through a real wrapped error, a retry log, or an `Authorization` echo is not covered. FR-003 says the token stays inside the panel server; the test proves this only for the page layer.
- **Recommendation**: Add one case that uses `newAPIBackend` over a real `api.New` server, built like `startPerfDaemon` (perf_test.go:125) or `TestIntegrationLiveCardAndDaemonDown`: (a) a good token, flows run, scan; (b) the server closed after login (`ErrNotRunning` path); (c) a wrong token in `api.token` (`ErrUnauthorized` path). Scan the same answers and the log for the token from `api.token`.

### [WARNING] `store` in panel `mayDependOn` is an unapproved and avoidable exception

- **Category**: Maintainability
- **File**: `.go-arch-lint.yml:71`
- **Problem**: AGENTS.md says an arch exception needs a human decision. The entry says "needs human approval" but the phase merges it. go-arch-lint cannot limit the exception to `perf_test.go`: any file in `internal/panel` may now import `store`. `TestBrainPanelBuildHasNoForbiddenDependency` catches it for the binary build, which reduces the risk, but the arch rule itself is open. Also, the comment in `perf_test.go:29` says the arch rules "do not let the panel import storetest"; this is wrong: `storetest` is in the `store` component (`internal/store/**`), so with this exception it is allowed, and the copy of the seeding loop has no reason.
- **Recommendation**: Move the fixture into the `api` component, which the panel tests already use (exception for `integration_test.go`):
  1. Add `storetest.SeedPerfCards(t testing.TB, s *store.Store, n int, seed uint64)` in `internal/store/storetest` with the word list, types and the 8 projects now duplicated in `internal/api/perf_test.go` and `internal/panel/perf_test.go`; export `storetest.PerfQueries`.
  2. Add a test-helper package `internal/api/apitest` with `func NewSeededServer(t testing.TB, cards int) (addr, token string)`: it calls `storetest.New`, `storetest.SeedPerfCards`, and `api.New` with stub `Status`/`Syncer`/`Pauser` (move `itStatus`, `itSyncer`, `itPauser` there).
  3. In `.go-arch-lint.yml`, add `api` to `api.mayDependOn` (same-component pattern as `store`, `redact` and `carder`, with a reason), and remove `store` from `panel.mayDependOn`.
  4. Make `internal/api/perf_test.go` and `internal/panel/perf_test.go` use the helpers. The panel test then imports only `api/apitest` and `config`.
  If a human prefers to keep the current layout, keep `store` but delete the copied loop and use `storetest.New` plus a shared seeder, and fix the comment at line 29.

### [INFO] T040 does not reuse the 007 perf fixture builder

- **Category**: Spec compliance
- **File**: `internal/panel/perf_test.go:45`
- **Problem**: T040 says "reuse the 007 perf fixture builder". The file copies `perfWords`, `perfTypes`, `perfQueries`, `perfPick`, `perfP95` and the seeding loop from `internal/api/perf_test.go`. The two copies can drift, and then SC-001 (007) and SC-002 (009) measure different data.
- **Recommendation**: Do the move from the WARNING above (`storetest.SeedPerfCards`, `storetest.PerfQueries`).

### [INFO] The decision record names the wrong feature for the masking

- **Category**: Spec compliance
- **File**: `docs/design/panel-decision.md:60`
- **Problem**: Item 5 says the text "already masked in the database (feature 007)". Feature 007 only serves the text. The masking happens before the database in the collector (004) and the carder (005); `architecture.md` §State says the same. The spec clarification of 2026-11-08 has the same wording, so the doc copies a small error. Also `docs/prd.md:3` still says `Version: 0.1.1`, while the changelog now ends at 0.1.3.
- **Recommendation**: Write "already masked before it is written to the database (collector 004 and carder 005); the local API (007) serves it as is". Update the PRD header to `Version: 0.1.3 · Updated: 2026-11-09`.

### [INFO] The `/live` scan can be empty and still pass

- **Category**: Test quality
- **File**: `internal/panel/secrets_test.go:257`
- **Problem**: `readLive` keeps what arrives in 400 ms but does not check that anything arrived. If the hub subscribes after the 20 `Emit` calls, or a slow Windows run delays the stream, the `/live` body is empty and the scan proves nothing for "/live message".
- **Recommendation**: In the healthy case, require `event:` in the `/live` body (return the body from `readLive` and check it in `runFlows` when `fb.EventsErr == nil`). Or wait for the first event with a deadline instead of a fixed 400 ms read.

### [INFO] The test does not check that the used code is refused

- **Category**: Test quality
- **File**: `internal/panel/secrets_test.go:182`
- **Problem**: The comment says "the second use is refused", but the loop ignores both answers. The scan only proves that the code text does not leak. SC-004 part 2 ("a used login code gives access in 0 cases") is probably covered in the auth tests; here the claim in the comment is not checked.
- **Recommendation**: Assert status 303 for the first use and a non-303 status (or no new session cookie) for the second use.

### [INFO] The no-JS test posts to fixed paths and does not read the forms on the pages

- **Category**: Test quality
- **File**: `internal/panel/nojs_test.go:86`
- **Problem**: `TestNoJSFormActionsRedirectToFullPages` posts to `/sync`, `/pause`, `/resume`, `/settings` directly. If a template loses `action=` or `method="post"` and keeps only `hx-post`, the page does not work without JavaScript, but the test still passes. Today all forms have `action` and `method` (checked in `sources.html`, `settings.html`, `search.html`, `feed.html`, `summary.html`).
- **Recommendation**: In `TestNoJSPagesAnswerFullHTML`, find every `<form` with a regexp and require `action="/..."` and `method="get|post"`. Find every element with `hx-get`/`hx-post` and require a plain fallback (`href` on `<a>`, or a parent `<form action>`).

### [INFO] The no-JS page list misses some pages of US2–US5

- **Category**: Test quality
- **File**: `internal/panel/nojs_test.go:78`
- **Problem**: The list has no filtered search (`/search?q=sqlite&project=alpha&type=decision`), no filtered feed (`/feed?project=alpha`), no `/settings?saved=1`, and no missing card (`/cards/999999`, which must be a full 404 page, not a fragment).
- **Recommendation**: Add these paths. For the missing card, accept 404 and still call `mustBeFullPage`.

### [INFO] The no-CDN check misses some address forms

- **Category**: Test quality
- **File**: `internal/panel/arch_test.go:113`
- **Problem**: `urlRe` finds `http(s)://` and protocol-relative addresses only in `src`/`href`. It misses `url(//host/x)` and `@import "//host/x"` in CSS, and `action="//host"` or `hx-get="//host"` in templates. `ownOrigins` uses a prefix match, so `http://localhost.evil.example` counts as own (line 116).
- **Recommendation**: Use `https?://[^\s"'<>)]*|(?:src|href|action|hx-[a-z]+)\s*=\s*["']//[^\s"'<>]*|url\(\s*["']?//|@import\s+["']//`. Match own origins as `o` followed by `:`, `/` or end of match.

### [INFO] The dependency check looks only at the host OS build

- **Category**: Test quality
- **File**: `internal/panel/arch_test.go:58`
- **Problem**: `go list -deps` runs for the host `GOOS`. A Windows-only dependency is not checked on Linux CI, and a Linux-only one is not checked on the Windows machine. The real builds use `CGO_ENABLED=0` (NFR-04).
- **Recommendation**: Run the check for `GOOS=windows` and `GOOS=linux` with `CGO_ENABLED=0` in `cmd.Env` (`append(os.Environ(), ...)`), as subtests. `go list` does not need a cross toolchain.

## Notes on the review focus

- **Can the tests fail?** Yes, mostly. `arch_test.go` fails on a forbidden package (direct or transitive) and on any third-party module outside `go-toml/v2` and `x/sys`; it also guards against an empty list (`len(deps) < 10`, `sawPanel`). The URL test guards against an empty embed and a stale exception. The secret test guards against a vacuous run (`len(answers) < 20`, "request" lines in the log, needles of 8+ characters). Weak spots are listed above: the perf test (WARNING), the `/live` part and the real `apiBackend` path of the secret test.
- **Arch allow-list**: correct and stricter than T038 asks ("not in go.mod before this feature"). `go-toml/v2` comes from `internal/config`, `x/sys` from `internal/platform`; the test passes with exactly these two. The forbidden list catches `internal/search`, `internal/api`, `internal/carder` and `internal/collector` through `internal/store`, because each imports it. The standard library check (no dot in the first element) handles `vendor/golang.org/x/...` correctly.
- **Timing on Windows**: the perf test is not flaky here. Local run on Windows 11: seed 6.5 s, `p50=51.8ms p95=55.8ms max=58.8ms` against a 500 ms budget (about 9x margin). It skips with `-short` and in CI without `MEMORTEX_PERF=1`, like `internal/api`. It adds about 13 s to each local `go test ./...`. The secret test uses a fixed 400 ms read, but nothing asserts on it, so it cannot fail from timing (see the INFO about an empty scan).
- **SC-002 scope**: the test measures the panel server round trip (panel → `apiclient` → real API → FTS5 → template), not the browser paint. This is a fair server-side proxy; the browser part stays with the manual run in T042/T043.
- **Logs (FR-082)**: the only log of a request is `withActivity` (`serve.go:309`), which writes `r.Pattern`, not the URL, so query text and codes cannot reach it. The test writes it at Debug, which is more than the real Info level. Good.
- **Docs**: `architecture.md` matches the code: default port 47822 (`config.DefaultPanelPort`), strict CSP (`guard.go:12`), SSE `/live`, htmx 2.0.11 (`VENDOR.md`), `live.js` triggers htmx events on `body`. §State counts ten features correctly. The PRD §5 input and its changelog line match the 2026-11-08 clarification.
- **Run**: `go test ./internal/panel/ -count=1 -run 'NoSecret|NoJS|BrainPanelBuild|WebFiles|VendorNote|PerfSearch'` passes. Tasks T037–T041 are still `[ ]` in `tasks.md`; phase-runner marks them at merge.

## Positives

- The secret test scans status lines, all headers (including `Set-Cookie` and `Location`) and bodies through one `RoundTripper`, so no answer is missed.
- The dependency test needs no git history and explains each allowed module.
- `TestVendorNoteIsNotServed` pins the reason for the only URL exception.
- The perf test runs the real stack, not a fake backend, and logs p50, p95 and max for later comparison.

REVIEW_RESULT: critical=0 warning=3 info=8 report=specs/009-panel/reviews/phase-8-workflow-kit-review.md
