package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"time"
)

// BackfillOptions controls one backfill run.
//
// @created-by T010
// @spec FR-006
type BackfillOptions struct {
	Rules  ProjectRules     // project rules; a session started in Rules.Home gets no project
	DryRun bool             // count only: no backup, no write
	Now    func() time.Time // clock for the backup file name; nil means time.Now
}

// BackfillReport is the result of one backfill run.
//
// @created-by T010
// @spec FR-006
type BackfillReport struct {
	ProjectsCreated int
	ItemsLinked     int
	CardsLinked     int
	ItemsSkipped    int
	BackupPath      string // empty when no backup was made
}

// backfillFailAfter is a test seam. When it is not nil, the backfill calls it inside
// the transaction after each linked item with the number of items linked so far.
// commit is false in the counting pass and true in the pass that writes.
// A non-nil error aborts the run and rolls the transaction back.
//
// @created-by T010
// @modified-by review-phase-4
var backfillFailAfter func(n int, commit bool) error

// BackfillProjects links items and cards that have no project (research R7, R8).
// It counts the work in a transaction that is rolled back. A real run with work
// writes a VACUUM INTO copy first and stops when the copy fails. It then repeats
// the work in one transaction. A dry run only counts.
//
// @created-by T010
// @modified-by T012
// @spec FR-006
// @spec FR-007
func (s *Store) BackfillProjects(ctx context.Context, opts BackfillOptions) (BackfillReport, error) {
	if s.mode == ReadOnly {
		return BackfillReport{}, ErrReadOnly
	}
	rep, err := s.backfillPass(ctx, opts.Rules, false)
	if err != nil {
		return BackfillReport{}, err
	}
	if opts.DryRun || rep.ProjectsCreated+rep.ItemsLinked+rep.CardsLinked == 0 {
		return rep, nil
	}

	now := time.Now
	if opts.Now != nil {
		now = opts.Now
	}
	backup, err := s.backupBeforeBackfill(ctx, now())
	if err != nil {
		return BackfillReport{}, err
	}

	rep, err = s.backfillPass(ctx, opts.Rules, true)
	if err != nil {
		return BackfillReport{}, err
	}
	rep.BackupPath = backup
	return rep, nil
}

// backfillRow is one item row that has no project.
//
// @created-by T012
type backfillRow struct {
	id   int64
	meta string
}

// backfillMeta is the part of items.meta_json the backfill reads.
//
// @created-by T012
type backfillMeta struct {
	Cwd         string `json:"cwd"`
	CwdExcluded string `json:"cwd_excluded"`
}

// backfillPass runs the backfill in one transaction. It commits only when commit is true.
//
// @created-by T012
// @spec FR-004
// @spec FR-006
func (s *Store) backfillPass(ctx context.Context, rules ProjectRules, commit bool) (BackfillReport, error) {
	var rep BackfillReport
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return rep, fmt.Errorf("store: backfill: begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	rows, err := readBackfillRows(ctx, tx)
	if err != nil {
		return rep, err
	}
	ids := map[string]int64{} // slug -> project ID, resolved in this pass
	for _, r := range rows {
		var m backfillMeta
		// A broken meta_json counts as no cwd.
		if json.Unmarshal([]byte(r.meta), &m) != nil || m.CwdExcluded == "true" {
			rep.ItemsSkipped++
			continue
		}
		ref, ok := ProjectFromCwd(m.Cwd, rules)
		if !ok {
			rep.ItemsSkipped++
			continue
		}
		pid, known := ids[ref.Slug]
		if !known {
			var created bool
			pid, created, err = ensureProjectTx(ctx, tx, ref.Slug, ref.Name, ref.Path)
			if err != nil {
				return rep, err
			}
			ids[ref.Slug] = pid
			if created {
				rep.ProjectsCreated++
			}
		}
		res, err := tx.ExecContext(ctx,
			`UPDATE items SET project_id = ? WHERE id = ? AND project_id IS NULL`, pid, r.id)
		if err != nil {
			return rep, fmt.Errorf("store: backfill: link item %d: %w", r.id, err)
		}
		if n, _ := res.RowsAffected(); n > 0 {
			rep.ItemsLinked++
		}
		if backfillFailAfter != nil {
			if err := backfillFailAfter(rep.ItemsLinked, commit); err != nil {
				return rep, fmt.Errorf("store: backfill: %w", err)
			}
		}
	}

	res, err := tx.ExecContext(ctx,
		`UPDATE cards SET project_id = (SELECT project_id FROM items WHERE items.id = cards.item_id)
		 WHERE project_id IS NULL
		   AND item_id IN (SELECT id FROM items WHERE project_id IS NOT NULL)
		   AND (? = '' OR origin IS NULL OR origin = ?)`, s.instanceID, s.instanceID)
	if err != nil {
		return rep, fmt.Errorf("store: backfill: link cards: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return rep, fmt.Errorf("store: backfill: count cards: %w", err)
	}
	rep.CardsLinked = int(n)

	if !commit {
		return rep, nil
	}
	if err := tx.Commit(); err != nil {
		return BackfillReport{}, fmt.Errorf("store: backfill: commit: %w", err)
	}
	return rep, nil
}

// readBackfillRows returns the items without a project, oldest first.
//
// @created-by T012
func readBackfillRows(ctx context.Context, tx *sql.Tx) ([]backfillRow, error) {
	rows, err := tx.QueryContext(ctx,
		`SELECT id, COALESCE(meta_json, '') FROM items
		 WHERE project_id IS NULL ORDER BY started_at, id`)
	if err != nil {
		return nil, fmt.Errorf("store: backfill: read items: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []backfillRow
	for rows.Next() {
		var r backfillRow
		if err := rows.Scan(&r.id, &r.meta); err != nil {
			return nil, fmt.Errorf("store: backfill: scan item: %w", err)
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: backfill: read items: %w", err)
	}
	return out, nil
}

// ensureProjectTx creates the project when missing and returns its ID. An existing
// project is not changed. created is true when this call inserted the row.
//
// @created-by T012
// @spec FR-007
func ensureProjectTx(ctx context.Context, tx *sql.Tx, slug, name, localPath string) (id int64, created bool, err error) {
	res, err := tx.ExecContext(ctx,
		`INSERT INTO projects(slug, name, namespace, local_path)
		 VALUES (?, ?, ?, NULLIF(?, ''))
		 ON CONFLICT(slug) DO NOTHING`,
		slug, name, defaultNamespace, localPath)
	if err != nil {
		return 0, false, fmt.Errorf("store: backfill: create project %q: %w", slug, err)
	}
	n, _ := res.RowsAffected()
	if err := tx.QueryRowContext(ctx,
		`SELECT id FROM projects WHERE slug = ?`, slug).Scan(&id); err != nil {
		return 0, false, fmt.Errorf("store: backfill: lookup project %q: %w", slug, err)
	}
	return id, n > 0, nil
}

// backupBeforeBackfill writes a VACUUM INTO copy named
// <db file name>.pre-projects.<UTC stamp>.bak in the database folder and keeps the
// newest backupsToKeep copies of this kind. It returns "" for an in-memory database.
//
// @created-by T012
// @spec FR-007
func (s *Store) backupBeforeBackfill(ctx context.Context, now time.Time) (string, error) {
	file, err := dbFilePath(ctx, s.db)
	if err != nil {
		return "", fmt.Errorf("store: backfill backup: %w", err)
	}
	if file == "" {
		return "", nil
	}
	dir, base := filepath.Dir(file), filepath.Base(file)
	target := filepath.Join(dir, fmt.Sprintf("%s.pre-projects.%s.bak", base, now.UTC().Format(backupStamp)))
	if _, err := s.db.ExecContext(ctx, "VACUUM INTO ?", target); err != nil {
		return "", fmt.Errorf("store: backfill backup %s: %w", target, err)
	}
	// A rotation error is not fatal: the new copy exists and the run goes on.
	_ = rotatePreProjectsBackups(dir, base)
	return target, nil
}

// rotatePreProjectsBackups keeps the newest backupsToKeep .pre-projects. copies.
//
// @created-by T012
// @spec FR-007
func rotatePreProjectsBackups(dir, base string) error {
	matches, err := filepath.Glob(filepath.Join(dir, escapeGlob(base)+".pre-projects.*.bak"))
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
