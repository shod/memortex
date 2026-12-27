package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
)

// upsertSettingSQL stores one setting, replacing any previous value.
//
// @created-by T054
const upsertSettingSQL = `INSERT INTO settings(key, value) VALUES (?, ?)
	 ON CONFLICT(key) DO UPDATE SET value = excluded.value`

// GetSetting returns the value for key and whether the key exists.
// It reads the database on every call; there is no cache.
//
// @created-by T029
// @modified-by T030
// @spec FR-018, FR-019
func (s *Store) GetSetting(ctx context.Context, key string) (string, bool, error) {
	var value string
	err := s.db.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = ?`, key).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("store: get setting %q: %w", key, err)
	}
	return value, true, nil
}

// SetSetting stores value under key, replacing any previous value.
//
// @created-by T029
// @modified-by T030
// @modified-by T054
// @spec FR-018, FR-019
func (s *Store) SetSetting(ctx context.Context, key, value string) error {
	if s.mode == ReadOnly {
		return ErrReadOnly
	}
	_, err := s.db.ExecContext(ctx, upsertSettingSQL, key, value)
	if err != nil {
		return fmt.Errorf("store: set setting %q: %w", key, err)
	}
	return nil
}

// SetSettings writes all pairs in one transaction (ReadWrite only): either every pair is
// stored or none. An empty map is a no-op. Keys are written in sorted order so the write
// order is stable.
//
// @created-by T047
// @modified-by T054
// @spec FR-018, FR-019
func (s *Store) SetSettings(ctx context.Context, values map[string]string) error {
	if s.mode == ReadOnly {
		return ErrReadOnly
	}
	if len(values) == 0 {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: begin set settings: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	for _, key := range slices.Sorted(maps.Keys(values)) {
		if _, err := tx.ExecContext(ctx, upsertSettingSQL, key, values[key]); err != nil {
			return fmt.Errorf("store: set setting %q: %w", key, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: commit set settings: %w", err)
	}
	return nil
}

// SettingInt returns the integer setting for key. It returns def and logs a warning
// when the key is missing, not a number, or outside [lo, hi].
//
// @created-by T029
// @modified-by T030
// @spec FR-018, FR-019
func (s *Store) SettingInt(ctx context.Context, key string, def, lo, hi int) int {
	raw, ok, err := s.GetSetting(ctx, key)
	if err != nil {
		s.logger.Warn("setting unreadable, using default", "key", key, "default", def, "error", err)
		return def
	}
	if !ok {
		s.logger.Warn("setting missing, using default", "key", key, "default", def)
		return def
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		s.logger.Warn("setting is not an integer, using default", "key", key, "value", raw, "default", def)
		return def
	}
	if n < lo || n > hi {
		s.logger.Warn("setting out of range, using default",
			"key", key, "value", n, "min", lo, "max", hi, "default", def)
		return def
	}
	return n
}
