package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/shod/memortex/internal/config"
)

// Tests of the "search --scope" flag (contracts/cli-status-search.md "memortex search").
//
// @created-by T018
// @spec FR-023, FR-024

// scopeJSONRow reads the card id and the scope field of one --json search result.
type scopeJSONRow struct {
	CardID int64   `json:"card_id"`
	Scope  *string `json:"scope"`
}

// seedScopeSplit finds the cards that match "nginx", makes every second one a team card with
// direct SQL and returns the team ids and the personal ids. At least two cards of each scope
// are needed, so the filter has something to remove on both sides.
func seedScopeSplit(t *testing.T, e searchEnv) (team, personal []int64) {
	t.Helper()
	code, stdout, stderr := e.run("--json", "--limit", "50", "nginx")
	if code != ExitOK {
		t.Fatalf("baseline search: exit = %d; stderr: %q", code, stderr)
	}
	ids := rowIDs(parseJSONRows(t, stdout))
	if len(ids) < 4 {
		t.Fatalf("baseline search found %d cards, want at least 4", len(ids))
	}

	db, err := sql.Open("sqlite", rawStoreDSN(config.StorePath(e.dataDir)))
	if err != nil {
		t.Fatalf("open raw db: %v", err)
	}
	defer func() { _ = db.Close() }()
	for i, id := range ids {
		if i%2 == 1 {
			team = append(team, id)
			if _, err := db.ExecContext(context.Background(), `UPDATE cards SET scope = 'team' WHERE id = ?`, id); err != nil {
				t.Fatalf("set scope of card %d: %v", id, err)
			}
			continue
		}
		personal = append(personal, id)
	}
	return team, personal
}

func parseScopeRows(t *testing.T, out string) []scopeJSONRow {
	t.Helper()
	var rows []scopeJSONRow
	if err := json.Unmarshal([]byte(out), &rows); err != nil {
		t.Fatalf("stdout is not a JSON list: %v\n%s", err, out)
	}
	return rows
}

func sortedScopeIDs(rows []scopeJSONRow) []int64 {
	out := make([]int64, 0, len(rows))
	for _, r := range rows {
		out = append(out, r.CardID)
	}
	slices.Sort(out)
	return out
}

func TestSearchScopeFilter(t *testing.T) {
	e := seedSearchEnv(t)
	team, personal := seedScopeSplit(t, e)
	all := slices.Concat(team, personal)
	slices.Sort(team)
	slices.Sort(personal)
	slices.Sort(all)

	tests := []struct {
		name string
		args []string
		want []int64
	}{
		{"team", []string{"--scope", "team"}, team},
		{"personal", []string{"--scope", "personal"}, personal},
		{"all", []string{"--scope", "all"}, all},
		{"default is all", nil, all},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			args := append([]string{"--json", "--limit", "50"}, tc.args...)
			code, stdout, stderr := e.run(append(args, "nginx")...)
			if code != ExitOK {
				t.Fatalf("exit = %d, want %d; stderr: %q", code, ExitOK, stderr)
			}
			if got := sortedScopeIDs(parseScopeRows(t, stdout)); !slices.Equal(got, tc.want) {
				t.Errorf("card ids = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestSearchScopeInvalidValue(t *testing.T) {
	e := seedSearchEnv(t)
	code, stdout, stderr := e.run("--scope", "everyone", "nginx")
	if code != ExitUsage {
		t.Errorf("exit = %d, want %d", code, ExitUsage)
	}
	if stdout != "" {
		t.Errorf("stdout = %q, want empty", stdout)
	}
	const want = `invalid --scope "everyone": want personal, team or all`
	if !containsLine(stderr, want) {
		t.Errorf("stderr = %q, want it to contain %q", stderr, want)
	}
}

func TestSearchScopeJSONField(t *testing.T) {
	e := seedSearchEnv(t)
	team, _ := seedScopeSplit(t, e)

	code, stdout, stderr := e.run("--json", "--limit", "50", "nginx")
	if code != ExitOK {
		t.Fatalf("exit = %d, want %d; stderr: %q", code, ExitOK, stderr)
	}
	rows := parseScopeRows(t, stdout)
	if len(rows) == 0 {
		t.Fatal("no results")
	}
	for _, r := range rows {
		if r.Scope == nil {
			t.Errorf("card %d has no scope field", r.CardID)
			continue
		}
		want := "personal"
		if slices.Contains(team, r.CardID) {
			want = "team"
		}
		if *r.Scope != want {
			t.Errorf("card %d scope = %q, want %q", r.CardID, *r.Scope, want)
		}
	}
}

// containsLine reports whether text contains want as a substring.
func containsLine(text, want string) bool {
	return len(want) > 0 && len(text) >= len(want) && strings.Contains(text, want)
}
