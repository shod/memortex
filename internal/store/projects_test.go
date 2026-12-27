package store

import (
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"sync"
	"testing"
	"time"
)

// openProjectsStore opens a fresh ReadWrite store for project tests.
//
// @created-by T011
func openProjectsStore(t *testing.T) *Store {
	t.Helper()
	s, err := Open(t.Context(), filepath.Join(t.TempDir(), "brain.sqlite"), ReadWrite, testInstance())
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

// TestUpsertProjectInsertsAndGets checks that a new project round-trips by slug.
//
// @created-by T011
// @spec FR-007
func TestUpsertProjectInsertsAndGets(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)

	id, err := s.UpsertProject(ctx, Project{
		Slug: "scribe", Name: "Scribe", LocalPath: `C:\Projects\scribe`,
		RepoURL: "https://example.com/scribe.git", Aliases: "sailo, scribe-app",
	})
	if err != nil {
		t.Fatalf("UpsertProject: %v", err)
	}
	if id <= 0 {
		t.Fatalf("id = %d, want > 0", id)
	}

	got, err := s.GetProjectBySlug(ctx, "scribe")
	if err != nil {
		t.Fatalf("GetProjectBySlug: %v", err)
	}
	if got.ID != id || got.Slug != "scribe" || got.Name != "Scribe" ||
		got.Namespace != "personal" || got.LocalPath != `C:\Projects\scribe` ||
		got.RepoURL != "https://example.com/scribe.git" || got.Aliases != "sailo, scribe-app" {
		t.Errorf("unexpected project: %+v", got)
	}
	if got.CreatedAt.IsZero() {
		t.Error("CreatedAt is zero")
	}
}

// TestUpsertProjectSameSlugUpdates checks that the slug is unique and the ID is stable.
//
// @created-by T011
// @spec FR-007
func TestUpsertProjectSameSlugUpdates(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)

	id1, err := s.UpsertProject(ctx, Project{Slug: "lumen", Name: "Lumen"})
	if err != nil {
		t.Fatalf("first upsert: %v", err)
	}
	id2, err := s.UpsertProject(ctx, Project{
		Slug: "lumen", Name: "Lumen 2", Namespace: "work", LocalPath: "/p/lumen",
	})
	if err != nil {
		t.Fatalf("second upsert: %v", err)
	}
	if id1 != id2 {
		t.Errorf("ID changed: %d -> %d", id1, id2)
	}

	got, err := s.GetProjectBySlug(ctx, "lumen")
	if err != nil {
		t.Fatalf("GetProjectBySlug: %v", err)
	}
	if got.Name != "Lumen 2" || got.Namespace != "work" || got.LocalPath != "/p/lumen" {
		t.Errorf("project not updated: %+v", got)
	}
	list, err := s.ListProjects(ctx)
	if err != nil {
		t.Fatalf("ListProjects: %v", err)
	}
	if len(list) != 1 {
		t.Errorf("len = %d, want 1", len(list))
	}
}

// TestUpsertProjectValidation checks that an empty slug or name is rejected.
//
// @created-by T011
func TestUpsertProjectValidation(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)

	for _, p := range []Project{{Slug: "", Name: "x"}, {Slug: "x", Name: "  "}} {
		if _, err := s.UpsertProject(ctx, p); !errors.Is(err, ErrInvalidProject) {
			t.Errorf("UpsertProject(%+v) error = %v, want ErrInvalidProject", p, err)
		}
	}
}

// TestUpsertProjectReadOnly checks that a read-only store rejects writes.
//
// @created-by T011
func TestUpsertProjectReadOnly(t *testing.T) {
	s := openProjectsStore(t)
	s.mode = ReadOnly

	if _, err := s.UpsertProject(t.Context(), Project{Slug: "a", Name: "A"}); !errors.Is(err, ErrReadOnly) {
		t.Errorf("error = %v, want ErrReadOnly", err)
	}
}

// TestGetProjectBySlugNotFound checks the ErrNotFound result for an unknown slug.
//
// @created-by T011
func TestGetProjectBySlugNotFound(t *testing.T) {
	s := openProjectsStore(t)

	if _, err := s.GetProjectBySlug(t.Context(), "missing"); !errors.Is(err, ErrNotFound) {
		t.Errorf("error = %v, want ErrNotFound", err)
	}
}

// TestListProjectsOrderedBySlug checks the list order and the empty list.
//
// @created-by T011
func TestListProjectsOrderedBySlug(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)

	empty, err := s.ListProjects(ctx)
	if err != nil {
		t.Fatalf("ListProjects empty: %v", err)
	}
	if len(empty) != 0 {
		t.Fatalf("len = %d, want 0", len(empty))
	}

	for _, slug := range []string{"tripbot", "scribe", "lumen"} {
		if _, err := s.UpsertProject(ctx, Project{Slug: slug, Name: slug}); err != nil {
			t.Fatalf("upsert %s: %v", slug, err)
		}
	}
	list, err := s.ListProjects(ctx)
	if err != nil {
		t.Fatalf("ListProjects: %v", err)
	}
	want := []string{"lumen", "scribe", "tripbot"}
	if len(list) != len(want) {
		t.Fatalf("len = %d, want %d", len(list), len(want))
	}
	for i, p := range list {
		if p.Slug != want[i] {
			t.Errorf("list[%d].Slug = %q, want %q", i, p.Slug, want[i])
		}
	}
}

// TestEnsureProjectCreates checks that a new project is stored with its name, path and namespace.
//
// @created-by T004
// @spec FR-007
func TestEnsureProjectCreates(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)

	id, err := s.EnsureProject(ctx, Project{Slug: "scribe", Name: "Scribe", LocalPath: `C:\Projects\Scribe`})
	if err != nil {
		t.Fatalf("EnsureProject: %v", err)
	}
	if id <= 0 {
		t.Fatalf("id = %d, want > 0", id)
	}
	got, err := s.GetProjectBySlug(ctx, "scribe")
	if err != nil {
		t.Fatalf("GetProjectBySlug: %v", err)
	}
	if got.ID != id || got.Name != "Scribe" || got.LocalPath != `C:\Projects\Scribe` || got.Namespace != "personal" {
		t.Errorf("unexpected project: %+v", got)
	}
}

// TestEnsureProjectKeepsFirstNameAndPath checks that a second call returns the same ID
// and never changes name or local_path (research R9).
//
// @created-by T004
// @spec FR-007
func TestEnsureProjectKeepsFirstNameAndPath(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)

	first, err := s.EnsureProject(ctx, Project{Slug: "scribe", Name: "Scribe", LocalPath: `C:\a\Scribe`})
	if err != nil {
		t.Fatalf("first EnsureProject: %v", err)
	}
	second, err := s.EnsureProject(ctx, Project{Slug: "scribe", Name: "SCRIBE", LocalPath: `D:\b\SCRIBE`})
	if err != nil {
		t.Fatalf("second EnsureProject: %v", err)
	}
	if second != first {
		t.Errorf("second id = %d, want %d", second, first)
	}
	got, err := s.GetProjectBySlug(ctx, "scribe")
	if err != nil {
		t.Fatalf("GetProjectBySlug: %v", err)
	}
	if got.Name != "Scribe" || got.LocalPath != `C:\a\Scribe` {
		t.Errorf("name/path changed: %+v", got)
	}
}

// TestEnsureProjectConcurrent checks that two goroutines with the same slug get one ID and one row.
//
// @created-by T004
// @spec FR-007
func TestEnsureProjectConcurrent(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)

	const workers = 2
	var (
		wg   sync.WaitGroup
		ids  [workers]int64
		errs [workers]error
	)
	for i := range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ids[i], errs[i] = s.EnsureProject(ctx, Project{Slug: "lumen", Name: "Lumen"})
		}()
	}
	wg.Wait()

	for i, err := range errs {
		if err != nil {
			t.Fatalf("worker %d: %v", i, err)
		}
	}
	if ids[0] <= 0 || ids[0] != ids[1] {
		t.Errorf("ids = %v, want the same positive ID", ids)
	}
	list, err := s.ListProjects(ctx)
	if err != nil {
		t.Fatalf("ListProjects: %v", err)
	}
	if len(list) != 1 {
		t.Errorf("projects = %d, want 1", len(list))
	}
}

// TestEnsureProjectValidation checks that an empty slug or name returns ErrInvalidProject.
//
// @created-by T004
func TestEnsureProjectValidation(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)

	for _, p := range []Project{{Slug: "", Name: "x"}, {Slug: "x", Name: "  "}, {Slug: " ", Name: "x"}} {
		if _, err := s.EnsureProject(ctx, p); !errors.Is(err, ErrInvalidProject) {
			t.Errorf("EnsureProject(%+v) error = %v, want ErrInvalidProject", p, err)
		}
	}
}

// TestEnsureProjectReadOnly checks that a read-only store returns ErrReadOnly.
//
// @created-by T004
func TestEnsureProjectReadOnly(t *testing.T) {
	s := openProjectsStore(t)
	s.mode = ReadOnly

	if _, err := s.EnsureProject(t.Context(), Project{Slug: "a", Name: "A"}); !errors.Is(err, ErrReadOnly) {
		t.Errorf("error = %v, want ErrReadOnly", err)
	}
}

// TestEnsureProjectSlugIgnoresCase checks that the store lower-cases the slug before insert
// and lookup, so the "slug is lower case" invariant always holds and a slug that differs
// only by case is never accepted as a new project.
//
// @created-by T004
// @spec FR-007
func TestEnsureProjectSlugIgnoresCase(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)

	lower, err := s.EnsureProject(ctx, Project{Slug: "scribe", Name: "Scribe"})
	if err != nil {
		t.Fatalf("EnsureProject lower: %v", err)
	}
	upper, err := s.EnsureProject(ctx, Project{Slug: "Scribe", Name: "SCRIBE"})
	if err != nil {
		t.Fatalf("EnsureProject upper: %v", err)
	}
	if upper != lower {
		t.Errorf("upper-case slug id = %d, want %d", upper, lower)
	}
	var n int
	if err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM projects WHERE lower(slug) = 'scribe'`).Scan(&n); err != nil {
		t.Fatalf("count: %v", err)
	}
	if n != 1 {
		t.Errorf("rows = %d, want 1", n)
	}
	got, err := s.GetProjectBySlug(ctx, "scribe")
	if err != nil {
		t.Fatalf("GetProjectBySlug: %v", err)
	}
	if got.Name != "Scribe" {
		t.Errorf("name = %q, want first name Scribe", got.Name)
	}
}

// seedProjectCards creates one card per entry of slugs, each in the given namespace.
// The project is created in the same namespace when it does not exist.
// Tests in package store cannot import storetest (import cycle), so this seeds directly.
//
// @created-by T002
func seedProjectCards(t *testing.T, s *Store, namespace string, slugs ...string) {
	t.Helper()
	ctx := t.Context()
	srcID, err := s.UpsertSource(ctx, Source{Kind: "manual", Name: "projects-test", Enabled: true})
	if err != nil {
		t.Fatalf("UpsertSource: %v", err)
	}
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for i, slug := range slugs {
		pid, err := s.UpsertProject(ctx, Project{Slug: slug, Name: slug, Namespace: namespace})
		if err != nil {
			t.Fatalf("UpsertProject %q: %v", slug, err)
		}
		itemID, err := s.CreateItem(ctx, Item{
			SourceID: srcID, ExternalID: fmt.Sprintf("%s-%s-%d", namespace, slug, i), Kind: "note",
			ProjectID: &pid, OccurredAt: at,
		})
		if err != nil {
			t.Fatalf("CreateItem: %v", err)
		}
		if _, err := s.CreateCard(ctx, Card{
			ItemID: itemID, Seq: 1, ProjectID: &pid, Namespace: namespace, Type: "note",
			Title: "card " + slug, Summary: "summary", Importance: 1, OccurredAt: at,
		}); err != nil {
			t.Fatalf("CreateCard: %v", err)
		}
	}
}

// TestProjectsWithCardsSortedAndSkipsEmpty checks 12 projects with cards come back in
// byte order and a project with no card is not returned.
//
// @created-by T002
// @spec FR-001
func TestProjectsWithCardsSortedAndSkipsEmpty(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	// Insert in reverse order, with several cards in some projects.
	var slugs, want []string
	for i := 12; i >= 1; i-- {
		slug := fmt.Sprintf("p%02d", i)
		slugs = append(slugs, slug, slug)
		want = append([]string{slug}, want...)
	}
	seedProjectCards(t, s, "", slugs...)
	if _, err := s.UpsertProject(ctx, Project{Slug: "empty", Name: "empty"}); err != nil {
		t.Fatalf("UpsertProject: %v", err)
	}
	got, err := s.ProjectsWithCards(ctx, "")
	if err != nil {
		t.Fatalf("ProjectsWithCards: %v", err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("ProjectsWithCards = %v, want %v", got, want)
	}
}

// TestProjectsWithCardsEmptyStore checks an empty store gives an empty, non-nil slice.
//
// @created-by T002
// @spec FR-001
func TestProjectsWithCardsEmptyStore(t *testing.T) {
	s := openProjectsStore(t)
	got, err := s.ProjectsWithCards(t.Context(), "")
	if err != nil {
		t.Fatalf("ProjectsWithCards: %v", err)
	}
	if got == nil || len(got) != 0 {
		t.Errorf("ProjectsWithCards = %#v, want empty non-nil slice", got)
	}
}

// TestProjectsWithCardsNamespace checks an empty namespace means "personal" and a card
// in another namespace does not add its project.
//
// @created-by T002
// @spec FR-001
func TestProjectsWithCardsNamespace(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	seedProjectCards(t, s, "personal", "alpha")
	seedProjectCards(t, s, "work", "beta")

	for _, ns := range []string{"", "personal"} {
		got, err := s.ProjectsWithCards(ctx, ns)
		if err != nil {
			t.Fatalf("ProjectsWithCards(%q): %v", ns, err)
		}
		if want := []string{"alpha"}; !reflect.DeepEqual(got, want) {
			t.Errorf("ProjectsWithCards(%q) = %v, want %v", ns, got, want)
		}
	}
	got, err := s.ProjectsWithCards(ctx, "work")
	if err != nil {
		t.Fatalf("ProjectsWithCards(work): %v", err)
	}
	if want := []string{"beta"}; !reflect.DeepEqual(got, want) {
		t.Errorf("ProjectsWithCards(work) = %v, want %v", got, want)
	}
}

// TestProjectsWithCardsReadOnlyStore checks the read works on a ReadOnly store.
//
// @created-by T002
// @spec FR-001
func TestProjectsWithCardsReadOnlyStore(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "brain.sqlite")
	rw, err := Open(ctx, path, ReadWrite, testInstance())
	if err != nil {
		t.Fatalf("Open rw: %v", err)
	}
	seedProjectCards(t, rw, "", "beta", "alpha")
	if err := rw.Close(); err != nil {
		t.Fatalf("Close rw: %v", err)
	}
	ro, err := Open(ctx, path, ReadOnly)
	if err != nil {
		t.Fatalf("Open ro: %v", err)
	}
	t.Cleanup(func() { _ = ro.Close() })
	got, err := ro.ProjectsWithCards(ctx, "")
	if err != nil {
		t.Fatalf("ProjectsWithCards: %v", err)
	}
	if want := []string{"alpha", "beta"}; !reflect.DeepEqual(got, want) {
		t.Errorf("ProjectsWithCards = %v, want %v", got, want)
	}
}
