package mcpserver

import (
	"fmt"
	"strings"
	"testing"

	"github.com/shod/memortex/internal/store"
)

// TestSelectDueOwnerFilter checks the owner filter: it trims and case-folds the input, a list
// owner matches when one item matches, and no match gives an empty list, not an error (R12).
//
// @created-by T010
// @spec FR-013
func TestSelectDueOwnerFilter(t *testing.T) {
	notes := []store.DueNote{
		dueNote("anna.md", map[string]any{
			"owner":            "anna",
			"next_action_date": dueDayOffset(0),
		}),
		dueNote("bob.md", map[string]any{
			"owner":            "bob",
			"next_action_date": dueDayOffset(0),
		}),
		dueNote("list.md", map[string]any{
			"owner":            []any{"oleg", "Anna"},
			"next_action_date": dueDayOffset(1),
		}),
	}
	cases := []struct {
		name  string
		owner string
		want  []string
	}{
		{"trim and case-fold", " ANNA ", []string{"anna.md", "list.md"}},
		{"list owner matches one item", "oleg", []string{"list.md"}},
		{"no match", "nobody", []string{}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ans, err := SelectDue(notes, dueTestSettings(), DueQuery{Scope: "all", Owner: tc.owner}, dueToday)
			if err != nil {
				t.Fatalf("SelectDue: %v", err)
			}
			if ans.Items == nil {
				t.Fatal("Items is nil, want an empty list")
			}
			got := duePaths(ans.Items)
			if strings.Join(got, ",") != strings.Join(tc.want, ",") {
				t.Errorf("paths = %v, want %v", got, tc.want)
			}
			if ans.Total != len(tc.want) {
				t.Errorf("Total = %d, want %d", ans.Total, len(tc.want))
			}
		})
	}
}

// TestSelectDueInputErrors checks the exact error texts of contracts/mcp-list-due.md (R12).
//
// @created-by T010
// @spec FR-017
func TestSelectDueInputErrors(t *testing.T) {
	longOwner := strings.Repeat("a", 201)
	cases := []struct {
		name string
		q    DueQuery
		want string
	}{
		{"days below range", DueQuery{Scope: "all", Days: dueIntPtr(-1)}, "invalid days: must be 0–365"},
		{"days above range", DueQuery{Scope: "all", Days: dueIntPtr(366)}, "invalid days: must be 0–365"},
		{"limit zero", DueQuery{Scope: "all", Limit: dueIntPtr(0)}, "invalid limit: must be 1–100"},
		{"limit above range", DueQuery{Scope: "all", Limit: dueIntPtr(101)}, "invalid limit: must be 1–100"},
		{"unknown scope", DueQuery{Scope: "public"}, "invalid scope: must be personal, team or all"},
		{"owner too long", DueQuery{Scope: "all", Owner: longOwner}, "invalid owner: must be 1–200 characters"},
		{"owner only spaces", DueQuery{Scope: "all", Owner: "   "}, "invalid owner: must be 1–200 characters"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := SelectDue(nil, dueTestSettings(), tc.q, dueToday)
			if err == nil {
				t.Fatalf("SelectDue returned no error, want %q", tc.want)
			}
			if err.Error() != tc.want {
				t.Errorf("error = %q, want %q", err.Error(), tc.want)
			}
		})
	}
}

// TestSelectDueInputBounds checks that the edge values of the ranges are accepted (R12).
//
// @created-by T010
// @spec FR-017
func TestSelectDueInputBounds(t *testing.T) {
	cases := []struct {
		name string
		q    DueQuery
	}{
		{"days 0", DueQuery{Scope: "all", Days: dueIntPtr(0)}},
		{"days 365", DueQuery{Scope: "all", Days: dueIntPtr(365)}},
		{"limit 1", DueQuery{Scope: "all", Limit: dueIntPtr(1)}},
		{"limit 100", DueQuery{Scope: "all", Limit: dueIntPtr(100)}},
		{"scope personal", DueQuery{Scope: "personal"}},
		{"scope team", DueQuery{Scope: "team"}},
		{"owner 200 characters", DueQuery{Scope: "all", Owner: strings.Repeat("a", 200)}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := SelectDue(nil, dueTestSettings(), tc.q, dueToday); err != nil {
				t.Errorf("SelectDue: unexpected error %v", err)
			}
		})
	}
}

// TestSelectDueDefaults checks the defaults: days from DueSettings.Days, limit 20 and scope
// all (R12).
//
// @created-by T010
// @spec FR-017
func TestSelectDueDefaults(t *testing.T) {
	set := dueTestSettings()
	set.Days = 30

	var notes []store.DueNote
	for i := 0; i < 25; i++ {
		notes = append(notes, dueNote(fmt.Sprintf("n%02d.md", i), map[string]any{
			"next_action_date": dueDayOffset(1 + i),
		}))
	}
	// This note is inside the 30 day default window but outside the 7 day config default.
	notes = append(notes, dueNote("far.md", map[string]any{
		"next_action_date": dueDayOffset(30),
	}))

	ans, err := SelectDue(notes, set, DueQuery{}, dueToday)
	if err != nil {
		t.Fatalf("SelectDue: %v", err)
	}
	if ans.Days != 30 {
		t.Errorf("Days = %d, want 30 (DueSettings.Days)", ans.Days)
	}
	if ans.Scope != "all" {
		t.Errorf("Scope = %q, want %q", ans.Scope, "all")
	}
	if ans.Total != 26 {
		t.Errorf("Total = %d, want 26", ans.Total)
	}
	if len(ans.Items) != 20 {
		t.Errorf("got %d items, want 20 (default limit)", len(ans.Items))
	}
}
