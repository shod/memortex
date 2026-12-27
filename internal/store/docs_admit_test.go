package store

import (
	"errors"
	"testing"
)

// admitFixture opens a store with a markdown source and its folder row, both still personal.
//
// @created-by T028
func admitFixture(t *testing.T) (*Store, int64) {
	t.Helper()
	ctx := t.Context()
	s := openScopeStore(t)
	src, err := s.UpsertSource(ctx, Source{Kind: "markdown", Name: "md", Enabled: true})
	if err != nil {
		t.Fatalf("UpsertSource: %v", err)
	}
	if _, err := s.UpsertScopeFolder(ctx, src, "/docs"); err != nil {
		t.Fatalf("UpsertScopeFolder: %v", err)
	}
	return s, src
}

// TestApplyDocUpdateAdmittedStoresTeam checks that the admitted write stores the item, its
// segments, the repository row and the folder row with scope team and the reason, in one write,
// and that it leaves one scope_changes row for each row that changed.
//
// @created-by T028
// @spec FR-019
func TestApplyDocUpdateAdmittedStoresTeam(t *testing.T) {
	ctx := t.Context()
	s, src := admitFixture(t)
	u := testDocUpdate(src, "alpha text", "beta text")
	u.RepoRoot, u.Origin = "/w/a", "github.com/acme/a"

	res, err := s.ApplyDocUpdateAdmitted(ctx, u, "pattern github.com/acme/*")
	if err != nil {
		t.Fatalf("ApplyDocUpdateAdmitted: %v", err)
	}
	if res.Added != 2 {
		t.Fatalf("Added = %d, want 2", res.Added)
	}
	if got := scopeOf(ctx, t, s, "items", res.ItemID); got != "team" {
		t.Errorf("item scope = %q, want team", got)
	}
	if n := scopeCount(ctx, t, s,
		`SELECT COUNT(*) FROM segments WHERE item_id = ? AND scope = 'team'`, res.ItemID); n != 2 {
		t.Errorf("team segments = %d, want 2", n)
	}
	var repoScope, repoReason, folderScope, folderReason string
	if err := s.db.QueryRowContext(ctx,
		`SELECT scope, reason FROM scope_repos WHERE root_path = '/w/a'`).Scan(&repoScope, &repoReason); err != nil {
		t.Fatalf("read repo: %v", err)
	}
	if err := s.db.QueryRowContext(ctx,
		`SELECT scope, reason FROM scope_folders WHERE root_path = '/docs'`).Scan(&folderScope, &folderReason); err != nil {
		t.Fatalf("read folder: %v", err)
	}
	if repoScope != "team" || repoReason != "pattern github.com/acme/*" {
		t.Errorf("repo = %q / %q, want team / the rule", repoScope, repoReason)
	}
	if folderScope != "team" || folderReason != "pattern github.com/acme/*" {
		t.Errorf("folder = %q / %q, want team / the rule", folderScope, folderReason)
	}
	if n := scopeCount(ctx, t, s, `SELECT COUNT(*) FROM scope_changes WHERE new_scope = 'team'`); n != 2 {
		t.Errorf("scope_changes rows = %d, want 2 (repo and folder)", n)
	}
	if n := scopeCount(ctx, t, s, `SELECT COUNT(*) FROM scope_changes WHERE source_key = 'github.com/acme/a'`); n != 1 {
		t.Errorf("scope_changes rows with the origin as key = %d, want 1", n)
	}

	// A second admitted write of the same source changes no scope and adds no scope_changes row.
	u2 := testDocUpdate(src, "alpha text", "beta text")
	u2.ExternalID = res.ExternalID
	u2.RepoRoot, u2.Origin = "/w/a", "github.com/acme/a"
	if _, err := s.ApplyDocUpdateAdmitted(ctx, u2, "pattern github.com/acme/*"); err != nil {
		t.Fatalf("second ApplyDocUpdateAdmitted: %v", err)
	}
	if n := scopeCount(ctx, t, s, `SELECT COUNT(*) FROM scope_changes`); n != 2 {
		t.Errorf("scope_changes rows after the second write = %d, want 2", n)
	}
}

// TestApplyDocUpdatePlainStaysPersonal checks that the plain write does not admit anything.
//
// @created-by T028
// @spec FR-019
func TestApplyDocUpdatePlainStaysPersonal(t *testing.T) {
	ctx := t.Context()
	s, src := admitFixture(t)
	res := applyDoc(ctx, t, s, testDocUpdate(src, "alpha text"))
	if got := scopeOf(ctx, t, s, "items", res.ItemID); got != "personal" {
		t.Errorf("item scope = %q, want personal", got)
	}
	if n := scopeCount(ctx, t, s, `SELECT COUNT(*) FROM scope_folders WHERE scope = 'team'`); n != 0 {
		t.Errorf("team folders = %d, want 0", n)
	}
}

// TestApplyDocUpdateAdmittedNeedsReason checks that an empty reason is refused and nothing is
// written.
//
// @created-by T028
// @spec FR-019
func TestApplyDocUpdateAdmittedNeedsReason(t *testing.T) {
	ctx := t.Context()
	s, src := admitFixture(t)
	_, err := s.ApplyDocUpdateAdmitted(ctx, testDocUpdate(src, "alpha text"), "  ")
	if !errors.Is(err, ErrInvalidSource) {
		t.Fatalf("error = %v, want ErrInvalidSource", err)
	}
	if n := scopeCount(ctx, t, s, `SELECT COUNT(*) FROM items`); n != 0 {
		t.Errorf("items = %d, want 0 after a refused write", n)
	}
}

// TestRecordScopeDeletion checks the public audit write: the row, the store clock and the
// read-only refusal.
//
// @created-by T028
// @spec FR-024
func TestRecordScopeDeletion(t *testing.T) {
	ctx := t.Context()
	s := openScopeStore(t)
	want := PurgedSource{Kind: "repo", Key: "github.com/acme/x", Reason: "no match", Items: 3, Cards: 7}
	if err := s.RecordScopeDeletion(ctx, want); err != nil {
		t.Fatalf("RecordScopeDeletion: %v", err)
	}
	got := purgeDeletions(ctx, t, s)
	if len(got) != 1 || got[0] != want {
		t.Errorf("scope_deletions = %+v, want [%+v]", got, want)
	}
	if n := scopeCount(ctx, t, s,
		`SELECT COUNT(*) FROM scope_deletions WHERE deleted_at = '2026-11-27T12:00:00Z'`); n != 1 {
		t.Errorf("rows with the store clock = %d, want 1", n)
	}
	if err := s.RecordScopeDeletion(ctx, PurgedSource{Kind: "bad", Key: "k", Reason: "r"}); err == nil {
		t.Error("RecordScopeDeletion with an unknown kind succeeded; want the CHECK error")
	}
}
