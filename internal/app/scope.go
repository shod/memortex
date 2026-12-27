package app

import (
	"context"
	"crypto/sha256"
	"fmt"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/shod/memortex/internal/bundle"
	"github.com/shod/memortex/internal/carder"
	"github.com/shod/memortex/internal/gitrepo"
	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/pkg/redact"
)

// Scope recompute timing (research R12).
const (
	// scopeFirstDelay is the time from the start to the first recompute.
	scopeFirstDelay = 10 * time.Second
	// scopeInterval is the time between two recomputes when no Wake arrives.
	scopeInterval = 2 * time.Minute
)

// Scope values of scope_repos.scope.
const (
	scopePersonal = "personal"
	scopeTeam     = "team"
)

// redactedMark starts every mask of the redactor. A stored root with it was changed by a secret.
const redactedMark = "[REDACTED:"

// Reason texts of scope_repos.reason (data-model.md, Recompute step 1).
const (
	scopeReasonNoBundle      = "no bundle"
	scopeReasonInvalid       = "allowlist invalid"
	scopeReasonRootMissing   = "root missing"
	scopeReasonRootMasked    = "root masked"
	scopeReasonBundleRepo    = "bundle repository"
	scopeReasonNoOrigin      = "no origin"
	scopeReasonNoMatch       = "no match"
	scopeReasonPatternPrefix = "pattern "
	scopeReasonFolderPrefix  = "folder "
)

// scopeStore is the part of the store that the scope recompute uses.
//
// @created-by T023
// @modified-by T043
// @modified-by T030
// @modified-by T028
type scopeStore interface {
	ListScopeRepos(ctx context.Context) ([]store.ScopeRepo, error)
	ListScopeFolders(ctx context.Context) ([]store.ScopeFolder, error)
	ApplyScope(ctx context.Context, in store.ScopeInput, opts ...store.ScopeOption) (store.ScopeResult, error)
	PurgePersonal(ctx context.Context) (store.PurgeResult, error)
}

// scopeRunner recomputes the scope of repositories and of everything that
// depends on them. It is a Runner with the same structure as qualityRunner: the
// loop runs each recompute itself, so only one runs at a time, and a Wake during
// a recompute stays pending and gives one more recompute after it.
//
// @created-by T023
// @spec FR-012
// @spec FR-019
// @spec FR-021
type scopeRunner struct {
	clock   carder.Clock
	st      scopeStore
	bundle  string            // bundle.path from the config; "" = no bundle
	folders map[string]string // bundle.folders from the config
	log     *slog.Logger

	// teamOnly is true in team-only mode (instance.mode). In that mode a recompute with an
	// invalid or missing allowlist writes no scope, and one with a valid allowlist purges every
	// personal row (FR-024, FR-025).
	//
	// @created-by T026
	// @modified-by T030
	// @spec FR-024
	// @spec FR-025
	teamOnly bool

	// gateMu guards gateSnap. The collectors read it from their own goroutines through the
	// scope gate; recompute writes it.
	gateMu sync.RWMutex
	// gateSnap is the bundle snapshot of the last cycle when that cycle found the allowlist valid.
	// It is the zero Snapshot (state none) after a cycle with a missing or invalid allowlist, so
	// the gate defers (fail closed, FR-020, FR-025).
	//
	// @created-by T030
	gateSnap bundle.Snapshot

	// hook is the scope hook of the modules (nil = no module has one). recompute passes it to
	// ApplyScope, so it runs inside the scope transaction.
	//
	// @created-by T028
	// @spec FR-026b
	hook store.ScopeHook

	// modules are the names of the modules in the build. recompute passes them to ApplyScope, so
	// the module rows of any other module become personal (fail closed). nil = no module.
	//
	// @created-by T068
	// @spec FR-026b
	modules []string

	// load parses the bundle. It is bundle.Load; a test replaces it to count the calls.
	load func(path string, folders map[string]string) bundle.Snapshot

	// cached is the snapshot of the last cycle that parsed the files of cachedPrint and found
	// the bundle ok. It is used only while both files still match cachedPrint exactly
	// (research R12). Only recompute touches it (one cycle at a time, no lock).
	cached      bundle.Snapshot
	cachedPrint []bundleFilePrint

	// loggedProblems is the key of the problem set that was logged last, "" when the last
	// cycle had no problems. Only recompute touches it, and recompute runs only inside Run
	// (one at a time), so it needs no lock.
	loggedProblems string

	wake chan struct{} // buffered (1): wakes merge and never block
	wg   sync.WaitGroup
}

// newScopeRunner returns a Runner that recomputes on the triggers above.
//
// @created-by T023
func newScopeRunner(clock carder.Clock, st scopeStore, bundlePath string, folders map[string]string, log *slog.Logger) *scopeRunner {
	r := &scopeRunner{
		clock: clock, st: st, bundle: bundlePath, folders: folders, log: log,
		load: bundle.Load,
		wake: make(chan struct{}, 1),
	}
	// Add here, not in Run: Wait must see a Runner that is about to start.
	r.wg.Add(1)
	return r
}

// Run recomputes 10 seconds after the start, then every 2 minutes and on each
// Wake. A failed recompute never stops the loop. Run returns nil when ctx ends.
//
// A Wake keeps the pending timer: only a fired timer gets a new one. Each
// clock.After holds a goroutine until it fires, so a new timer per Wake would
// keep one goroutine alive for 2 minutes for every Wake.
//
// @created-by T023
// @modified-by review-phase-3
// @spec FR-019
func (r *scopeRunner) Run(ctx context.Context) error {
	defer r.wg.Done()

	timer := r.clock.After(scopeFirstDelay)
	for {
		fired := false
		select {
		case <-ctx.Done():
			return nil
		case <-r.wake:
		case <-timer:
			fired = true
		}
		if ctx.Err() != nil {
			return nil
		}
		r.recompute(ctx)
		if fired {
			timer = r.clock.After(scopeInterval)
		}
	}
}

// Wake asks for a recompute before the timer. It is safe from any goroutine and
// never blocks: while a Wake is pending, a new one merges with it.
//
// @created-by T023
func (r *scopeRunner) Wake() {
	select {
	case r.wake <- struct{}{}:
	default:
	}
}

// Wait blocks until Run has returned or the timeout passes. It reports true
// when Run ended (or never started).
//
// @created-by T023
func (r *scopeRunner) Wait(timeout time.Duration) bool {
	done := make(chan struct{})
	go func() {
		r.wg.Wait()
		close(done)
	}()
	t := time.NewTimer(timeout)
	defer t.Stop()
	select {
	case <-done:
		return true
	case <-t.C:
		return false
	}
}

// recompute runs one cycle. It passes a target for every known repository, so
// no row keeps an old team scope (fail closed). Logs hold error classes and
// redacted fields only.
//
// @created-by T023
// @spec FR-012
// @spec FR-021
func (r *scopeRunner) recompute(ctx context.Context) {
	repos, err := r.st.ListScopeRepos(ctx)
	if err != nil {
		if ctx.Err() == nil {
			r.log.Warn("scope.failed", "error_class", "store_read")
		}
		return
	}
	folders, err := r.st.ListScopeFolders(ctx)
	if err != nil {
		if ctx.Err() == nil {
			r.log.Warn("scope.failed", "error_class", "store_read")
		}
		return
	}
	snap := r.snapshot()
	r.setGateSnapshot(snap)
	in, changes := computeScope(snap, r.bundle, repos, folders)
	if r.teamOnly && snap.State != bundle.StateOK {
		// Team-only mode with a missing or invalid allowlist writes no scope (FR-025): the state
		// row and the problems are still stored, the repositories and folders keep their scope.
		in.Repos, in.Folders, changes = nil, nil, nil
	}
	opts := []store.ScopeOption{store.WithScopeModules(r.modules)}
	if r.hook != nil {
		opts = append(opts, store.WithScopeHook(r.hook))
	}
	if _, err := r.st.ApplyScope(ctx, in, opts...); err != nil {
		if ctx.Err() == nil {
			r.log.Warn("scope.failed", "error_class", "store_write")
		}
		return
	}
	r.logBundleProblems(in.Problems)
	for _, c := range changes {
		r.log.Info("scope changed", "source_kind", c.kind, "source", c.source,
			"from", c.from, "to", c.to, "reason", c.reason)
	}
	if r.teamOnly && snap.State == bundle.StateOK {
		r.purgePersonal(ctx)
	}
}

// setGateSnapshot stores the snapshot for the scope gate: only a valid allowlist is kept.
//
// @created-by T030
// @spec FR-020
func (r *scopeRunner) setGateSnapshot(snap bundle.Snapshot) {
	r.gateMu.Lock()
	defer r.gateMu.Unlock()
	if snap.State == bundle.StateOK {
		r.gateSnap = snap
		return
	}
	r.gateSnap = bundle.Snapshot{}
}

// gateSnapshot returns the last valid snapshot for the scope gate, or a snapshot with state none.
// It is safe from any goroutine.
//
// @created-by T030
// @spec FR-020
func (r *scopeRunner) gateSnapshot() bundle.Snapshot {
	r.gateMu.RLock()
	defer r.gateMu.RUnlock()
	return r.gateSnap
}

// purgePersonal deletes every personal row after a recompute with a valid allowlist in team-only
// mode (FR-024). Each purged source gets one log record with a fixed message; the source key is
// redacted and the message holds no collected text.
//
// @created-by T030
// @spec FR-024
func (r *scopeRunner) purgePersonal(ctx context.Context) {
	res, err := r.st.PurgePersonal(ctx)
	if err != nil {
		if ctx.Err() == nil {
			r.log.Warn("scope.failed", "error_class", "store_purge")
		}
		return
	}
	for _, src := range res.Sources {
		r.log.Info("scope purge: personal source deleted", "source_kind", src.Kind,
			"source", redact.Default().Redact(src.Key).Text,
			"reason", redact.Default().Redact(src.Reason).Text,
			"items", src.Items, "cards", src.Cards)
	}
}

// snapshot returns the bundle snapshot of this cycle. It skips the parse only
// when the size, the modification time and the content hash of bundle.yaml and
// sources.yaml equal those of the cached ok snapshot (research R12). Any other
// case (no cache, a missing file, a read error, any change) calls the parser.
// An invalid bundle is never cached, so it is parsed again every cycle.
// The folder mapping is fixed by the local config until a restart, and the parser
// does not look at the folders on disk, so it is not part of the fingerprint.
//
// @created-by T034
// @modified-by review-phase-6
// @spec FR-019
func (r *scopeRunner) snapshot() bundle.Snapshot {
	if r.bundle == "" {
		return r.load(r.bundle, r.folders)
	}
	prints, ok := fingerprintBundle(r.bundle)
	if ok && r.cachedPrint != nil && slices.Equal(prints, r.cachedPrint) {
		return r.cached
	}
	snap := r.load(r.bundle, r.folders)
	r.cached, r.cachedPrint = bundle.Snapshot{}, nil
	// The fingerprint and the parse read the files at two times. Cache only when
	// the files did not change between them, or the cache could pair the snapshot
	// of one version with the fingerprint of another (fail closed).
	after, okAfter := fingerprintBundle(r.bundle)
	if ok && okAfter && slices.Equal(prints, after) && snap.State == bundle.StateOK {
		r.cached, r.cachedPrint = snap, prints
	}
	return snap
}

// bundleFileNames are the files that internal/bundle reads.
var bundleFileNames = []string{"bundle.yaml", "sources.yaml"}

// bundleFilePrint identifies the state of one bundle file.
//
// @created-by T034
type bundleFilePrint struct {
	size  int64
	mtime int64 // UnixNano
	hash  [sha256.Size]byte
}

// fingerprintBundle reads both bundle files through an os.Root, as the parser
// does, so a link out of the folder is not followed. It reports false when any
// file cannot be read: the caller then parses and fails closed.
//
// @created-by T034
func fingerprintBundle(path string) ([]bundleFilePrint, bool) {
	root, err := filepath.Abs(path)
	if err != nil {
		root = path
	}
	dir, err := os.OpenRoot(filepath.Clean(root))
	if err != nil {
		return nil, false
	}
	defer func() { _ = dir.Close() }()
	prints := make([]bundleFilePrint, 0, len(bundleFileNames))
	for _, name := range bundleFileNames {
		info, err := dir.Stat(name)
		if err != nil || !info.Mode().IsRegular() {
			return nil, false
		}
		data, err := dir.ReadFile(name)
		if err != nil {
			return nil, false
		}
		prints = append(prints, bundleFilePrint{size: int64(len(data)), mtime: info.ModTime().UnixNano(), hash: sha256.Sum256(data)})
	}
	return prints, true
}

// logBundleProblems writes one warning per problem (of every bundle state, warnings of a valid bundle too) when the problem set differs from the
// one logged last. The same set in later cycles logs nothing. A cycle without problems
// resets the memory, so a user who fixes and re-breaks the bundle sees the warning again.
// The problems are already redacted by computeScope.
//
// @created-by T030
// @spec FR-017
func (r *scopeRunner) logBundleProblems(problems []store.ScopeProblem) {
	if len(problems) == 0 {
		r.loggedProblems = ""
		return
	}
	var key strings.Builder
	for _, p := range problems {
		fmt.Fprintf(&key, "%q:%d:%d:%q;", p.File, p.Line, p.Column, p.Message)
	}
	if key.String() == r.loggedProblems {
		return
	}
	r.loggedProblems = key.String()
	for _, p := range problems {
		r.log.Warn("bundle error", "file", p.File, "line", p.Line, "column", p.Column, "error", p.Message)
	}
}

// scopeChange is one repository or folder whose scope changes in a recompute.
type scopeChange struct {
	kind                     string // repo | folder
	source, from, to, reason string
}

// computeScope builds the ScopeInput for the snapshot and returns the scope
// changes to log. It reads the origin of each repository from disk. Every field
// that reaches the store or a log is redacted.
//
// @created-by T023
// @spec FR-012
//
// @modified-by T040
// @modified-by T043
// @spec FR-026
func computeScope(snap bundle.Snapshot, bundlePath string, repos []store.ScopeRepo, folders []store.ScopeFolder) (store.ScopeInput, []scopeChange) {
	in := store.ScopeInput{
		BundleState: string(snap.State),
		BundlePath:  redact.Secrets().Redact(bundlePath).Text,
		// The id is limited by internal/bundle to [a-z0-9-]; the redactor is a second guard.
		BundleID: redact.Secrets().Redact(snap.ID).Text,
	}
	for _, p := range snap.Problems {
		in.Problems = append(in.Problems, store.ScopeProblem{
			File: redact.Default().Redact(p.File).Text, Line: p.Line, Column: p.Column,
			Message: redact.Default().Redact(p.Message).Text,
		})
	}
	if len(snap.Problems) > 0 {
		in.Message = redact.Default().Redact(snap.Problems[0].String()).Text
	}

	bundleRoot := ""
	if snap.State == bundle.StateOK {
		if root, ok := gitrepo.FindRoot(snap.Root); ok {
			bundleRoot = root
		}
	}

	var changes []scopeChange
	for _, repo := range repos {
		origin, scope, reason := repoTarget(snap, bundleRoot, repo)
		in.Repos = append(in.Repos, store.ScopeTarget{ID: repo.ID, Origin: origin, Scope: scope, Reason: reason})
		if scope == repo.Scope {
			continue
		}
		source := origin
		if source == "" {
			source = repo.RootPath
		}
		changes = append(changes, scopeChange{
			kind: "repo", source: source, from: repo.Scope, to: scope,
			reason: redact.Default().Redact(reason).Text,
		})
	}
	for _, f := range folders {
		scope, reason := folderScopeTarget(snap, f)
		in.Folders = append(in.Folders, store.ScopeTarget{ID: f.ID, Scope: scope, Reason: reason})
		if scope == f.Scope {
			continue
		}
		changes = append(changes, scopeChange{
			kind: "folder", source: redact.Default().Redact(f.RootPath).Text, from: f.Scope, to: scope,
			reason: redact.Default().Redact(reason).Text,
		})
	}
	return in, changes
}

// folderScopeTarget returns the target scope and the reason of one markdown source folder
// (research R14). A folder is team when its root is, or is inside, the mapped path of an
// allowlisted folder name. A missing or invalid bundle gives personal (fail closed).
//
// @created-by T043
// @spec FR-026
func folderScopeTarget(snap bundle.Snapshot, f store.ScopeFolder) (scope, reason string) {
	switch snap.State {
	case bundle.StateOK:
	case bundle.StateInvalid:
		return scopePersonal, scopeReasonInvalid
	default:
		return scopePersonal, scopeReasonNoBundle
	}
	// A secret in the stored root changed it: it can no longer be compared (fail closed).
	if strings.Contains(f.RootPath, redactedMark) {
		return scopePersonal, scopeReasonRootMasked
	}
	// Sorted names keep the reason stable when two mapped paths contain the root.
	for _, name := range slices.Sorted(maps.Keys(snap.Folders)) {
		if snap.Folders[name] != "" && insidePath(f.RootPath, snap.Folders[name]) {
			return scopeTeam, scopeReasonFolderPrefix + name
		}
	}
	return scopePersonal, scopeReasonNoMatch
}

// insidePath reports whether p is root or a path under it. It walks up the parents of p and
// compares each with root by sameRoot, so a sibling with the same name prefix is not inside.
//
// @created-by T043
func insidePath(p, root string) bool {
	for d := filepath.Clean(p); ; {
		if sameRoot(d, root) {
			return true
		}
		parent := filepath.Dir(d)
		if parent == d {
			return false
		}
		d = parent
	}
}

// repoTarget returns the redacted origin read now, the target scope and the
// reason of one repository (data-model.md, Recompute step 1).
func repoTarget(snap bundle.Snapshot, bundleRoot string, repo store.ScopeRepo) (origin, scope, reason string) {
	switch snap.State {
	case bundle.StateOK:
	case bundle.StateInvalid:
		return "", scopePersonal, scopeReasonInvalid
	default:
		return "", scopePersonal, scopeReasonNoBundle
	}
	if strings.Contains(repo.RootPath, redactedMark) {
		return "", scopePersonal, scopeReasonRootMasked
	}
	if info, err := os.Stat(repo.RootPath); err != nil || !info.IsDir() {
		return "", scopePersonal, scopeReasonRootMissing
	}
	normalized := readOrigin(repo.RootPath)
	origin = redact.Secrets().Redact(normalized).Text
	if bundleRoot != "" && sameRoot(bundleRoot, repo.RootPath) {
		return origin, scopeTeam, scopeReasonBundleRepo
	}
	if normalized == "" {
		return "", scopePersonal, scopeReasonNoOrigin
	}
	if pattern, ok := snap.Match(normalized); ok {
		return origin, scopeTeam, scopeReasonPatternPrefix + pattern
	}
	return origin, scopePersonal, scopeReasonNoMatch
}

// readOrigin returns the normalized origin of the repository, or "" when there
// is none or the config cannot be read (fail closed).
func readOrigin(root string) string {
	raw, ok, err := gitrepo.Origin(root)
	if err != nil || !ok {
		return ""
	}
	n, ok := gitrepo.NormalizeOrigin(raw)
	if !ok {
		return ""
	}
	return n
}

// sameRoot compares two repository roots. Rule: both paths are cleaned, and on
// Windows the comparison ignores case.
func sameRoot(a, b string) bool {
	a, b = filepath.Clean(a), filepath.Clean(b)
	if runtime.GOOS == "windows" {
		return strings.EqualFold(a, b)
	}
	return a == b
}
