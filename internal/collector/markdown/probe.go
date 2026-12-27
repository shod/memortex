package markdown

// RepoProbe finds the git repository of a path. The daemon gives the collector
// an implementation that wraps the gitrepo package, so this package does not
// import it.
//
// @created-by T015
type RepoProbe interface {
	// Root returns the repository root that holds path and the normalized origin
	// remote of that repository (empty when it has none). ok is false when path
	// is outside any repository. Both values are raw: the collector redacts
	// them before they reach the store.
	Root(path string) (root, origin string, ok bool)
}
