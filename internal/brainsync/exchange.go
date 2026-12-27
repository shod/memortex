package brainsync

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/shod/memortex/internal/store"
)

// Filter limits what an import takes from foreign instances (FR-014). The zero
// Filter imports everything.
//
// @created-by T024
// @modified-by T031
// @spec FR-014
type Filter struct {
	// Projects, when not empty, keeps only cards of these project slugs.
	Projects []string
	// Namespaces, when not empty, keeps only cards of these namespaces.
	Namespaces []string
}

// Deps is everything one exchange run needs.
//
// @created-by T024
// @spec FR-006
type Deps struct {
	// Self is the own instance.
	Self Instance
	// SyncDir is the sync folder shared by all instances.
	SyncDir string
	// Filter limits the import.
	Filter Filter
	// ExportFilter limits the export; the zero value exports all own cards.
	//
	// @created-by T003
	ExportFilter ExportFilter
	// Snapshot reads the own cards for the export (own cards only).
	Snapshot func(ctx context.Context) (store.ExportSnapshot, error)
	// Writer receives the imported cards.
	Writer *store.Store
}

// Report is the result of one exchange run.
//
// @created-by T024
// @spec FR-006
type Report struct {
	// Export is the result of the export step.
	Export ExportReport
	// Import is the sum of the ApplyImport reports of all instance batches.
	Import store.ImportReport
	// Warnings are the problems found by the scan.
	Warnings []Warning
	// Filtered counts the cards that the import filter dropped (FR-014).
	//
	// @created-by T045
	// @modified-by T047
	// @spec FR-014
	Filtered int
	// SkippedBad counts the files that the scan skipped with a file warning
	// (see ScanResult.SkippedBad).
	//
	// @spec FR-020, FR-021
	SkippedBad int
	// Skipped is true when the run did nothing because the sync folder is missing
	// or cannot be read (FR-022). Warnings then holds one folder_unavailable
	// warning (Folder "", RelPath ""), and Run returns no error.
	//
	// @created-by T051
	// @spec FR-022
	Skipped bool
	// Duration is the time of the whole run.
	Duration time.Duration
}

// Run does one exchange: export the own cards, scan the foreign instance
// folders, then apply one import batch per instance.
//
// The filter drops cards that do not match, but the batch keeps its Files rows.
// A filtered file is then not read again until it changes. A changed filter
// applies from the next import: the scan finds it by a fingerprint row in the
// state of each instance and reads the folder once again (research R14).
//
// A Snapshot, Export, Scan or ApplyImport error stops the run. Problems of
// single files are warnings in the report. Recording the run in the store
// (exchange_state, exchange_warnings) belongs to a later task.
//
// @created-by T031
// @modified-by T052
// @spec FR-006, FR-014, FR-022
func Run(ctx context.Context, d Deps) (Report, error) {
	start := time.Now()
	var rep Report

	if skipped, ok := SkipUnavailable(d.SyncDir); ok {
		return skipped, nil
	}
	snap, err := d.Snapshot(ctx)
	if err != nil {
		return rep, fmt.Errorf("exchange snapshot: %w", err)
	}
	if rep.Export, err = Export(ctx, snap, d.SyncDir, d.Self, d.ExportFilter); err != nil {
		return rep, fmt.Errorf("exchange export: %w", err)
	}

	states, err := loadStates(ctx, d)
	if err != nil {
		return rep, err
	}
	res, err := ScanFiltered(ctx, d.SyncDir, d.Self, states, d.Filter)
	if err != nil {
		return rep, fmt.Errorf("exchange scan: %w", err)
	}
	rep.Warnings = res.Warnings
	rep.Filtered = res.Filtered
	rep.SkippedBad = res.SkippedBad

	for _, b := range res.Batches {
		ir, err := d.Writer.ApplyImport(ctx, b)
		if err != nil {
			return rep, fmt.Errorf("exchange import %s: %w", b.Instance.Folder, err)
		}
		rep.Import.Created += ir.Created
		rep.Import.Updated += ir.Updated
		rep.Import.Unchanged += ir.Unchanged
		rep.Import.Refused += ir.Refused
		rep.Import.Blocked += ir.Blocked
		rep.Import.Invalid += ir.Invalid
		rep.Import.Deleted += ir.Deleted
	}
	// Files that the scan did not need to import (not opened, or same hash) are
	// known, unchanged notes. They never reach ApplyImport.
	rep.Import.Unchanged += res.Unchanged
	rep.Duration = time.Since(start)
	return rep, nil
}

// SkipUnavailable checks the sync folder. When it is missing or is not a
// readable folder, it returns the skipped report (one folder_unavailable
// warning, no error) and true. It never creates the folder. The warning
// message holds no path (FR-022).
//
// @created-by T052
// @spec FR-022
func SkipUnavailable(syncDir string) (Report, bool) {
	if folderReadable(syncDir) {
		return Report{}, false
	}
	return Report{
		Skipped: true,
		Warnings: []Warning{{
			Kind:    WarnFolderUnavailable,
			Message: "sync folder is not available, run skipped",
		}},
	}, true
}

// folderReadable reports whether path is an existing folder that can be read.
//
// @created-by T052
func folderReadable(path string) bool {
	if path == "" {
		return false
	}
	f, err := os.Open(path) //nolint:gosec // the sync folder path comes from the config
	if err != nil {
		return false
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil || !info.IsDir() {
		return false
	}
	_, err = f.ReadDir(1)
	return err == nil || errors.Is(err, io.EOF)
}

// loadStates reads the import state of every foreign instance folder.
//
// @created-by T031
func loadStates(ctx context.Context, d Deps) (map[string]map[string]store.SyncFile, error) {
	entries, err := os.ReadDir(d.SyncDir)
	if err != nil {
		return nil, fmt.Errorf("exchange read sync folder: %w", err)
	}
	states := map[string]map[string]store.SyncFile{}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		id, ok := ParseFolderName(e.Name())
		if !ok || id == d.Self.ID {
			continue
		}
		st, err := d.Writer.SyncFileStates(ctx, id)
		if err != nil {
			return nil, fmt.Errorf("exchange sync state %s: %w", id, err)
		}
		states[id] = st
	}
	return states, nil
}

// filterRowPath is the reserved sync_files row of an instance folder that keeps
// the fingerprint of the filter of the last import. The name starts with a dot,
// so it never matches a note path (note files are under cards/).
//
// @created-by T049
const filterRowPath = ".filter"

// fingerprint returns a stable string for the filter, or "" for the zero
// filter. The order of the lists does not matter.
//
// @created-by T049
// @spec FR-014
func (f Filter) fingerprint() string {
	if len(f.Projects) == 0 && len(f.Namespaces) == 0 {
		return ""
	}
	norm := func(in []string) string {
		c := slices.Clone(in)
		slices.Sort(c)
		return strings.Join(slices.Compact(c), "\x00")
	}
	sum := sha256.Sum256([]byte("p\x01" + norm(f.Projects) + "\x01n\x01" + norm(f.Namespaces)))
	return hex.EncodeToString(sum[:])
}

// apply returns the cards that pass the filter and the number of dropped
// cards. The zero Filter keeps all. A card without a project passes only when
// the project list is empty (contracts/sync-config.md).
//
// @created-by T031
// @modified-by T047
// @spec FR-014
func (f Filter) apply(cards []store.ImportCard) ([]store.ImportCard, int) {
	if len(f.Projects) == 0 && len(f.Namespaces) == 0 {
		return cards, 0
	}
	out := make([]store.ImportCard, 0, len(cards))
	for _, c := range cards {
		if len(f.Projects) > 0 && (c.Project == nil || !slices.Contains(f.Projects, c.Project.Slug)) {
			continue
		}
		if len(f.Namespaces) > 0 && !slices.Contains(f.Namespaces, c.Namespace) {
			continue
		}
		out = append(out, c)
	}
	return out, len(cards) - len(out)
}
