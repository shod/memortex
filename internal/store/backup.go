package store

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// backupsToKeep is the number of newest backups kept per store (research R6).
const backupsToKeep = 3

// backupStamp is the UTC time layout used in backup file names.
const backupStamp = "20060102T150405"

// dbFilePath returns the file of the main database, or "" for an in-memory one.
//
// @created-by T025
func dbFilePath(ctx context.Context, db *sql.DB) (string, error) {
	rows, err := db.QueryContext(ctx, "PRAGMA database_list")
	if err != nil {
		return "", fmt.Errorf("read database_list: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var seq int
		var name, file string
		if err := rows.Scan(&seq, &name, &file); err != nil {
			return "", fmt.Errorf("scan database_list: %w", err)
		}
		if name == "main" {
			return file, nil
		}
	}
	if err := rows.Err(); err != nil {
		return "", fmt.Errorf("read database_list: %w", err)
	}
	return "", nil
}

// backupBeforeUpgrade writes a consistent copy of the database with VACUUM INTO
// and then rotates old copies. The file name is
// <db file name>.v<old>.<UTC yyyymmddThhmmss>.bak in the database folder.
// Any error means the caller must not migrate.
//
// @created-by T025
// @spec FR-005
// @spec FR-005a
func backupBeforeUpgrade(ctx context.Context, db *sql.DB, oldVersion int, now time.Time, logger *slog.Logger) error {
	return backupWithTag(ctx, db, oldVersion, "", now, logger)
}

// backupWithTag is backupBeforeUpgrade with an optional tag in the file name:
// <db file name>.v<old>.<tag>.<UTC yyyymmddThhmmss>.bak. A module track uses its name as the tag,
// so two tracks that back up in the same second write two files.
//
// @created-by T011 (044)
func backupWithTag(ctx context.Context, db *sql.DB, oldVersion int, tag string, now time.Time, logger *slog.Logger) error {
	file, err := dbFilePath(ctx, db)
	if err != nil {
		return fmt.Errorf("backup: %w", err)
	}
	if file == "" {
		return nil // in-memory database: nothing to copy
	}
	dir, base := filepath.Dir(file), filepath.Base(file)
	stamp := now.UTC().Format(backupStamp)
	if tag != "" {
		stamp = backupTagPart(tag) + "." + stamp
	}
	target := filepath.Join(dir, fmt.Sprintf("%s.v%d.%s.bak", base, oldVersion, stamp))
	// The VACUUM INTO file name is an expression, so it can be a bound parameter.
	if _, err := db.ExecContext(ctx, "VACUUM INTO ?", target); err != nil {
		return fmt.Errorf("backup %s: %w", target, err)
	}
	if err := rotateBackups(dir, base); err != nil {
		// The new backup exists, so the upgrade stays safe; report and go on.
		logger.Warn("store: backup rotation failed", "dir", dir, "error", err)
	}
	return nil
}

// rotateBackups keeps the newest backupsToKeep files of this store, sorted by name.
//
// @created-by T025
// @spec FR-005a
func rotateBackups(dir, base string) error {
	matches, err := filepath.Glob(filepath.Join(dir, escapeGlob(base)+".v*.bak"))
	if err != nil {
		return fmt.Errorf("list backups: %w", err)
	}
	sort.Strings(matches)
	for len(matches) > backupsToKeep {
		if err := os.Remove(matches[0]); err != nil {
			return fmt.Errorf("remove old backup: %w", err)
		}
		matches = matches[1:]
	}
	return nil
}

// escapeGlob escapes glob meta characters in a literal file name.
//
// @created-by T025
func escapeGlob(s string) string {
	return strings.NewReplacer(`\`, `\`, "*", `\*`, "?", `\?`, "[", `\[`).Replace(s)
}

// backupTagPart keeps letters, digits, '_' and '-' so a tag is safe in a file name.
//
// @created-by T011 (044)
func backupTagPart(tag string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '_', r == '-':
			return r
		}
		return '_'
	}, tag)
}
