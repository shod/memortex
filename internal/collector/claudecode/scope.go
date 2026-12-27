package claudecode

import (
	"path/filepath"

	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/pkg/redact"
)

// RepoProbe tells which git repository a folder or a file belongs to. The collector knows only
// this small interface; internal/app wires the real implementation (feature 030, plan.md).
// A nil probe means "no facts": every item stays personal.
//
// @created-by T015
// @spec FR-001
type RepoProbe interface {
	// Root returns the repository root that holds path and the normalized origin remote of that
	// repository (empty when it has none). ok is false when path is outside any repository.
	// Both values are raw: the collector redacts them before they reach the store.
	Root(path string) (root, origin string, ok bool)
}

// pathInputKeys maps a tool name to the input key that holds a file or folder path (research R7).
// Bash and every other tool are not parsed.
var pathInputKeys = map[string]string{
	"Read": "file_path", "Edit": "file_path", "Write": "file_path", "MultiEdit": "file_path",
	"NotebookEdit": "notebook_path", "Grep": "path", "Glob": "path",
}

// scopeFacts holds the repository facts of one pass. Roots and origins are redacted.
//
// @created-by T019
// @spec FR-001
type scopeFacts struct {
	repoRoot, origin string
	touched          []store.TouchedRepo
	outside          bool
}

// collectScopeFacts resolves the repository of the first-event raw cwd, of every other cwd of
// the pass and of the paths that the tool inputs of the events touch. Another cwd inside a
// repository joins the touched roots; one outside any repository sets the outside flag. Raw paths only go to the probe: they are never stored or
// logged. A nil probe gives no facts.
//
// @created-by T019
// @modified-by review-phase-3
// @spec FR-001
func collectScopeFacts(probe RepoProbe, events []Event) scopeFacts {
	var f scopeFacts
	if probe == nil {
		return f
	}
	rawCwd := ""
	for _, ev := range events {
		if ev.Cwd != "" {
			rawCwd = ev.Cwd
			break
		}
	}
	if rawCwd != "" {
		if root, origin, ok := probe.Root(rawCwd); ok {
			f.repoRoot, f.origin = redactKey(root), redactKey(origin)
		}
	}
	seen := map[string]bool{}
	// Every other working folder of the pass is a fact too: a session that moves from one
	// folder to another must not lose the first one (fail closed).
	cwds := map[string]bool{rawCwd: true}
	for _, ev := range events {
		if ev.Cwd == "" || cwds[ev.Cwd] {
			continue
		}
		cwds[ev.Cwd] = true
		root, origin, ok := probe.Root(ev.Cwd)
		if !ok {
			f.outside = true
			continue
		}
		red := redactKey(root)
		if red != f.repoRoot && !seen[red] {
			seen[red] = true
			f.touched = append(f.touched, store.TouchedRepo{Root: red, Origin: redactKey(origin)})
		}
	}
	for _, ev := range events {
		base := ev.Cwd
		if base == "" {
			base = rawCwd
		}
		for _, b := range ev.Blocks {
			key, ok := pathInputKeys[b.ToolName]
			if b.Kind != "tool_use" || !ok {
				continue
			}
			p := inputString(b.ToolInput, key)
			if p == "" {
				continue
			}
			if !filepath.IsAbs(p) {
				if base == "" {
					// The location is unknown: fail closed, so the session cannot become team.
					f.outside = true
					continue
				}
				p = filepath.Join(base, p)
			}
			root, origin, ok := probe.Root(p)
			if !ok {
				f.outside = true
				continue
			}
			red := redactKey(root)
			if !seen[red] {
				seen[red] = true
				f.touched = append(f.touched, store.TouchedRepo{Root: red, Origin: redactKey(origin)})
			}
		}
	}
	return f
}

// redactKey masks secrets in a repository root or an origin. It skips the high_entropy rule: the
// value must stay usable as a key.
//
// @created-by T019
// @spec FR-001
func redactKey(origin string) string {
	if origin == "" {
		return ""
	}
	return redact.Secrets().Redact(origin).Text
}
