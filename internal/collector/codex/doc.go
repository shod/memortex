// Package codex collects Codex session history.
//
// The collector reads the Codex `rollout-*.jsonl` session files and feeds
// them to the shared engine of internal/collector/claudecode through a
// dialect. The dialect describes the Codex line format. The engine does the
// watching, the offset tracking and the segment building.
//
// The package never logs collected text. Logs and errors carry only file
// paths, counters and offsets. Collected text goes through pkg/redact
// before it leaves the package.
//
// The Codex file format is in specs/013-more-agent-collectors/contracts/codex-format.md.
// The public API is in specs/013-more-agent-collectors/contracts/collector-api.md.
package codex
