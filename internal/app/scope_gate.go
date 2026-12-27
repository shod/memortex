package app

import (
	"strings"

	"github.com/shod/memortex/internal/bundle"
	"github.com/shod/memortex/internal/collector/claudecode"
	"github.com/shod/memortex/internal/collector/markdown"
	"github.com/shod/memortex/internal/gitrepo"
	"github.com/shod/memortex/internal/store"
)

// gateDecision is the result of the scope gate (research R6).
//
// @created-by T023
type gateDecision int

const (
	// gateDefer: there is no valid allowlist yet. The collector keeps its read position
	// and stores nothing.
	gateDefer gateDecision = iota
	// gateAdmit: the source is team by the valid allowlist. The collector stores the item
	// with the returned scope and rule.
	gateAdmit
	// gateSkip: the allowlist is valid and the source is personal. The collector advances
	// its read position and stores nothing.
	gateSkip
)

// gateFacts holds the repository facts of one collector pass. The collector fills it from its
// RepoProbe; the shape is the same for the Claude Code and the markdown collectors, so they
// can share one small interface that internal/app implements (no new arch-lint edge).
//
// @created-by T023
// @spec FR-020
type gateFacts struct {
	// RepoRoot and Origin describe the repository of the first cwd. Both are empty when the
	// cwd is outside any repository.
	RepoRoot, Origin string
	// Touched lists the other repositories that the pass touched (cwds and tool paths).
	Touched []store.TouchedRepo
	// Outside is true when a cwd of the pass is outside any repository.
	Outside bool
	// FolderRoot is the root of the markdown source folder. The Claude Code collector leaves
	// it empty. The gate uses it only when the file is outside any repository.
	FolderRoot string
}

// scopeGate decides before storage whether an item may enter a team-only database.
//
// @created-by T023
// @spec FR-020
type scopeGate struct {
	// snapshot returns the last valid bundle snapshot of the scope runner.
	snapshot func() bundle.Snapshot
}

// newScopeGate returns a gate that reads the allowlist from snapshot. The daemon passes the
// gateSnapshot method of the scope runner.
//
// @created-by T023
func newScopeGate(snapshot func() bundle.Snapshot) *scopeGate {
	return &scopeGate{snapshot: snapshot}
}

// Decide returns the decision, the scope to store and the rule that explains it.
//
// The gate admits only when the allowlist is valid and every repository of the pass is team:
// the first repository and each touched repository. A cwd outside a repository, a repository
// without origin and a masked root are personal (fail closed). A missing or invalid allowlist
// defers.
//
// @created-by T023
// @modified-by T030
// @spec FR-020
func (g *scopeGate) Decide(facts gateFacts) (gateDecision, string, string) {
	snap := g.snapshot()
	if snap.State != bundle.StateOK {
		return gateDefer, "", ""
	}
	if facts.Outside || facts.RepoRoot == "" {
		// A markdown file outside any repository is team only when its source folder is mapped
		// by the allowlist. The recompute uses the same matcher for folder rows (research R6).
		if facts.FolderRoot != "" {
			scope, reason := folderScopeTarget(snap, store.ScopeFolder{RootPath: facts.FolderRoot})
			if scope == scopeTeam {
				return gateAdmit, scopeTeam, reason
			}
		}
		return gateSkip, "", ""
	}
	bundleRoot := ""
	if root, ok := gitrepo.FindRoot(snap.Root); ok {
		bundleRoot = root
	}
	rule, ok := gateRepoRule(snap, bundleRoot, facts.RepoRoot, facts.Origin)
	if !ok {
		return gateSkip, "", ""
	}
	for _, t := range facts.Touched {
		if _, ok := gateRepoRule(snap, bundleRoot, t.Root, t.Origin); !ok {
			return gateSkip, "", ""
		}
	}
	return gateAdmit, scopeTeam, rule
}

// gateRepoRule returns the rule that makes one repository team, or false when it is personal.
// The order is the one of repoTarget: the bundle repository first, then the patterns.
//
// @created-by T030
// @spec FR-020
func gateRepoRule(snap bundle.Snapshot, bundleRoot, root, origin string) (string, bool) {
	if root == "" || strings.Contains(root, redactedMark) {
		return "", false
	}
	if bundleRoot != "" && sameRoot(bundleRoot, root) {
		return scopeReasonBundleRepo, true
	}
	if pattern, ok := snap.Match(origin); ok {
		return scopeReasonPatternPrefix + pattern, true
	}
	return "", false
}

// claudeCode returns the gate in the form that the Claude Code collector needs. The adapter
// lives here so the collector does not import this package.
//
// @created-by T030
// @spec FR-020
func (g *scopeGate) claudeCode() claudecode.ScopeGate { return claudeCodeGate{g} }

// markdown returns the gate in the form that the markdown collector needs.
//
// @created-by T030
// @spec FR-020
func (g *scopeGate) markdown() markdown.ScopeGate { return markdownGate{g} }

// claudeCodeGate adapts scopeGate to claudecode.ScopeGate.
//
// @created-by T030
type claudeCodeGate struct{ g *scopeGate }

// Decide maps the facts and the decision of the Claude Code collector to the app gate.
//
// @created-by T030
func (a claudeCodeGate) Decide(f claudecode.GateFacts) (claudecode.GateDecision, string, string) {
	dec, scope, rule := a.g.Decide(gateFacts{RepoRoot: f.RepoRoot, Origin: f.Origin, Touched: f.Touched, Outside: f.Outside})
	switch dec {
	case gateAdmit:
		return claudecode.GateAdmit, scope, rule
	case gateSkip:
		return claudecode.GateSkip, "", ""
	default:
		return claudecode.GateDefer, "", ""
	}
}

// markdownGate adapts scopeGate to markdown.ScopeGate.
//
// @created-by T030
type markdownGate struct{ g *scopeGate }

// Decide maps the facts and the decision of the markdown collector to the app gate.
//
// @created-by T030
func (a markdownGate) Decide(f markdown.GateFacts) (markdown.GateDecision, string, string) {
	dec, scope, rule := a.g.Decide(gateFacts{
		RepoRoot: f.RepoRoot, Origin: f.Origin, Touched: f.Touched, Outside: f.Outside, FolderRoot: f.FolderRoot,
	})
	switch dec {
	case gateAdmit:
		return markdown.GateAdmit, scope, rule
	case gateSkip:
		return markdown.GateSkip, "", ""
	default:
		return markdown.GateDefer, "", ""
	}
}
