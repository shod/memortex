package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// ErrInvalidSource is returned when a source fails validation.
//
// @created-by T013
var ErrInvalidSource = errors.New("store: invalid source")

// defaultSyncIntervalS is the sync interval (15 minutes) used when none is set.
//
// @created-by T013
const defaultSyncIntervalS = 900

// sourceKinds lists the allowed source kinds.
//
// @created-by T013
// @modified-by T038
// @modified-by T033
// @modified-by T020
// @modified-by T005
var sourceKinds = map[string]bool{
	"claude_code": true, "codex": true, "github": true, "gitlab": true,
	"gmail": true, "notion": true, "obsidian": true, "manual": true, "outcome": true,
	"brain_sync": true, "markdown": true,
}

// SourceKinds returns the allowed source kinds in sorted order. A test in internal/app
// compares it with the source kind list of internal/bundle. The caller gets a new slice.
//
// @created-by T025
// @modified-by T030
func SourceKinds() []string {
	kinds := make([]string, 0, len(sourceKinds))
	for k := range sourceKinds {
		kinds = append(kinds, k)
	}
	slices.Sort(kinds)
	return kinds
}

// Source is a place where work history comes from. Sync state (cursor, last sync)
// is managed by the sync tasks and is not changed by UpsertSource.
//
// @created-by T013
// @spec FR-007
type Source struct {
	ID         int64
	Kind       string // claude_code, codex, github, gitlab, gmail, notion, obsidian, manual
	Name       string // unique
	Namespace  string // default "personal"
	ConfigJSON string // default "{}"
	Cursor     string
	// Enabled has no default: the zero value false disables the source on insert
	// and on update. Set Enabled: true for an active source.
	Enabled       bool
	SyncIntervalS int // default 900
	LastSyncAt    *time.Time
	LastError     string
	CreatedAt     time.Time
}

// UpsertSource inserts a source or updates the one with the same name.
// It returns the source ID, which stays the same on update.
//
// @created-by T013
// @spec FR-007
func (s *Store) UpsertSource(ctx context.Context, src Source) (int64, error) {
	if s.mode == ReadOnly {
		return 0, ErrReadOnly
	}
	if strings.TrimSpace(src.Name) == "" {
		return 0, fmt.Errorf("%w: empty name", ErrInvalidSource)
	}
	if !s.validSourceKind(src.Kind) {
		return 0, fmt.Errorf("%w: unknown kind %q", ErrInvalidSource, src.Kind)
	}
	if src.Namespace == "" {
		src.Namespace = defaultNamespace
	}
	if src.ConfigJSON == "" {
		src.ConfigJSON = "{}"
	}
	if src.SyncIntervalS <= 0 {
		src.SyncIntervalS = defaultSyncIntervalS
	}
	var id int64
	err := s.db.QueryRowContext(ctx,
		`INSERT INTO sources(kind, name, namespace, config_json, enabled, sync_interval_s)
		 VALUES (?, ?, ?, ?, ?, ?)
		 ON CONFLICT(name) DO UPDATE SET
			kind = excluded.kind,
			namespace = excluded.namespace,
			config_json = excluded.config_json,
			enabled = excluded.enabled,
			sync_interval_s = excluded.sync_interval_s
		 RETURNING id`,
		src.Kind, src.Name, src.Namespace, src.ConfigJSON, boolToInt(src.Enabled),
		src.SyncIntervalS).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("store: upsert source %q: %w", src.Name, err)
	}
	return id, nil
}

// GetSourceByName returns the source with the given name or ErrNotFound.
//
// @created-by T013
// @spec FR-007
func (s *Store) GetSourceByName(ctx context.Context, name string) (Source, error) {
	var (
		src               Source
		enabled           int
		lastSync, created sql.NullString
	)
	err := s.db.QueryRowContext(ctx,
		`SELECT id, kind, name, namespace, config_json, COALESCE(cursor, ''), enabled,
			sync_interval_s, last_sync_at, COALESCE(last_error, ''), created_at
		 FROM sources WHERE name = ?`, name).Scan(
		&src.ID, &src.Kind, &src.Name, &src.Namespace, &src.ConfigJSON, &src.Cursor, &enabled,
		&src.SyncIntervalS, &lastSync, &src.LastError, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return Source{}, fmt.Errorf("%w: source %q", ErrNotFound, name)
	}
	if err != nil {
		return Source{}, fmt.Errorf("store: get source %q: %w", name, err)
	}
	src.Enabled = enabled != 0
	if src.LastSyncAt, err = parseOptTime(lastSync); err != nil {
		return Source{}, fmt.Errorf("source %q last_sync_at: %w", name, err)
	}
	t, err := time.Parse(time.RFC3339Nano, created.String)
	if err != nil {
		return Source{}, fmt.Errorf("store: parse source time %q: %w", created.String, err)
	}
	src.CreatedAt = t.UTC()
	return src, nil
}

// syncTriggers lists the allowed sync run triggers.
//
// @created-by T034
var syncTriggers = map[string]bool{"timer": true, "watcher": true, "manual": true}

// syncFinalStatuses lists the statuses a finished sync run can have.
//
// @created-by T034
var syncFinalStatuses = map[string]bool{"ok": true, "partial": true, "failed": true}

// SourceFileSkipped is the state of a source file that the team-only scope gate skipped
// (spec 034 R6). The mark is durable: the collector never clears it, so a later pass of the
// same file is never read and never asks the gate again. The state column has no CHECK in SQL,
// so this value needs no migration.
//
// @created-by phase-5-review
// @spec FR-019
const SourceFileSkipped = "skipped"

// sourceFileStates lists the allowed source file states.
//
// @created-by T034
// @modified-by phase-5-review
var sourceFileStates = map[string]bool{"active": true, "idle": true, "gone": true, SourceFileSkipped: true}

// SyncRun is one pass of a source synchronization.
//
// @created-by T034
// @spec FR-006
type SyncRun struct {
	ID           int64
	SourceID     int64
	Trigger      string // timer, watcher, manual
	StartedAt    time.Time
	FinishedAt   *time.Time
	Status       string // running, ok, partial, failed
	ItemsSeen    int
	ItemsNew     int
	ItemsUpdated int
	CardsCreated int
	CostUSD      float64
	Error        string

	// Collector counters (schema version 2).
	//
	// @created-by T003
	SegmentsNew     int
	SegmentsSkipped int
	LinesTotal      int
	ParseErrors     int
}

// SourceFile is the read position in one file of a source. Only metadata is stored:
// the path, the size, the byte offset and the last line marker.
//
// @created-by T034
// @spec FR-006
type SourceFile struct {
	ID         int64
	SourceID   int64
	Path       string
	SizeBytes  int64
	MTime      *time.Time
	ByteOffset int64
	// OpenOffset is the byte position of the first line of the open segment
	// (schema version 2). It is <= ByteOffset.
	//
	// @created-by T003
	OpenOffset   int64
	LastLineUUID string
	LastLineAt   *time.Time
	ItemID       *int64
	State        string // active (default), idle, gone
	// FileHash is "sha256:<hex>" of the raw file bytes (markdown sources, schema version 9).
	// It is empty for other source kinds.
	//
	// @created-by T008
	FileHash string
}

// StartSyncRun opens a sync run with status "running" and returns its ID.
// An empty trigger means "timer".
//
// @created-by T034
// @spec FR-006
func (s *Store) StartSyncRun(ctx context.Context, sourceID int64, trigger string) (int64, error) {
	if s.mode == ReadOnly {
		return 0, ErrReadOnly
	}
	if trigger == "" {
		trigger = "timer"
	}
	if !syncTriggers[trigger] {
		return 0, fmt.Errorf("%w: unknown sync trigger %q", ErrInvalidSource, trigger)
	}
	var id int64
	err := s.db.QueryRowContext(ctx,
		`INSERT INTO sync_runs(source_id, trigger, started_at) VALUES (?, ?, ?) RETURNING id`,
		sourceID, trigger, formatTime(time.Now())).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("store: start sync run for source %d: %w", sourceID, err)
	}
	return id, nil
}

// FinishSyncRun closes the run run.ID with its final status ("ok", "partial" or
// "failed"), counters and error text. FinishedAt is run.FinishedAt or the current time.
// It returns ErrNotFound when the run does not exist.
//
// @created-by T034
// @spec FR-006
func (s *Store) FinishSyncRun(ctx context.Context, run SyncRun) error {
	if s.mode == ReadOnly {
		return ErrReadOnly
	}
	if !syncFinalStatuses[run.Status] {
		return fmt.Errorf("%w: unknown final sync status %q", ErrInvalidSource, run.Status)
	}
	finished := time.Now()
	if run.FinishedAt != nil {
		finished = *run.FinishedAt
	}
	res, err := s.db.ExecContext(ctx,
		`UPDATE sync_runs SET finished_at = ?, status = ?, items_seen = ?, items_new = ?,
			items_updated = ?, cards_created = ?, cost_usd = ?, error = NULLIF(?, ''),
			segments_new = ?, segments_skipped = ?, lines_total = ?, parse_errors = ?
		 WHERE id = ?`,
		formatTime(finished), run.Status, run.ItemsSeen, run.ItemsNew, run.ItemsUpdated,
		run.CardsCreated, run.CostUSD, run.Error, run.SegmentsNew, run.SegmentsSkipped,
		run.LinesTotal, run.ParseErrors, run.ID)
	if err != nil {
		return fmt.Errorf("store: finish sync run %d: %w", run.ID, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("store: finish sync run %d: %w", run.ID, err)
	}
	if n == 0 {
		return fmt.Errorf("%w: sync run %d", ErrNotFound, run.ID)
	}
	return nil
}

// GetSyncRun returns the sync run with the given ID or ErrNotFound.
//
// @created-by T034
// @spec FR-006
func (s *Store) GetSyncRun(ctx context.Context, id int64) (SyncRun, error) {
	var (
		r                SyncRun
		started          string
		finished, errTxt sql.NullString
	)
	err := s.db.QueryRowContext(ctx,
		`SELECT id, source_id, trigger, started_at, finished_at, status, items_seen, items_new,
			items_updated, cards_created, cost_usd, error, segments_new, segments_skipped,
			lines_total, parse_errors
		 FROM sync_runs WHERE id = ?`, id).Scan(
		&r.ID, &r.SourceID, &r.Trigger, &started, &finished, &r.Status, &r.ItemsSeen, &r.ItemsNew,
		&r.ItemsUpdated, &r.CardsCreated, &r.CostUSD, &errTxt, &r.SegmentsNew, &r.SegmentsSkipped,
		&r.LinesTotal, &r.ParseErrors)
	if errors.Is(err, sql.ErrNoRows) {
		return SyncRun{}, fmt.Errorf("%w: sync run %d", ErrNotFound, id)
	}
	if err != nil {
		return SyncRun{}, fmt.Errorf("store: get sync run %d: %w", id, err)
	}
	r.Error = errTxt.String
	if err := parseTimes([]timePair{{&r.StartedAt, started}}); err != nil {
		return SyncRun{}, err
	}
	if r.FinishedAt, err = parseOptTime(finished); err != nil {
		return SyncRun{}, fmt.Errorf("sync run %d finished_at: %w", id, err)
	}
	return r, nil
}

// UpsertSourceFile inserts a source file or updates the one with the same
// (source_id, path). It returns the row ID, which stays the same on update.
// An empty State means "active".
//
// @created-by T034
// @spec FR-006
func (s *Store) UpsertSourceFile(ctx context.Context, f SourceFile) (int64, error) {
	if s.mode == ReadOnly {
		return 0, ErrReadOnly
	}
	if strings.TrimSpace(f.Path) == "" {
		return 0, fmt.Errorf("%w: empty source file path", ErrInvalidSource)
	}
	if f.State == "" {
		f.State = "active"
	}
	if !sourceFileStates[f.State] {
		return 0, fmt.Errorf("%w: unknown source file state %q", ErrInvalidSource, f.State)
	}
	var itemID any
	if f.ItemID != nil {
		itemID = *f.ItemID
	}
	var id int64
	err := s.db.QueryRowContext(ctx,
		`INSERT INTO source_files(source_id, path, size_bytes, mtime, byte_offset, last_line_uuid,
			last_line_at, item_id, state, open_offset)
		 VALUES (?, ?, ?, ?, ?, NULLIF(?, ''), ?, ?, ?, ?)
		 ON CONFLICT(source_id, path) DO UPDATE SET
			size_bytes = excluded.size_bytes,
			mtime = excluded.mtime,
			byte_offset = excluded.byte_offset,
			last_line_uuid = excluded.last_line_uuid,
			last_line_at = excluded.last_line_at,
			item_id = excluded.item_id,
			state = excluded.state,
			open_offset = excluded.open_offset
		 RETURNING id`,
		f.SourceID, f.Path, f.SizeBytes, nullTime(f.MTime), f.ByteOffset, f.LastLineUUID,
		nullTime(f.LastLineAt), itemID, f.State, f.OpenOffset).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("store: upsert source file %q: %w", f.Path, err)
	}
	return id, nil
}

// GetSourceFile returns the file of a source by path or ErrNotFound.
//
// @created-by T034
// @spec FR-006
func (s *Store) GetSourceFile(ctx context.Context, sourceID int64, path string) (SourceFile, error) {
	var (
		f                      SourceFile
		mtime, lastAt, lastUID sql.NullString
		itemID                 sql.NullInt64
	)
	err := s.db.QueryRowContext(ctx,
		`SELECT id, source_id, path, size_bytes, mtime, byte_offset, last_line_uuid, last_line_at,
			item_id, state, open_offset
		 FROM source_files WHERE source_id = ? AND path = ?`, sourceID, path).Scan(
		&f.ID, &f.SourceID, &f.Path, &f.SizeBytes, &mtime, &f.ByteOffset, &lastUID, &lastAt,
		&itemID, &f.State, &f.OpenOffset)
	if errors.Is(err, sql.ErrNoRows) {
		return SourceFile{}, fmt.Errorf("%w: source file %q", ErrNotFound, path)
	}
	if err != nil {
		return SourceFile{}, fmt.Errorf("store: get source file %q: %w", path, err)
	}
	f.LastLineUUID = lastUID.String
	if itemID.Valid {
		f.ItemID = &itemID.Int64
	}
	if f.MTime, err = parseOptTime(mtime); err != nil {
		return SourceFile{}, fmt.Errorf("source file %q mtime: %w", path, err)
	}
	if f.LastLineAt, err = parseOptTime(lastAt); err != nil {
		return SourceFile{}, fmt.Errorf("source file %q last_line_at: %w", path, err)
	}
	return f, nil
}

// SourceCursor returns the cursor of a source ("" when none is stored) or
// ErrNotFound when the source does not exist.
//
// @created-by T029
// @spec FR-008
func (s *Store) SourceCursor(ctx context.Context, sourceID int64) (string, error) {
	var cursor string
	err := s.db.QueryRowContext(ctx, `SELECT COALESCE(cursor, '') FROM sources WHERE id = ?`, sourceID).Scan(&cursor)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", fmt.Errorf("store: get source cursor: %w", err)
	}
	return cursor, nil
}

// SetSourceCursor stores the cursor (per-source sync state) of a source. It
// returns ErrNotFound when the source does not exist.
//
// @created-by T029
// @spec FR-008
func (s *Store) SetSourceCursor(ctx context.Context, sourceID int64, cursor string) error {
	if s.mode == ReadOnly {
		return ErrReadOnly
	}
	res, err := s.db.ExecContext(ctx, `UPDATE sources SET cursor = ? WHERE id = ?`, cursor, sourceID)
	if err != nil {
		return fmt.Errorf("store: set source cursor: %w", err)
	}
	if n, err := res.RowsAffected(); err == nil && n == 0 {
		return ErrNotFound
	}
	return nil
}
