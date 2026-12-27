package markdown

import "github.com/shod/memortex/internal/store"

// GateDecision is the answer of a ScopeGate (feature 034, research R6).
//
// @created-by T024
// @spec FR-020
type GateDecision int

const (
	// GateDefer means: there is no valid allowlist yet. The collector keeps its read position and
	// stores nothing. It tries again on the next pass.
	GateDefer GateDecision = iota
	// GateAdmit means: the source is team. The collector stores the item with the returned scope.
	GateAdmit
	// GateSkip means: the source is personal. The collector advances its read position and stores
	// nothing; an item stored by an earlier pass is dropped.
	GateSkip
)

// GateFacts holds the repository facts of one pass. The values are redacted.
//
// @created-by T024
// @spec FR-020
type GateFacts struct {
	// RepoRoot and Origin describe the repository of the first folder (empty when outside).
	RepoRoot, Origin string
	// Touched lists the other repositories that the pass touched.
	Touched []store.TouchedRepo
	// Outside is true when a folder of the pass is outside any repository.
	Outside bool
	// FolderRoot is the root of the markdown source folder. The gate uses it for a file that
	// is outside any repository.
	FolderRoot string
}

// ScopeGate decides before storage whether an item may enter a team-only database. The
// collector knows only this small interface; internal/app wires the real gate (T030).
// A nil gate keeps the normal mode of feature 030.
//
// @created-by T024
// @spec FR-020
type ScopeGate interface {
	// Decide returns the decision, the scope to store and the rule that explains it.
	Decide(facts GateFacts) (decision GateDecision, scope, rule string)
}
