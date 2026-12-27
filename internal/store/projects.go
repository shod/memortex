package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// ErrInvalidProject is returned when a project fails validation.
//
// @created-by T011
var ErrInvalidProject = errors.New("store: invalid project")

// Project links sessions and cards to a repository or a work area.
//
// @created-by T011
// @spec FR-007
type Project struct {
	ID        int64
	Slug      string // unique, used as the search filter
	Name      string
	Namespace string // default "personal"
	LocalPath string
	RepoURL   string
	Aliases   string // comma-separated
	CreatedAt time.Time
}

// UpsertProject inserts a project or updates the one with the same slug.
// It returns the project ID, which stays the same on update.
//
// @created-by T011
// @spec FR-007
func (s *Store) UpsertProject(ctx context.Context, p Project) (int64, error) {
	if s.mode == ReadOnly {
		return 0, ErrReadOnly
	}
	if strings.TrimSpace(p.Slug) == "" {
		return 0, fmt.Errorf("%w: empty slug", ErrInvalidProject)
	}
	if strings.TrimSpace(p.Name) == "" {
		return 0, fmt.Errorf("%w: empty name", ErrInvalidProject)
	}
	if p.Namespace == "" {
		p.Namespace = defaultNamespace
	}
	var id int64
	err := s.db.QueryRowContext(ctx,
		`INSERT INTO projects(slug, name, namespace, local_path, repo_url, aliases)
		 VALUES (?, ?, ?, NULLIF(?, ''), NULLIF(?, ''), NULLIF(?, ''))
		 ON CONFLICT(slug) DO UPDATE SET
			name = excluded.name,
			namespace = excluded.namespace,
			local_path = excluded.local_path,
			repo_url = excluded.repo_url,
			aliases = excluded.aliases
		 RETURNING id`,
		p.Slug, p.Name, p.Namespace, p.LocalPath, p.RepoURL, p.Aliases).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("store: upsert project %q: %w", p.Slug, err)
	}
	return id, nil
}

// EnsureProject returns the ID of the project with the slug, creating it when missing.
// An existing project is never changed (name and local_path keep the first values).
// The store lower-cases the slug (after trimming spaces) before the insert and the lookup.
//
// @created-by T004
// @modified-by T005
// @spec FR-007
func (s *Store) EnsureProject(ctx context.Context, p Project) (int64, error) {
	if s.mode == ReadOnly {
		return 0, ErrReadOnly
	}
	slug := strings.ToLower(strings.TrimSpace(p.Slug))
	if slug == "" {
		return 0, fmt.Errorf("%w: empty slug", ErrInvalidProject)
	}
	if strings.TrimSpace(p.Name) == "" {
		return 0, fmt.Errorf("%w: empty name", ErrInvalidProject)
	}
	if p.Namespace == "" {
		p.Namespace = defaultNamespace
	}
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO projects(slug, name, namespace, local_path, repo_url, aliases)
		 VALUES (?, ?, ?, NULLIF(?, ''), NULLIF(?, ''), NULLIF(?, ''))
		 ON CONFLICT(slug) DO NOTHING`,
		slug, p.Name, p.Namespace, p.LocalPath, p.RepoURL, p.Aliases)
	if err != nil {
		return 0, fmt.Errorf("store: ensure project %q: %w", slug, err)
	}
	var id int64
	if err := s.db.QueryRowContext(ctx,
		`SELECT id FROM projects WHERE slug = ?`, slug).Scan(&id); err != nil {
		return 0, fmt.Errorf("store: ensure project %q: lookup: %w", slug, err)
	}
	return id, nil
}

// projectColumns is the column list used by every project SELECT.
//
// @created-by T011
const projectColumns = `id, slug, name, namespace, COALESCE(local_path, ''),
	COALESCE(repo_url, ''), COALESCE(aliases, ''), created_at`

// scanProject reads one row selected with projectColumns.
//
// @created-by T011
func scanProject(r scanner) (Project, error) {
	var (
		p       Project
		created string
	)
	err := r.Scan(&p.ID, &p.Slug, &p.Name, &p.Namespace, &p.LocalPath, &p.RepoURL, &p.Aliases, &created)
	if err != nil {
		return Project{}, err
	}
	t, perr := time.Parse(time.RFC3339Nano, created)
	if perr != nil {
		return Project{}, fmt.Errorf("store: parse project time %q: %w", created, perr)
	}
	p.CreatedAt = t.UTC()
	return p, nil
}

// GetProjectBySlug returns the project with the given slug or ErrNotFound.
//
// @created-by T011
// @spec FR-007
func (s *Store) GetProjectBySlug(ctx context.Context, slug string) (Project, error) {
	p, err := scanProject(s.db.QueryRowContext(ctx,
		`SELECT `+projectColumns+` FROM projects WHERE slug = ?`, slug))
	if errors.Is(err, sql.ErrNoRows) {
		return Project{}, fmt.Errorf("%w: project %q", ErrNotFound, slug)
	}
	if err != nil {
		return Project{}, fmt.Errorf("store: get project %q: %w", slug, err)
	}
	return p, nil
}

// ListProjects returns all projects ordered by slug.
//
// @created-by T011
// @spec FR-007
func (s *Store) ListProjects(ctx context.Context) ([]Project, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT `+projectColumns+` FROM projects ORDER BY slug`)
	if err != nil {
		return nil, fmt.Errorf("store: list projects: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []Project
	for rows.Next() {
		p, err := scanProject(rows)
		if err != nil {
			return nil, fmt.Errorf("store: scan project: %w", err)
		}
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list projects: %w", err)
	}
	return out, nil
}

// ListProjectsInScope returns the projects ordered by slug. With the scope "personal" or
// "team" it returns only the projects that have at least one card in that scope. An empty
// scope and "all" return every project, like ListProjects.
//
// @created-by T012
// @spec FR-016
func (s *Store) ListProjectsInScope(ctx context.Context, scope string) ([]Project, error) {
	scope = readScope(scope)
	rows, err := s.db.QueryContext(ctx,
		`SELECT `+projectColumns+` FROM projects
		 WHERE (? = '' OR EXISTS (SELECT 1 FROM cards c WHERE c.project_id = projects.id AND c.scope = ?))
		 ORDER BY slug`, scope, scope)
	if err != nil {
		return nil, fmt.Errorf("store: list projects in scope: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []Project
	for rows.Next() {
		p, err := scanProject(rows)
		if err != nil {
			return nil, fmt.Errorf("store: scan project: %w", err)
		}
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list projects in scope: %w", err)
	}
	return out, nil
}

// projectsWithCardsSQL lists the projects with a card in one namespace. The unary plus keeps
// the planner off idx_cards_ns: with that index SQLite walks all cards of the namespace again
// for each project (issue #115). Without it SQLite reads only the cards of the project.
const projectsWithCardsSQL = `SELECT p.slug FROM projects p
	 WHERE EXISTS (SELECT 1 FROM cards c WHERE c.project_id = p.id AND +c.namespace = ?)
	 ORDER BY p.slug`

// ProjectsWithCards returns the slugs of the projects that have at least one card in
// the namespace, sorted by slug in byte order. An empty namespace means "personal".
// It returns an empty, non-nil slice when no project has a card.
//
// @created-by T002
// @modified-by T003
// @spec FR-001
func (s *Store) ProjectsWithCards(ctx context.Context, namespace string) ([]string, error) {
	if namespace == "" {
		namespace = defaultNamespace
	}
	rows, err := s.db.QueryContext(ctx, projectsWithCardsSQL, namespace)
	if err != nil {
		return nil, fmt.Errorf("store: projects with cards: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []string{}
	for rows.Next() {
		var slug string
		if err := rows.Scan(&slug); err != nil {
			return nil, fmt.Errorf("store: projects with cards: %w", err)
		}
		out = append(out, slug)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: projects with cards: %w", err)
	}
	return out, nil
}
