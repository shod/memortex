// Package claudecode collects Claude Code session history.
//
// The collector watches the Claude Code project directories, reads new
// lines from the session JSONL files, turns them into text segments and
// passes the segments on for card building. It remembers its read position
// per file, so a restart does not read the same lines twice.
//
// The package never logs collected text. Logs and errors carry only file
// paths, counters and offsets. Collected text goes through pkg/redact
// before it leaves the package.
//
// The public API is in specs/004-claude-code-collector/contracts/collector-api.md.
// The collector rules are in docs/design/spec-collector-claude-code.md.
package claudecode
