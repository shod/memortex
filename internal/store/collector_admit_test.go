package store

import (
	"errors"
	"testing"
)

// TestApplyFileUpdateAdmittedStoresTeam checks that the admitted write stores the item and its
// segments with scope team and the repository row with the reason, also for a session without
// a repository,.
//
// @created-by T029
// @spec FR-019
func TestApplyFileUpdateAdmittedStoresTeam(t *testing.T) {
	ctx := t.Context()
	s := openScopeStore(t)
	src := seedCollectorSource(t, s)

	u := testFileUpdate(src, "/p/a.jsonl", "sess-a", 1, 2)
	u.RepoRoot, u.Origin = "/w/a", "github.com/acme/a"
	res, err := s.ApplyFileUpdateAdmitted(ctx, u, "pattern github.com/acme/*")
	if err != nil {
		t.Fatalf("ApplyFileUpdateAdmitted: %v", err)
	}
	if got := scopeOf(ctx, t, s, "items", res.ItemID); got != "team" {
		t.Errorf("item scope = %q, want team", got)
	}
	if n := scopeCount(ctx, t, s,
		`SELECT COUNT(*) FROM segments WHERE item_id = ? AND scope = 'team'`, res.ItemID); n != 2 {
		t.Errorf("team segments = %d, want 2", n)
	}
	var repoScope, repoReason string
	if err := s.db.QueryRowContext(ctx,
		`SELECT scope, reason FROM scope_repos WHERE root_path = '/w/a'`).Scan(&repoScope, &repoReason); err != nil {
		t.Fatalf("read repo: %v", err)
	}
	if repoScope != "team" || repoReason != "pattern github.com/acme/*" {
		t.Errorf("repo = %q / %q, want team / the rule", repoScope, repoReason)
	}

	// A session without a repository is team too: the gate is the authority.
	out, err := s.ApplyFileUpdateAdmitted(ctx, testFileUpdate(src, "/p/b.jsonl", "sess-b", 1), "gate")
	if err != nil {
		t.Fatalf("ApplyFileUpdateAdmitted without repository: %v", err)
	}
	if got := scopeOf(ctx, t, s, "items", out.ItemID); got != "team" {
		t.Errorf("item scope without a repository = %q, want team", got)
	}
}

// TestApplyFileUpdatePlainStaysPersonal checks that the plain write admits nothing.
//
// @created-by T029
// @spec FR-019
func TestApplyFileUpdatePlainStaysPersonal(t *testing.T) {
	ctx := t.Context()
	s := openScopeStore(t)
	src := seedCollectorSource(t, s)
	res, err := s.ApplyFileUpdate(ctx, testFileUpdate(src, "/p/a.jsonl", "sess-a", 1))
	if err != nil {
		t.Fatalf("ApplyFileUpdate: %v", err)
	}
	if got := scopeOf(ctx, t, s, "items", res.ItemID); got != "personal" {
		t.Errorf("item scope = %q, want personal", got)
	}
}

// TestApplyFileUpdateAdmittedNeedsReason checks that an empty reason is refused and nothing is
// written.
//
// @created-by T029
// @spec FR-019
func TestApplyFileUpdateAdmittedNeedsReason(t *testing.T) {
	ctx := t.Context()
	s := openScopeStore(t)
	src := seedCollectorSource(t, s)
	_, err := s.ApplyFileUpdateAdmitted(ctx, testFileUpdate(src, "/p/a.jsonl", "sess-a", 1), " ")
	if !errors.Is(err, ErrInvalidSource) {
		t.Fatalf("error = %v, want ErrInvalidSource", err)
	}
	if n := scopeCount(ctx, t, s, `SELECT COUNT(*) FROM items`); n != 0 {
		t.Errorf("items = %d, want 0 after a refused write", n)
	}
}

// TestAdmitKeepsStoredRuleOfTeamRepository checks that a later admitted write does not
// overwrite the rule of a repository row that is already team.
//
// @created-by phase-5-review
// @spec FR-019
func TestAdmitKeepsStoredRuleOfTeamRepository(t *testing.T) {
	ctx := t.Context()
	s := openScopeStore(t)
	src := seedCollectorSource(t, s)

	u := testFileUpdate(src, "/p/a.jsonl", "sess-a", 1)
	u.RepoRoot, u.Origin = "/w/a", "github.com/acme/a"
	if _, err := s.ApplyFileUpdateAdmitted(ctx, u, "pattern github.com/acme/*"); err != nil {
		t.Fatalf("first admit: %v", err)
	}
	u2 := testFileUpdate(src, "/p/a.jsonl", "sess-a", 2)
	u2.RepoRoot, u2.Origin = "/w/a", "github.com/acme/a"
	if _, err := s.ApplyFileUpdateAdmitted(ctx, u2, "scope gate"); err != nil {
		t.Fatalf("second admit: %v", err)
	}
	var reason string
	if err := s.db.QueryRowContext(ctx,
		`SELECT reason FROM scope_repos WHERE root_path = '/w/a'`).Scan(&reason); err != nil {
		t.Fatalf("read repo: %v", err)
	}
	if reason != "pattern github.com/acme/*" {
		t.Errorf("reason = %q, want the stored rule", reason)
	}
}
