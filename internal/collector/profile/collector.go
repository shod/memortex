package profile

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"time"
	"unicode/utf8"

	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/pkg/redact"
)

const (
	maxFileBytes = 64 * 1024
	kindMissing  = "profile_missing"
	kindInvalid  = "profile_invalid"
)

var (
	errNoStore = errors.New("profile: store is required")
	errNoPath  = errors.New("profile: path function is required")
)

// Options holds the dependencies of a Collector.
//
// @created-by T020
// @spec FR-062, FR-064
type Options struct {
	Store    *store.Store
	Redactor *redact.Redactor // nil means redact.Default()
	// Path returns the profile file path; it is called on each Sync, so a
	// changed setting works without restart.
	Path   func(ctx context.Context) string
	Clock  func() time.Time
	Logger *slog.Logger // never gets profile text
}

// Collector syncs the profile file into pinned person cards.
//
// @created-by T020
// @spec FR-062, FR-064
type Collector struct {
	opts Options
}

// New builds a Collector. A missing redactor, clock and logger get defaults.
//
// @created-by T020
// @spec FR-062, FR-064
func New(opts Options) (*Collector, error) {
	if opts.Store == nil {
		return nil, errNoStore
	}
	if opts.Path == nil {
		return nil, errNoPath
	}
	if opts.Redactor == nil {
		opts.Redactor = redact.Default()
	}
	if opts.Clock == nil {
		opts.Clock = time.Now
	}
	if opts.Logger == nil {
		opts.Logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	return &Collector{opts: opts}, nil
}

// Sync reads the profile file, redacts the whole text once (research R6),
// splits it into sections and replaces the profile cards. It returns the run
// counters; the caller stores them. Errors never contain profile text.
//
// @created-by T020
// @modified-by T028
// @spec FR-062, FR-064
func (c *Collector) Sync(ctx context.Context, source store.Source) (store.SyncRun, error) {
	run := store.SyncRun{SourceID: source.ID, StartedAt: c.opts.Clock()}
	finish := func(status string) store.SyncRun {
		now := c.opts.Clock()
		run.FinishedAt = &now
		run.Status = status
		return run
	}

	path := c.opts.Path(ctx)
	info, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return c.warnAndKeep(ctx, source, finish, kindMissing, kindInvalid, "profile file not found: "+path)
	}
	if err != nil {
		return finish("failed"), fmt.Errorf("profile: stat file: %w", err)
	}
	if info.Size() > maxFileBytes {
		return c.warnAndKeep(ctx, source, finish, kindInvalid, kindMissing, tooLargeMessage(path))
	}
	raw, err := os.ReadFile(path) //nolint:gosec // the path is the profile setting chosen by the user
	if errors.Is(err, fs.ErrNotExist) {
		return c.warnAndKeep(ctx, source, finish, kindMissing, kindInvalid, "profile file not found: "+path)
	}
	if err != nil {
		return finish("failed"), fmt.Errorf("profile: read file: %w", err)
	}
	if len(raw) > maxFileBytes {
		return c.warnAndKeep(ctx, source, finish, kindInvalid, kindMissing, tooLargeMessage(path))
	}
	if !utf8.Valid(raw) {
		return c.warnAndKeep(ctx, source, finish, kindInvalid, kindMissing,
			"profile file is not valid UTF-8: "+path)
	}

	sum := sha256.Sum256(raw)
	cursor := "sha256:" + hex.EncodeToString(sum[:])
	run.ItemsSeen = 1
	prev, err := c.opts.Store.SourceCursor(ctx, source.ID)
	if err != nil {
		return finish("failed"), fmt.Errorf("profile: read cursor: %w", err)
	}
	if prev == cursor {
		if err := c.clearWarnings(ctx, source.ID); err != nil {
			return finish("failed"), err
		}
		return finish("ok"), nil
	}

	red := c.opts.Redactor.Redact(string(raw))
	sections := Parse(red.Text)
	res, err := c.opts.Store.ReplaceProfileCards(ctx, source.ID, path, info.ModTime(), sections)
	if err != nil {
		return finish("failed"), fmt.Errorf("profile: write cards: %w", err)
	}
	if err := c.opts.Store.SetSourceCursor(ctx, source.ID, cursor); err != nil {
		return finish("failed"), fmt.Errorf("profile: save cursor: %w", err)
	}
	if err := c.clearWarnings(ctx, source.ID); err != nil {
		return finish("failed"), err
	}

	run.CardsCreated = res.Inserted
	switch {
	case res.Inserted > 0 && res.Updated == 0 && res.Unchanged == 0 && res.Deleted == 0:
		run.ItemsNew = 1
	case res.Inserted > 0 || res.Updated > 0 || res.Deleted > 0:
		run.ItemsUpdated = 1
	}
	c.opts.Logger.Info("profile synced",
		"sections", len(sections), "inserted", res.Inserted, "updated", res.Updated,
		"deleted", res.Deleted, "unchanged", res.Unchanged, "redactions", red.Total)
	return finish("ok"), nil
}

// warnAndKeep raises the warning of one kind, clears the other kind, keeps the
// cards and finishes the run as ok (contracts/profile-file.md, Sync).
//
// @created-by T028
// @spec FR-062
func (c *Collector) warnAndKeep(ctx context.Context, source store.Source,
	finish func(string) store.SyncRun, raise, clear, message string,
) (store.SyncRun, error) {
	w := store.SourceWarning{SourceID: source.ID, Kind: raise, Message: message, RaisedAt: c.opts.Clock()}
	if err := c.opts.Store.RaiseWarning(ctx, w); err != nil {
		return finish("failed"), fmt.Errorf("profile: raise %s warning: %w", raise, err)
	}
	if err := c.opts.Store.ClearWarning(ctx, source.ID, clear); err != nil {
		return finish("failed"), fmt.Errorf("profile: clear %s warning: %w", clear, err)
	}
	c.opts.Logger.Warn("profile file skipped", "kind", raise)
	return finish("ok"), nil
}

// clearWarnings removes both profile warnings after a good read.
//
// @created-by T028
func (c *Collector) clearWarnings(ctx context.Context, sourceID int64) error {
	for _, kind := range []string{kindMissing, kindInvalid} {
		if err := c.opts.Store.ClearWarning(ctx, sourceID, kind); err != nil {
			return fmt.Errorf("profile: clear %s warning: %w", kind, err)
		}
	}
	return nil
}

// tooLargeMessage builds the safe warning text for an oversized file.
//
// @created-by T028
func tooLargeMessage(path string) string {
	return "profile file is too large (max 64 KB): " + path
}
