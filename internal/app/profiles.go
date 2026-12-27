package app

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io/fs"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/shod/memortex/internal/bundle"
	"github.com/shod/memortex/internal/carder"
	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/pkg/redact"
)

// profileState is one loaded catalog with the carder profile of each id, built once per load.
//
// @created-by T021
type profileState struct {
	catalog  *bundle.Catalog
	profiles map[string]carder.Profile // by profile id; only active profiles
}

// profileFilePrint identifies the state of one bundle YAML file.
//
// @created-by T021
type profileFilePrint struct {
	path  string // slash path inside the bundle folder
	size  int64
	mtime int64 // UnixNano
	hash  [sha256.Size]byte
}

// profileRunner keeps the profile catalog of the settings bundle current and
// gives the carder the profile of each batch. It is a Runner with the same
// cadence as scopeRunner: a first load after scopeFirstDelay, then one every
// scopeInterval and on each Wake (research R9). The daemon builds it with
// startBundleProfiles, which loads the catalog once before the carder starts.
//
// @created-by T018
// @modified-by T021
// @modified-by T023
// @modified-by REVIEW-FIX-032
// @spec FR-010
// @spec FR-030
type profileRunner struct {
	clock carder.Clock
	root  string // bundle.path from the config; "" = no bundle
	log   *slog.Logger

	// load parses the bundle folder. It is bundle.LoadCatalog with the reserved card types; a
	// test replaces it to count the calls.
	load func(root string) *bundle.Catalog

	// reserved lists the derived card types that the enabled modules register. A custom card
	// type with one of these ids is refused (T062).
	reserved []string

	// st is the writer store that gets the profile rows and the state row after each parse
	// (T023); nil means the runner does not persist (a test without a store).
	st *store.Store

	// state is the catalog of the last load; nil until the first load. Profile reads it
	// without a lock.
	state atomic.Pointer[profileState]

	// lastPrint is the fingerprint of the files that the last load parsed, nil when the
	// next cycle must parse. loggedProblems is the key of the problem set logged last.
	// Only reload touches both, and it runs only inside Run (no lock).
	lastPrint      []profileFilePrint
	loggedProblems string

	wake chan struct{} // buffered (1): wakes merge and never block
	wg   sync.WaitGroup
}

// newProfileRunner returns a Runner for the bundle folder at root. An empty
// root means no bundle: every batch gets the default profile.
//
// @created-by T018
func newProfileRunner(clock carder.Clock, root string, log *slog.Logger) *profileRunner {
	r := &profileRunner{
		clock: clock, root: root, log: log,
		wake: make(chan struct{}, 1),
	}
	r.load = func(path string) *bundle.Catalog { return bundle.LoadCatalog(path, r.reserved...) }
	// Add here, not in Run: Wait must see a Runner that is about to start.
	r.wg.Add(1)
	return r
}

// startBundleProfiles returns the profile Runner of the bundle folder at root with the store st,
// and loads the catalog once before it returns. The daemon calls it before the carder starts, so
// a markdown segment that the carder claims at once gets its bundle profile, not the default one
// that the first drift pass would re-queue. Run then continues with its normal cadence; its first
// cycle skips the parse when no file changed.
//
// The load runs before Run, in the goroutine that later starts Run, so it does not race with it.
//
// @created-by REVIEW-FIX-032
// @modified-by T062
// @spec FR-010
// @spec FR-027
func startBundleProfiles(ctx context.Context, clock carder.Clock, root string, st *store.Store, log *slog.Logger, reserved []string) *profileRunner {
	r := newProfileRunner(clock, root, log)
	r.reserved = reserved
	r.st = st
	r.reload(ctx)
	return r
}

// Run reloads the catalog after scopeFirstDelay, then every scopeInterval and on
// each Wake. A Wake keeps the pending timer (see scopeRunner.Run). Run returns nil
// when ctx ends.
//
// @created-by T018
// @modified-by T021
// @spec FR-030
func (r *profileRunner) Run(ctx context.Context) error {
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
		r.reload(ctx)
		if fired {
			timer = r.clock.After(scopeInterval)
		}
	}
}

// Wake asks for a reload before the timer. It is safe from any goroutine and
// never blocks.
//
// @created-by T018
// @spec FR-030
func (r *profileRunner) Wake() {
	select {
	case r.wake <- struct{}{}:
	default:
	}
}

// Wait blocks until Run has returned or the timeout passes. It reports true
// when Run ended (or never started).
//
// @created-by T018
func (r *profileRunner) Wait(timeout time.Duration) bool {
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

// reload runs one cycle. It skips the parse when the fingerprint of the bundle
// YAML files (except sources.yaml) equals that of the last parse. When the store
// write fails, it does not keep the fingerprint, so the next cycle parses and
// writes again.
//
// @created-by T021
// @modified-by T023
// @modified-by REVIEW-FIX-032
// @spec FR-030
func (r *profileRunner) reload(ctx context.Context) {
	if r.root == "" {
		return
	}
	prints, ok := fingerprintProfiles(r.root)
	if ok && r.lastPrint != nil && r.state.Load() != nil && slices.Equal(prints, r.lastPrint) {
		return
	}
	cat := r.load(r.root)
	if cat == nil {
		return
	}
	r.state.Store(buildProfileState(cat))
	r.logProfileProblems(cat.Problems)
	persistErr := r.persist(ctx, cat)
	r.requeueSegments(ctx, cat)

	// The fingerprint and the parse read the files at two times. Remember the
	// fingerprint only when the files did not change between them, and only when
	// the store has the result: after a failed write the next cycle must retry.
	r.lastPrint = nil
	if persistErr != nil {
		return
	}
	if after, okAfter := fingerprintProfiles(r.root); ok && okAfter && slices.Equal(prints, after) {
		r.lastPrint = prints
	}
}

// persist writes the profile rows and the state row of a parsed catalog to the store, so status
// can read them. The problem text is redacted before it is stored. A write error is logged and
// returned, and never stops the runner; reload then retries on the next cycle.
//
// It reads the stored rows first and compares them with the catalog (research R8): a higher
// version clears the drift flag, the same version with another content hash sets it, and a
// lower version keeps the stored version and hash and adds the problem "profile_version went
// down from <old> to <new>" at the profile_version value of the profile file. The profile stays
// active with its new text.
//
// @created-by T023
// @modified-by T039
// @modified-by T050
// @modified-by REVIEW-FIX-032
// @spec FR-017
// @spec FR-025
// @spec FR-026
func (r *profileRunner) persist(parent context.Context, cat *bundle.Catalog) error {
	if r.st == nil {
		return nil
	}
	old := map[string]store.ProfileRow{}
	if prev, err := r.st.ListProfiles(parent); err != nil {
		r.log.Warn("read stored bundle profiles", "error", redact.Default().Redact(err.Error()).Text)
	} else {
		for _, row := range prev {
			old[row.ID] = row
		}
	}
	in := store.ProfilesInput{
		BundleState: "ok",
		Problems:    make([]store.ProfileProblem, 0, len(cat.Problems)),
		Rows:        make([]store.ProfileRow, 0, len(cat.Profiles)),
		Packs:       slices.Clone(cat.Packs),
	}
	for _, t := range cat.Types {
		if t.Layer != bundle.LayerBuiltin {
			in.CustomTypes++
		}
	}
	mask := func(v string) string { return redact.Default().Redact(v).Text }
	for _, p := range cat.Problems {
		in.Problems = append(in.Problems, store.ProfileProblem{
			File: mask(p.File), Line: p.Line, Column: p.Column, Message: mask(p.Message),
		})
	}
	for _, id := range slices.Sorted(maps.Keys(cat.Profiles)) {
		p := cat.Profiles[id]
		row := store.ProfileRow{
			ID: p.ID, Version: p.Version, ContentHash: p.ContentHash, Layer: string(p.Layer), State: string(p.State),
		}
		if o, known := old[id]; known {
			switch {
			case p.Version < o.Version:
				row.Version, row.ContentHash, row.Drift = o.Version, o.ContentHash, o.Drift
				in.Problems = append(in.Problems, store.ProfileProblem{
					File: mask(p.File), Line: p.VersionLine, Column: p.VersionColumn,
					Message: fmt.Sprintf("profile_version went down from %d to %d", o.Version, p.Version),
				})
			case p.Version == o.Version:
				row.Drift = o.Drift
				if p.ContentHash != o.ContentHash {
					row.Drift = 1
				}
			}
		}
		in.Rows = append(in.Rows, row)
	}
	// The write is short; the timeout guards against a hang, and the Run context
	// stops it at shutdown.
	ctx, cancel := context.WithTimeout(parent, 10*time.Second)
	defer cancel()
	if err := r.st.ApplyProfiles(ctx, in); err != nil {
		r.log.Warn("store bundle profiles", "error", redact.Default().Redact(err.Error()).Text)
		return fmt.Errorf("store bundle profiles: %w", err)
	}
	return nil
}

// requeueSegments is the drift pass (research R8). It lists the carded markdown segments with
// the profile of their cards and re-queues each one whose wanted profile changed: the rules now
// give another profile id (FR-028), or the wanted profile has a higher version (FR-025). It
// moves a segment to another profile id only when the catalog has no problem, because a broken
// file can hide a profile and a mass re-queue to the default would spend the budget for a typo.
// The pass makes no LLM call; the segments go through the normal queue. A read or write error
// is logged and never stops the runner.
//
// @created-by T050
// @spec FR-025
// @spec FR-027
// @spec FR-028
// @spec FR-029
func (r *profileRunner) requeueSegments(parent context.Context, cat *bundle.Catalog) {
	if r.st == nil || r.root == "" {
		return
	}
	ctx, cancel := context.WithTimeout(parent, 30*time.Second)
	defer cancel()

	segs, err := r.st.ProfileCardSegments(ctx)
	if err != nil {
		r.log.Warn("list bundle profile segments", "error", redact.Default().Redact(err.Error()).Text)
		return
	}
	allowMove := len(cat.Problems) == 0
	var ids []int64
	for _, sg := range segs {
		want, _ := cat.Resolve(sg.ItemPath)
		switch {
		case want.ID != sg.ProfileID:
			if allowMove {
				ids = append(ids, sg.SegmentID)
			}
		case want.Version > sg.ProfileVersion:
			ids = append(ids, sg.SegmentID)
		}
	}
	n, err := r.st.RequeueSegments(ctx, ids)
	if err != nil {
		r.log.Warn("re-queue bundle profile segments", "error", redact.Default().Redact(err.Error()).Text)
		return
	}
	if n > 0 {
		r.log.Info("re-queued segments for a profile change", "segments", n)
	}
}

// fingerprintProfiles returns the size, the modification time and the content hash
// of every .yaml file of the bundle folder except sources.yaml (the scope runner
// owns it). It reads through an os.Root, so a link out of the folder is not
// followed. It reports false when a file cannot be read: the caller then parses.
//
// @created-by T021
func fingerprintProfiles(path string) ([]profileFilePrint, bool) {
	abs, err := filepath.Abs(path)
	if err != nil {
		abs = path
	}
	dir, err := os.OpenRoot(filepath.Clean(abs))
	if err != nil {
		return nil, false
	}
	defer func() { _ = dir.Close() }()

	prints := []profileFilePrint{}
	err = fs.WalkDir(dir.FS(), ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.EqualFold(filepath.Ext(p), ".yaml") || p == "sources.yaml" {
			return nil
		}
		info, err := d.Info()
		if err != nil || !info.Mode().IsRegular() {
			return fmt.Errorf("unreadable file %s", p)
		}
		data, err := dir.ReadFile(p)
		if err != nil {
			return err
		}
		prints = append(prints, profileFilePrint{
			path: p, size: int64(len(data)), mtime: info.ModTime().UnixNano(), hash: sha256.Sum256(data),
		})
		return nil
	})
	if err != nil {
		return nil, false
	}
	return prints, true
}

// logProfileProblems logs one warning per catalog problem when the problem set
// differs from the one logged last. The text is redacted.
//
// @created-by T021
// @spec FR-017
func (r *profileRunner) logProfileProblems(problems []bundle.Problem) {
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
		file := redact.Default().Redact(p.File).Text
		msg := redact.Default().Redact(p.Message).Text
		// "problem" holds the contract form file:line:col: msg (bundle-files.md, "Problems").
		r.log.Warn("bundle profile problem",
			"problem", fmt.Sprintf("%s:%d:%d: %s", file, p.Line, p.Column, msg),
			"file", file, "line", p.Line, "column", p.Column, "error", msg)
	}
}

// buildProfileState builds the carder profile of every active profile of the catalog.
//
// @created-by T021
func buildProfileState(cat *bundle.Catalog) *profileState {
	st := &profileState{catalog: cat, profiles: make(map[string]carder.Profile, len(cat.Profiles))}
	for id, p := range cat.Profiles {
		if p.State != bundle.ProfileActive || id == bundle.DefaultProfileID {
			continue
		}
		st.profiles[id] = carder.Profile{
			ID:      p.ID,
			Version: p.Version,
			Block:   profileBlock(cat, p),
			Types:   slices.Clone(p.CardTypes),
		}
	}
	return st
}

// profileBlock builds the text that is added to the system prompt
// (contracts/prompt-and-validation.md, "Bundle profile"). The instructions and
// the descriptions of bundle types are redacted.
//
// @created-by T021
// @spec FR-011
// @spec FR-012
func profileBlock(cat *bundle.Catalog, p bundle.Profile) string {
	base := builtinTypeDescriptions()
	var b strings.Builder
	fmt.Fprintf(&b, "PROFILE %s v%d (from the settings bundle; it adds rules to the text above):\n", p.ID, p.Version)
	b.WriteString(strings.TrimSpace(redact.Default().Redact(p.Instructions).Text))
	b.WriteString("\n\nALLOWED card_type VALUES (use only these):\n")
	for _, id := range p.CardTypes {
		ct := cat.Types[id]
		desc := ""
		if ct.Layer == bundle.LayerBuiltin {
			desc = base[id]
		}
		if desc == "" {
			desc = strings.Join(strings.Fields(redact.Default().Redact(ct.Description).Text), " ")
		}
		fmt.Fprintf(&b, "- %s - %s\n", id, desc)
	}
	return b.String()
}

// typeLineRE matches a card type line of the FIELDS section of the base prompt.
var typeLineRE = regexp.MustCompile(`^  ([a-z_]+) +- (.+?)[;.]?$`)

// builtinTypeDescriptions returns the descriptions of the built-in card types as the
// base prompt gives them. It reads them from carder.SystemPrompt, so the two never
// differ.
//
// @created-by T021
var builtinTypeDescriptions = sync.OnceValue(func() map[string]string {
	out := map[string]string{}
	_, section, ok := strings.Cut(carder.SystemPrompt, "\n- card_type:\n")
	if !ok {
		return out
	}
	for line := range strings.SplitSeq(section, "\n") {
		m := typeLineRE.FindStringSubmatch(strings.TrimRight(line, "\r"))
		if m == nil {
			break // the first line that is not a type line ends the list
		}
		out[m[1]] = m[2]
	}
	return out
})

// Profile is the carder.ProfileFunc. It gives the catalog profile of a markdown
// segment whose path matches a rule, and the default profile for every other
// batch (FR-010).
//
// @created-by T018
// @modified-by T021
// @spec FR-010
func (r *profileRunner) Profile(bc store.BatchContext) carder.Profile {
	st := r.state.Load()
	if st == nil || bc.SourceKind != markdownKind || bc.ItemPath == "" {
		return carder.DefaultProfile()
	}
	p, ok := st.catalog.Resolve(bc.ItemPath)
	if !ok {
		return carder.DefaultProfile()
	}
	if cp, found := st.profiles[p.ID]; found {
		return cp
	}
	return carder.DefaultProfile()
}
