package example_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/shod/memortex-example-module/example"
	"github.com/shod/memortex/ext"
	"github.com/shod/memortex/ext/exttest"
)

// scopeFixture is a daemon with a bundle, a repository and a derived card of the repository.
type scopeFixture struct {
	kit    *exttest.Kit
	module ext.Module
	repo   string
}

// scopeBundle returns the bundle files. A non-empty pattern makes the repositories of that
// origin team; an empty one gives an allowlist with no repository.
func scopeBundle(pattern string) map[string]string {
	sources := "version: 1\nrepos: []\nfolders: []\n"
	if pattern != "" {
		sources = "version: 1\nrepos:\n  - " + pattern + "\nfolders: []\n"
	}
	return map[string]string{"bundle.yaml": "version: 1\nid: example-team\n", "sources.yaml": sources}
}

// startScope starts a daemon whose bundle makes the repository team, stores the repository and
// one derived card whose external id is the repository root, and returns the fixture. The
// derived card starts personal.
func startScope(t *testing.T) *scopeFixture {
	t.Helper()
	root, err := os.MkdirTemp("", "kb")
	if err != nil {
		t.Fatalf("temp folder: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(root) })
	f := &scopeFixture{repo: filepath.Join(root, "repo")}
	if err := os.MkdirAll(filepath.Join(f.repo, ".git"), 0o700); err != nil {
		t.Fatalf("make folder: %v", err)
	}
	gitConfig := "[core]\n\trepositoryformatversion = 0\n[remote \"origin\"]\n\turl = https://github.com/acme/app.git\n"
	if err := os.WriteFile(filepath.Join(f.repo, ".git", "config"), []byte(gitConfig), 0o600); err != nil {
		t.Fatalf("write git config: %v", err)
	}
	f.module = example.New()
	f.kit = exttest.Start(t, exttest.Options{
		Modules: []ext.Module{f.module},
		Bundle:  scopeBundle("github.com/acme/*"),
	})
	d := example.DaemonOf(f.module)
	if d == nil {
		t.Fatal("the module got no daemon view")
	}
	ctx := t.Context()
	err = d.Write(ctx, func(tx ext.Tx) error {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO scope_repos(root_path, reason, first_seen_at, checked_at)
			 VALUES (?, 'no bundle', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z')`, f.repo); err != nil {
			return err
		}
		_, err := tx.UpsertDerivedCard(ctx, ext.DerivedCard{
			Kind: "example", ExternalID: f.repo, Title: "Scope follower", Summary: "follows the repository",
			OccurredAt: time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC), Scope: "personal",
		})
		return err
	})
	if err != nil {
		t.Fatalf("seed: %v", err)
	}
	return f
}

// scopes returns the scope of the repository and the scope of the derived item, its card and its
// module row, in this order.
func (f *scopeFixture) scopes(t *testing.T) []string {
	t.Helper()
	var out []string
	for _, q := range []string{
		`SELECT scope FROM scope_repos WHERE root_path = ?`,
		`SELECT scope FROM items WHERE external_id = ?`,
		`SELECT c.scope FROM cards c JOIN items i ON i.id = c.item_id WHERE i.external_id = ?`,
		`SELECT m.scope FROM module_items m JOIN items i ON i.id = m.item_id WHERE i.external_id = ?`,
	} {
		rows := f.kit.Query(q, f.repo)
		if len(rows) != 1 {
			t.Fatalf("%s: %d rows, want 1", q, len(rows))
		}
		s, _ := rows[0][0].(string)
		out = append(out, s)
	}
	return out
}

// waitScopes moves the fake clock until the four scopes equal want. The scope runner runs on
// the fake clock: its first recompute is due after 10 seconds, the next ones every 2 minutes.
func (f *scopeFixture) waitScopes(t *testing.T, want string) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for {
		f.kit.Clock().Advance(2 * time.Minute)
		got := f.scopes(t)
		if strings.Join(got, ",") == strings.Repeat(want+",", 3)+want {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("scopes = %v, want all %s", got, want)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// TestScopeHookFollowsBundle checks that after a bundle change that turns the repository from
// team to personal, the hook runs inside the scope transaction and sets the derived card to
// personal, and that a team repository gives a team card.
//
// @created-by T028
// @spec FR-026b
func TestScopeHookFollowsBundle(t *testing.T) {
	f := startScope(t)
	f.waitScopes(t, "team")

	f.kit.WriteBundle(scopeBundle(""))
	f.waitScopes(t, "personal")
	if n := example.ScopeCalls(f.module); n < 2 {
		t.Errorf("scope hook calls = %d, want at least 2", n)
	}
}

// TestScopeHookErrorRollsBack checks that a hook error rolls the whole scope change back: the
// repository, the item and the card keep the team scope, and the daemon logs one fixed line.
// After the hook works again, the same change is applied.
//
// @created-by T028
// @spec FR-026b
func TestScopeHookErrorRollsBack(t *testing.T) {
	f := startScope(t)
	f.waitScopes(t, "team")

	example.FailScope(f.module, true)
	f.kit.WriteBundle(scopeBundle(""))
	deadline := time.Now().Add(20 * time.Second)
	for !strings.Contains(f.kit.Log(), "scope.failed") {
		if time.Now().After(deadline) {
			t.Fatal("the failed scope change was not logged")
		}
		f.kit.Clock().Advance(2 * time.Minute)
		time.Sleep(20 * time.Millisecond)
	}
	if got := strings.Join(f.scopes(t), ","); got != "team,team,team,team" {
		t.Fatalf("scopes after the hook error = %s, want all team", got)
	}
	if strings.Contains(f.kit.Log(), "example: scope hook refused") {
		t.Error("the log holds the hook error text")
	}

	example.FailScope(f.module, false)
	f.waitScopes(t, "personal")
}
