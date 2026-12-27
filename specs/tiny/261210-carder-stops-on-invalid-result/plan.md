# Plan: Keep the carder running after an invalid batch result

**Spec**: [spec.md](spec.md) · **Tasks**: [tasks.md](tasks.md)

## Technical Context

- **Stack**: Go 1.x, SQLite (modernc), daemon in `internal/app`, carder in `internal/carder`
- **Tests**: `go test`, fake providers and `storetest` helpers in the same packages
- **Constraints**: AGENTS.md — no real LLM in tests, no collected text in logs or state, pass `ctx` down

## Approach

Fix the cause (a blank skip reason passes validation) and make the carder robust: an invalid
result of one batch is a failed attempt with backoff, not a fatal error. When the carder still
ends with an error, `safeCarder` writes `stopped` with a reason, so `status` tells the truth.

## Files

| File | Change |
|------|--------|
| `internal/carder/validate.go` | default reason `no_reason` for a blank skip reason |
| `internal/carder/batch.go` | `ErrInvalidCard` → `handleFailure` |
| `internal/app/carder.go` | `safeCarder` writes state `stopped` on a run error |
