package store

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

// StatusCounts is the daemon status report read from the v_status view.
//
// @created-by T012
// @spec FR-004
type StatusCounts struct {
	QueuePending int
	QueueFailed  int
	CardsTotal   int
	CostTotalUSD float64
	LastSyncAt   *time.Time
}

// LastSync is the last finished sync run of one source.
//
// @created-by T012
// @spec FR-016
type LastSync struct {
	FinishedAt time.Time
	Status     string
}

// ListSources returns all sources, enabled or not.
//
// @created-by T013
// @spec FR-004
func (s *Store) ListSources(ctx context.Context) ([]Source, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, kind, name, namespace, config_json, COALESCE(cursor, ''), enabled,
			sync_interval_s, last_sync_at, COALESCE(last_error, ''), created_at
		 FROM sources ORDER BY id`)
	if err != nil {
		return nil, fmt.Errorf("store: list sources: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []Source
	for rows.Next() {
		var (
			src               Source
			enabled           int
			lastSync, created sql.NullString
		)
		if err := rows.Scan(&src.ID, &src.Kind, &src.Name, &src.Namespace, &src.ConfigJSON,
			&src.Cursor, &enabled, &src.SyncIntervalS, &lastSync, &src.LastError, &created); err != nil {
			return nil, fmt.Errorf("store: scan source: %w", err)
		}
		src.Enabled = enabled != 0
		if src.LastSyncAt, err = parseOptTime(lastSync); err != nil {
			return nil, fmt.Errorf("source %q last_sync_at: %w", src.Name, err)
		}
		t, err := time.Parse(time.RFC3339Nano, created.String)
		if err != nil {
			return nil, fmt.Errorf("store: parse source time %q: %w", created.String, err)
		}
		src.CreatedAt = t.UTC()
		out = append(out, src)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list sources: %w", err)
	}
	return out, nil
}

// lastSyncsSQL reads the last finished run of each source. The subquery reads one entry of
// idx_sync_runs_source_finished per source. A window function here reads every run, and
// sync_runs keeps growing (issue #115).
const lastSyncsSQL = `SELECT r.source_id, r.finished_at, r.status
	 FROM sources s JOIN sync_runs r ON r.id = (
		SELECT x.id FROM sync_runs x WHERE x.source_id = s.id AND x.finished_at IS NOT NULL
		ORDER BY x.finished_at DESC, x.id DESC LIMIT 1)`

// lastSyncRunsSQL picks the same runs as lastSyncsSQL and reads more columns.
const lastSyncRunsSQL = `SELECT r.id, r.source_id, r.started_at, r.finished_at, r.status, r.items_new,
		r.cards_created, COALESCE(r.error, ''), r.segments_new, r.parse_errors
	 FROM sources s JOIN sync_runs r ON r.id = (
		SELECT x.id FROM sync_runs x WHERE x.source_id = s.id AND x.finished_at IS NOT NULL
		ORDER BY x.finished_at DESC, x.id DESC LIMIT 1)`

// LastSyncs returns the last finished sync run per source ID. A source with no
// finished run has no entry.
//
// @created-by T013
// @spec FR-004
func (s *Store) LastSyncs(ctx context.Context) (map[int64]LastSync, error) {
	rows, err := s.db.QueryContext(ctx, lastSyncsSQL)
	if err != nil {
		return nil, fmt.Errorf("store: last syncs: %w", err)
	}
	defer func() { _ = rows.Close() }()

	out := map[int64]LastSync{}
	for rows.Next() {
		var (
			id       int64
			finished string
			ls       LastSync
		)
		if err := rows.Scan(&id, &finished, &ls.Status); err != nil {
			return nil, fmt.Errorf("store: scan last sync: %w", err)
		}
		if err := parseTimes([]timePair{{&ls.FinishedAt, finished}}); err != nil {
			return nil, err
		}
		out[id] = ls
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: last syncs: %w", err)
	}
	return out, nil
}

// LastSyncRuns returns the last finished sync run per source ID with its start
// time, counters and error text. A source with no finished run has no entry. It
// picks the same run as LastSyncs and works on read-only stores.
//
// The error text is returned as stored. The scheduler stores only fixed safe
// messages (safeErrorText: the error kind and a constant safe text, or the Go
// type name), so the reader does not redact it. safeErrorText does not redact
// or cut the text itself.
//
// @created-by T041
// @spec FR-016
func (s *Store) LastSyncRuns(ctx context.Context) (map[int64]SyncRun, error) {
	rows, err := s.db.QueryContext(ctx, lastSyncRunsSQL)
	if err != nil {
		return nil, fmt.Errorf("store: last sync runs: %w", err)
	}
	defer func() { _ = rows.Close() }()

	out := map[int64]SyncRun{}
	for rows.Next() {
		var (
			r                 SyncRun
			started, finishTx string
		)
		if err := rows.Scan(&r.ID, &r.SourceID, &started, &finishTx, &r.Status, &r.ItemsNew,
			&r.CardsCreated, &r.Error, &r.SegmentsNew, &r.ParseErrors); err != nil {
			return nil, fmt.Errorf("store: scan last sync run: %w", err)
		}
		var finished time.Time
		if err := parseTimes([]timePair{{&r.StartedAt, started}, {&finished, finishTx}}); err != nil {
			return nil, err
		}
		r.FinishedAt = &finished
		out[r.SourceID] = r
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: last sync runs: %w", err)
	}
	return out, nil
}

// statusSQL reads the queue and card counters.
const statusSQL = `SELECT queue_pending, queue_failed, cards_total, cost_total_usd, last_sync_at FROM v_status`

// Status returns the queue and card counters from v_status.
//
// @created-by T013
// @spec FR-004
func (s *Store) Status(ctx context.Context) (StatusCounts, error) {
	var (
		st       StatusCounts
		lastSync sql.NullString
	)
	err := s.db.QueryRowContext(ctx, statusSQL).
		Scan(&st.QueuePending, &st.QueueFailed, &st.CardsTotal, &st.CostTotalUSD, &lastSync)
	if err != nil {
		return StatusCounts{}, fmt.Errorf("store: status: %w", err)
	}
	if st.LastSyncAt, err = parseOptTime(lastSync); err != nil {
		return StatusCounts{}, fmt.Errorf("status last_sync_at: %w", err)
	}
	return st, nil
}

// RequeueProcessing moves all "processing" segments back to "pending" and returns
// how many it moved. It returns ErrReadOnly in ReadOnly mode.
//
// @created-by T013
// @spec FR-016
func (s *Store) RequeueProcessing(ctx context.Context) (int64, error) {
	if s.mode == ReadOnly {
		return 0, ErrReadOnly
	}
	res, err := s.db.ExecContext(ctx,
		`UPDATE segments SET status = 'pending' WHERE status = 'processing'`)
	if err != nil {
		return 0, fmt.Errorf("store: requeue processing: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("store: requeue processing: %w", err)
	}
	return n, nil
}
