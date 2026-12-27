package markdown

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/pkg/redact"
)

// defaultMaxSegmentChars is the split threshold when the config has none.
const defaultMaxSegmentChars = 8000

// errNoStore is returned by New when Options has no store.
var errNoStore = errors.New("markdown: store is required")

// SyncMode tells which files a Sync processes.
//
// @created-by T015
type SyncMode int

const (
	// SyncFull walks the whole root and processes every changed file.
	SyncFull SyncMode = iota
	// SyncDirty processes only the files marked dirty by the watcher.
	SyncDirty
)

// readFile opens a candidate file. Tests replace it to count reads or to
// raise a read error; production code always uses os.ReadFile.
//
// @created-by T024
var readFile = os.ReadFile

// docStore is the part of the store that the Collector uses. *store.Store
// implements it; the incremental tests wrap a real store to count the calls.
//
// @created-by T024
type docStore interface {
	ListSourceFiles(ctx context.Context, sourceID int64) ([]store.SourceFile, error)
	GetItem(ctx context.Context, id int64) (store.Item, error)
	ApplyDocUpdate(ctx context.Context, u store.DocUpdate) (store.DocUpdateResult, error)
	// ApplyDocUpdateAdmitted stores a file that the scope gate admitted, as team.
	ApplyDocUpdateAdmitted(ctx context.Context, u store.DocUpdate, reason string) (store.DocUpdateResult, error)
	// DropItem deletes an item and its derived rows (a gate skip of an admitted file).
	DropItem(ctx context.Context, itemID int64, reason string) error
	UpsertSourceFile(ctx context.Context, f store.SourceFile) (int64, error)
	MoveDoc(ctx context.Context, itemID, newSourceID int64, newPath, repoRoot, origin string) error
	MarkDocsStale(ctx context.Context, sourceID int64, paths []string, at time.Time) (int, error)
	FindDocByHash(ctx context.Context, fileHash, name string) (store.DocRef, bool, error)
	FindActiveDocsByHash(ctx context.Context, fileHash, name string) ([]store.DocRef, error)
	// ListSources gives the source names for the "markdown file moved" log line.
	ListSources(ctx context.Context) ([]store.Source, error)
	// RaiseWarning and ClearWarning keep the md_frontmatter warning of the source.
	RaiseWarning(ctx context.Context, w store.SourceWarning) error
	ClearWarning(ctx context.Context, sourceID int64, kind string) error
	// FrontmatterErrors lists "path:line:col" of the active files with a frontmatter error.
	FrontmatterErrors(ctx context.Context, sourceID int64) ([]string, error)
	// SetSourceCursor stores the time of the last full check (RFC 3339).
	SetSourceCursor(ctx context.Context, sourceID int64, cursor string) error
}

// Options holds the dependencies of a Collector.
//
// SkipRoots are folders skipped at any depth. OtherSources are the roots of
// other configured sources. Clock and Logger have defaults when nil. The
// Logger never gets collected text.
//
// @created-by T015
type Options struct {
	SourceID int64
	Root     string
	Config   Config
	Store    docStore
	Redactor *redact.Redactor
	// PathRedactor masks relative file and folder paths. Nil means Redactor.
	//
	// @created-by T001
	// @modified-by T003
	PathRedactor *redact.Redactor
	Repos        RepoProbe
	// Gate decides before storage whether a file may enter a team-only database (feature 034).
	// Nil means the normal mode of feature 030.
	//
	// @created-by T024
	Gate         ScopeGate
	SkipRoots    []string
	OtherSources []string
	Clock        func() time.Time
	Logger       *slog.Logger
}

// SyncResult is the outcome of one Sync.
//
// @created-by T015
type SyncResult struct {
	ItemsSeen, ItemsNew, ItemsUpdated int
	SegmentsNew, SegmentsSkipped      int
	ParseErrors                       int
}

// Collector reads markdown and text files of one root into the store.
//
// @created-by T015
type Collector struct {
	opts Options

	// mu guards dirty: the watcher goroutine calls MarkDirty while a Sync runs.
	mu    sync.Mutex
	dirty map[string]struct{}

	// fmDirty tells that the running pass changed a file, so the
	// md_frontmatter warning needs a check. fmChecked tells that the warning
	// was set from the store once since start. Both are guarded by mu.
	fmDirty, fmChecked bool

	// syncMu serializes Sync calls. The three fields below belong to the
	// running Sync and need no other lock.
	syncMu sync.Mutex
	// bad holds the files that the last passes skipped, by masked path. A
	// dirty pass changes only the entries of the files it looked at.
	bad map[string]badFile
	// warned holds the message of each warning kind this collector raised.
	warned map[string]string
	// passBad collects the skipped files of the running pass.
	passBad map[string]badFile
	// passFM counts the frontmatter errors found by reading files in the running pass.
	passFM int
}

// Warning kinds that the collector raises for bad input.
//
// @created-by T046
const (
	warnNotText   = "md_not_text"
	warnTooLarge  = "md_too_large"
	warnReadError = "md_read_failed"
	warnRoot      = "root_missing"
)

// badKinds lists the per-file warning kinds in a fixed order.
//
// @created-by T046
var badKinds = []string{warnNotText, warnTooLarge, warnReadError}

// textCheckBytes is the size of the head that the text check looks at.
const textCheckBytes = 8 << 10

// badFile is a skipped file. Size and MTime let a later pass skip an unchanged
// file without a new read. Reason holds a fixed phrase, never file text.
//
// @created-by T046
type badFile struct {
	Kind, Reason string
	Size         int64
	MTime        time.Time
}

// New builds a Collector.
//
// @created-by T015
func New(opts Options) (*Collector, error) {
	if opts.Store == nil {
		return nil, errNoStore
	}
	return &Collector{opts: opts}, nil
}

// Sync reads the files of the root into the store.
//
// SyncFull walks the root; SyncDirty looks only at the paths given to
// MarkDirty. A file with the same masked path, size and mtime as the stored one
// is not read. A file with the same raw hash only gets new size and mtime.
// Before a stored file is marked stale, a new path with the same hash takes
// over its item (a move or a revive, research R12). A file error is counted in
// ParseErrors and logged with the masked path and the error class; the file text
// is never logged. A full pass that ends without an error stores the check time in
// the cursor of the source. A root or a folder that cannot be listed is not an
// error (FR-033): the files under it keep their state.
//
// @created-by T015
// @modified-by T018
// @modified-by T029
// @modified-by T046
// @modified-by phase-7-review
func (c *Collector) Sync(ctx context.Context, mode SyncMode) (res SyncResult, err error) {
	c.syncMu.Lock()
	defer c.syncMu.Unlock()

	var dirty []string

	if mode == SyncDirty {
		dirty = c.takeDirty()
		defer func() {
			if err != nil {
				c.MarkDirty(dirty)
			}
		}()
	}

	globs, problems := CompileGlobs(c.opts.Config.Exclude, runtime.GOOS == "windows")
	for _, pr := range problems {
		c.logger().Warn("md_glob_invalid", "index", pr.Index, "message", pr.Message)
	}

	rules := c.rules(globs)

	if ok, rerr := c.checkRoot(ctx); !ok {
		if mode == SyncDirty {
			c.MarkDirty(dirty)
		}

		return res, rerr
	}

	var sc scan
	if mode == SyncDirty {
		sc, err = c.scanDirty(ctx, rules, dirty)
	} else {
		sc, err = c.scanFull(ctx, rules)
	}

	if errors.Is(err, errRootUnreadable) {
		return res, c.rootUnreadable(ctx, mode, dirty, err)
	}

	if err != nil {
		return res, err
	}

	// A dirty pass that did not walk cannot tell that an unreadable root is readable again.
	if mode == SyncFull || !strings.HasPrefix(c.warned[warnRoot], rootUnreadableMsg) {
		if err := c.setWarning(ctx, warnRoot, ""); err != nil {
			return res, err
		}
	}

	files, err := c.opts.Store.ListSourceFiles(ctx, c.opts.SourceID)
	if err != nil {
		return res, fmt.Errorf("markdown: list source files: %w", err)
	}

	gone := goneFiles(files, sc, mode == SyncFull)
	pool := newGonePool(gone)

	if err := c.syncCandidates(ctx, sc, mode == SyncFull, files, pool, &res); err != nil {
		return res, err
	}

	if stale := pool.remaining(gone); len(stale) > 0 {
		if _, err := c.opts.Store.MarkDocsStale(ctx, c.opts.SourceID, stale, c.now()); err != nil {
			return res, fmt.Errorf("markdown: mark stale: %w", err)
		}

		c.markFrontmatterDirty()
	}

	if err := c.syncFrontmatterWarning(ctx); err != nil {
		return res, err
	}

	if err := c.syncBadWarnings(ctx); err != nil {
		return res, err
	}

	if mode == SyncFull {
		return res, c.finishFull(ctx, &res)
	}

	return res, nil
}

// finishFull ends a successful full pass. "errors" counts the files that are bad now, so a
// file with a frontmatter error counts on every full pass, also when the pass did not read it
// again: the stored count replaces the count of the files that this pass read. Then it stores
// the check time in the cursor (RFC 3339, UTC).
//
// @created-by phase-7-review
// @spec FR-029
// @spec FR-034
func (c *Collector) finishFull(ctx context.Context, res *SyncResult) error {
	found, err := c.opts.Store.FrontmatterErrors(ctx, c.opts.SourceID)
	if err != nil {
		return fmt.Errorf("markdown: list frontmatter errors: %w", err)
	}

	res.ParseErrors += len(found) - c.passFM

	cursor := c.now().UTC().Format(time.RFC3339)
	if err := c.opts.Store.SetSourceCursor(ctx, c.opts.SourceID, cursor); err != nil {
		return fmt.Errorf("markdown: store check time: %w", err)
	}

	return nil
}

// rootUnreadableMsg starts the root_missing message of a root that exists but cannot be listed.
const rootUnreadableMsg = "root folder cannot be read: "

// checkRoot raises root_missing when the root is not a folder. It reports false when the pass
// must stop; a missing root is not an error (FR-033), so the returned error is set only for a
// store failure. A folder root is cleared after the scan, when the pass knows it could list it.
//
// @created-by T046
// @modified-by phase-7-review
// @spec FR-033
func (c *Collector) checkRoot(ctx context.Context) (bool, error) {
	info, err := os.Stat(c.opts.Root)
	if err == nil && info.IsDir() {
		return true, nil
	}

	msg := "root folder not found: " + c.mask(c.opts.Root)
	if c.warned[warnRoot] != msg {
		// The path is in the warning; the log holds only the kind (no user folder names).
		c.logger().Warn("markdown root missing", "kind", warnRoot)
	}

	return false, c.setWarning(ctx, warnRoot, msg)
}

// rootUnreadable raises root_missing for a root that exists but cannot be listed. The pass
// ends without an error and marks nothing stale or gone (FR-033); the dirty paths go back.
//
// @created-by phase-7-review
// @spec FR-033
func (c *Collector) rootUnreadable(ctx context.Context, mode SyncMode, dirty []string, cause error) error {
	if mode == SyncDirty {
		c.MarkDirty(dirty)
	}

	msg := rootUnreadableMsg + c.mask(c.opts.Root)
	if c.warned[warnRoot] != msg {
		c.logger().Warn("markdown root unreadable", "kind", warnRoot, "error_class", errClass(cause))
	}

	return c.setWarning(ctx, warnRoot, msg)
}

// errClass names the kind of a file system error without its text: the text of a
// *fs.PathError holds the absolute path. Only these fixed words go to the log.
//
// @created-by phase-7-review
// @spec NFR-06
func errClass(err error) string {
	var errno syscall.Errno

	switch {
	case errors.Is(err, fs.ErrNotExist):
		return "not found"
	case errors.Is(err, fs.ErrPermission):
		return "permission denied"
	case errors.As(err, &errno):
		return "os error " + strconv.Itoa(int(errno))
	default:
		return "other"
	}
}

// setWarning raises the warning of the kind with msg, or clears it when msg is
// empty. It talks to the store only when the message differs from the last one
// set by this collector, and once per kind after start (to clear a warning from
// an earlier run), so an idle pass costs no write.
//
// @created-by T046
func (c *Collector) setWarning(ctx context.Context, kind, msg string) error {
	if old, seen := c.warned[kind]; seen && old == msg {
		return nil
	}

	if msg == "" {
		if err := c.opts.Store.ClearWarning(ctx, c.opts.SourceID, kind); err != nil {
			return fmt.Errorf("markdown: clear %s warning: %w", kind, err)
		}
	} else {
		err := c.opts.Store.RaiseWarning(ctx, store.SourceWarning{
			SourceID: c.opts.SourceID, Kind: kind, Message: msg, RaisedAt: c.now(),
		})
		if err != nil {
			return fmt.Errorf("markdown: raise %s warning: %w", kind, err)
		}
	}

	if c.warned == nil {
		c.warned = make(map[string]string)
	}

	c.warned[kind] = msg

	return nil
}

// syncBadWarnings sets one warning per bad-input kind from the skipped files.
// The message is "<masked path>: <reason>" of the first file by path, plus
// "(+N more)". The full list goes to the log.
//
// @created-by T046
// @spec FR-030
// @spec FR-031
// @spec FR-032
func (c *Collector) syncBadWarnings(ctx context.Context) error {
	paths := make([]string, 0, len(c.bad))
	for p := range c.bad {
		paths = append(paths, p)
	}

	slices.Sort(paths)

	for _, kind := range badKinds {
		msg, n := "", 0

		for _, p := range paths {
			if b := c.bad[p]; b.Kind == kind {
				if n == 0 {
					msg = c.mask(p + ": " + b.Reason)
				}

				n++
			}
		}

		if n > 1 {
			msg += fmt.Sprintf(" (+%d more)", n-1)
		}

		if err := c.setWarning(ctx, kind, msg); err != nil {
			return err
		}
	}

	return nil
}

// skipBad records a skipped file for the pass and logs it unless quiet is set.
// The log line holds the masked path and a fixed reason, never file text.
//
// @created-by T046
func (c *Collector) skipBad(cand Candidate, kind, reason string, quiet bool) {
	c.passBad[cand.Masked] = badFile{Kind: kind, Reason: reason, Size: cand.Size, MTime: cand.MTime}

	if !quiet {
		c.logger().Warn("markdown file skipped", "kind", kind, "path", cand.Masked, "reason", reason)
	}
}

// textProblem checks raw: it returns a reason when the head (the first 8 KB)
// holds a NUL byte or the whole content is not valid UTF-8, and "" for text.
// The whole content is in memory already, so a bad byte late in a file is found
// too (FR-030). A BOM is valid UTF-8.
//
// @created-by T046
// @modified-by phase-7-review
// @spec FR-030
func textProblem(raw []byte) string {
	head := raw
	if len(head) > textCheckBytes {
		head = head[:textCheckBytes]
	}

	if bytes.IndexByte(head, 0) >= 0 {
		return "not a text file (NUL byte)"
	}

	if !utf8.Valid(raw) {
		return "not a text file (invalid UTF-8)"
	}

	return ""
}

// syncCandidates stores every candidate. A file error is counted, not returned;
// only a canceled context stops the loop. It also keeps the skipped files: a
// full pass replaces the whole set; a dirty pass changes only the entries of
// the files it looked at and of the missing paths, so a warning of a file that
// the pass did not see stays.
//
// @created-by T029
// @modified-by T046
// @modified-by phase-7-review
func (c *Collector) syncCandidates(ctx context.Context, sc scan, full bool, files []store.SourceFile, pool *gonePool, res *SyncResult) error {
	known := make(map[string]store.SourceFile, len(files))
	for _, f := range files {
		known[f.Path] = f
	}

	c.passBad = make(map[string]badFile)
	c.passFM = 0

	c.skipFolders(sc, res)

	for _, cand := range sc.Cands {
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("markdown: sync: %w", err)
		}

		res.ItemsSeen++

		if err := c.syncFile(ctx, cand, known[cand.Masked], pool, res); err != nil {
			if ctx.Err() != nil {
				return fmt.Errorf("markdown: sync: %w", ctx.Err())
			}

			res.ParseErrors++
			c.skipBad(cand, warnReadError, "read error", true)
			// err.Error() of a *fs.PathError holds the absolute path: log only the class.
			c.logger().Warn("markdown file skipped", "kind", warnReadError, "path", cand.Masked,
				"reason", "read error", "error_class", errClass(err))
		}
	}

	if full {
		c.bad = c.passBad
	} else {
		c.mergeBad(sc)
	}

	return nil
}

// skipFolders records the folders that the walk could not list as bad entries of the kind
// md_read_failed and counts each as an error. The log line appears once, not on every pass.
//
// @created-by phase-7-review
// @spec FR-033
func (c *Collector) skipFolders(sc scan, res *SyncResult) {
	for _, folder := range sc.Unreadable {
		_, known := c.bad[folder]

		c.passBad[folder] = badFile{Kind: warnReadError, Reason: "folder cannot be read"}
		res.ParseErrors++

		if !known {
			c.logger().Warn("markdown folder skipped", "kind", warnReadError, "path", folder,
				"reason", "folder cannot be read")
		}
	}
}

// mergeBad applies the skipped files of a dirty pass to the stored set.
//
// @created-by T046
func (c *Collector) mergeBad(sc scan) {
	if c.bad == nil {
		c.bad = make(map[string]badFile)
	}

	for _, m := range sc.Missing {
		delete(c.bad, m)

		for p := range c.bad {
			if strings.HasPrefix(p, m+"/") {
				delete(c.bad, p)
			}
		}
	}

	for _, cand := range sc.Cands {
		delete(c.bad, cand.Masked)
	}

	for p, b := range c.passBad {
		c.bad[p] = b
	}
}

// mask masks a text with the redactor; a nil redactor keeps the text.
//
// @created-by T018
func (c *Collector) mask(text string) string {
	if c.opts.Redactor == nil {
		return text
	}

	return c.opts.Redactor.Redact(text).Text
}

// maskPath masks a relative file or folder path with PathRedactor. A nil PathRedactor falls
// back to Redactor, so a nil Redactor keeps the path.
//
// When masking changes the path, the result gets the suffix "#" and the first 8 hex digits of
// the SHA-256 of the raw path. Two raw paths that mask to one text then stay apart, and the
// result depends only on the path itself, so the full walk and the incremental pass agree.
// A path that masking keeps gets no suffix.
//
// @created-by T003
// @modified-by T004
func (c *Collector) maskPath(rel string) string {
	masked := c.maskDirPath(rel)
	if masked == rel {
		return masked
	}

	sum := sha256.Sum256([]byte(rel))

	return masked + "#" + hex.EncodeToString(sum[:])[:8]
}

// maskDirPath masks a relative folder path like maskPath, but adds no hash suffix. The masked
// folder path stays a prefix of the masked paths of the files under it.
//
// @created-by T004
func (c *Collector) maskDirPath(rel string) string {
	if c.opts.PathRedactor == nil {
		return c.mask(rel)
	}

	return c.opts.PathRedactor.Redact(rel).Text
}

// logger returns the logger of the options or a discarding one.
//
// @created-by T018
func (c *Collector) logger() *slog.Logger {
	if c.opts.Logger != nil {
		return c.opts.Logger
	}

	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

// syncFile reads one candidate and stores it. known is the stored file of the
// same masked path, or the zero value for a new file.
//
// @created-by T018
// @modified-by T029
// @modified-by phase-7-review
func (c *Collector) syncFile(ctx context.Context, cand Candidate, known store.SourceFile, pool *gonePool, res *SyncResult) error {
	log := c.logger()

	if cand.Conflict {
		c.skipBad(cand, warnReadError, "path conflict after masking", false)
		res.SegmentsSkipped++

		return nil
	}

	// The size limit comes from the stat, before any read.
	if c.opts.Config.MaxFileBytes > 0 && cand.Size > c.opts.Config.MaxFileBytes {
		c.skipBad(cand, warnTooLarge, "file is larger than max_file_bytes", c.sameBad(cand, warnTooLarge))
		res.SegmentsSkipped++

		return nil
	}

	// A file already found not to be text, with the same size and mtime, is not read again.
	if c.sameBad(cand, warnNotText) {
		prev := c.bad[cand.Masked]
		c.skipBad(cand, prev.Kind, prev.Reason, true)
		res.ParseErrors++

		return nil
	}

	if unchanged(known, cand) {
		return nil
	}

	// A file that the gate skipped keeps a file row without an item; while it is unchanged it
	// is not read and not asked again.
	if c.opts.Gate != nil && skipTracked(known, cand) {
		return nil
	}

	c.markFrontmatterDirty()

	abs := filepath.Join(c.opts.Root, filepath.FromSlash(cand.Rel))

	raw, err := readFile(abs)
	if err != nil {
		return fmt.Errorf("read file: %w", err)
	}

	if reason := textProblem(raw); reason != "" {
		c.skipBad(cand, warnNotText, reason, false)
		res.ParseErrors++

		return nil
	}

	sum := sha256.Sum256(raw)
	fileHash := "sha256:" + hex.EncodeToString(sum[:])

	// The gate answers before any store write (feature 034). The repository of the file is
	// the only fact of a markdown pass; a file outside any repository is "outside".
	repoRoot, origin := c.repoOf(abs)
	admitRule := ""

	if c.opts.Gate != nil {
		decision, _, rule := c.opts.Gate.Decide(GateFacts{
			RepoRoot: repoRoot, Origin: origin, Outside: repoRoot == "", FolderRoot: c.opts.Root,
		})

		switch decision {
		case GateAdmit:
			admitRule = rule
			if admitRule == "" {
				admitRule = gateAdmitRule
			}
		case GateSkip:
			return c.skipFile(ctx, known, cand)
		default:
			// Defer (and any unknown answer, fail closed): keep the position, store nothing.
			return nil
		}
	}

	if known.ItemID != nil && known.FileHash == fileHash && known.State == "active" {
		return c.touchFile(ctx, known, cand)
	}

	// A new or gone path with a known hash continues an old item (move or revive).
	if known.ItemID == nil || known.State == "gone" {
		from, found, err := c.findMove(ctx, cand, fileHash, pool)
		if err != nil {
			return err
		}

		if found {
			return c.moveFile(ctx, cand, fileHash, from)
		}

		// A gone path that comes back with other text is a new item; the old one stays stale.
		known = store.SourceFile{}
	}

	fm, body, problem := SplitFrontmatter(string(raw))

	// Mask the whole body once, then split: a secret that crosses a part border stays masked.
	body = c.mask(body)

	threshold := c.opts.Config.MaxSegmentChars
	if threshold <= 0 {
		threshold = defaultMaxSegmentChars
	}

	parts := Split(body, threshold)
	if len(parts) == 0 && fm == nil && problem == nil {
		log.Info("md_file_skipped", "path", cand.Masked, "reason", "blank file")
		res.SegmentsSkipped++

		return nil
	}

	externalID := ""

	if known.ItemID != nil {
		item, err := c.opts.Store.GetItem(ctx, *known.ItemID)
		if err != nil {
			return fmt.Errorf("get stored item: %w", err)
		}

		externalID = item.ExternalID
	}

	meta, title, pos := c.frontmatterMeta(fm, problem)
	if title == "" {
		title = c.mask(titleOf(body, cand.Rel))
	}

	if pos != "" {
		res.ParseErrors++
		c.passFM++
	}

	mtime := cand.MTime.UTC()
	update := store.DocUpdate{
		SourceID: c.opts.SourceID, ExternalID: externalID, Path: cand.Masked,
		Title: title, MetaJSON: meta, OccurredAt: mtime,
		File: store.SourceFile{
			SourceID: c.opts.SourceID, Path: cand.Masked, SizeBytes: cand.Size, MTime: &mtime,
			State: "active", FileHash: fileHash,
		},
		Parts: docParts(cand.Masked, parts),
	}

	update.RepoRoot, update.Origin = repoRoot, origin

	var out store.DocUpdateResult

	if admitRule != "" {
		out, err = c.opts.Store.ApplyDocUpdateAdmitted(ctx, update, admitRule)
	} else {
		out, err = c.opts.Store.ApplyDocUpdate(ctx, update)
	}

	if err != nil {
		return fmt.Errorf("store document: %w", err)
	}

	if out.Created {
		res.ItemsNew++
	} else {
		res.ItemsUpdated++
	}

	res.SegmentsNew += out.Added

	return nil
}

// gateAdmitRule is the reason stored for an admit when the gate gives no rule text.
const gateAdmitRule = "scope gate"

// skipFile handles a gate skip: it drops the item that an earlier pass stored (the file was
// admitted before) and tracks the file by size and mtime, without an item, so the file is
// not read again while it is unchanged. Nothing of the file is stored.
//
// @created-by T029
// @spec FR-021
func (c *Collector) skipFile(ctx context.Context, known store.SourceFile, cand Candidate) error {
	if known.ItemID != nil {
		if err := c.opts.Store.DropItem(ctx, *known.ItemID, "scope_skip"); err != nil {
			return fmt.Errorf("drop skipped item: %w", err)
		}
	}

	mtime := cand.MTime.UTC()

	_, err := c.opts.Store.UpsertSourceFile(ctx, store.SourceFile{
		SourceID: c.opts.SourceID, Path: cand.Masked, SizeBytes: cand.Size, MTime: &mtime,
		State: "active",
	})
	if err != nil {
		return fmt.Errorf("store skipped file: %w", err)
	}

	return nil
}

// sameBad reports whether the last pass skipped this file for the same kind
// with the same size and mtime.
//
// @created-by T046
func (c *Collector) sameBad(cand Candidate, kind string) bool {
	prev, ok := c.bad[cand.Masked]

	return ok && prev.Kind == kind && prev.Size == cand.Size && prev.MTime.Equal(cand.MTime)
}

// docParts turns the parts of a file into store parts. The text of a part
// starts with the File line and, for a section, the Section line. A run of
// consecutive parts with one heading is one section: the store numbers its
// parts from 1, and Split numbers all parts of the body from 0.
//
// @created-by T018
func docParts(maskedPath string, parts []Part) []store.DocPart {
	out := make([]store.DocPart, 0, len(parts))

	for start := 0; start < len(parts); {
		end := start + 1
		for end < len(parts) && parts[end].Heading == parts[start].Heading {
			end++
		}

		for i := start; i < end; i++ {
			p := parts[i]

			header := "File: " + maskedPath + "\n"
			if p.Heading != "" {
				header += "Section: " + p.Heading + "\n"
			}

			out = append(out, store.DocPart{
				Text: header + "\n" + p.Text, Heading: p.Heading, Part: i - start + 1, Parts: end - start,
			})
		}

		start = end
	}

	return out
}

// titleOf returns the first level-1 heading of the body outside fenced code,
// or the file name when there is none.
//
// @created-by T018
func titleOf(body, rel string) string {
	fenced := false

	for line := range strings.SplitSeq(strings.ReplaceAll(body, "\r\n", "\n"), "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			fenced = !fenced

			continue
		}

		if !fenced && strings.HasPrefix(line, "# ") {
			if title := strings.TrimSpace(line[2:]); title != "" {
				return title
			}
		}
	}

	return path.Base(rel)
}
