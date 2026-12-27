package mcpserver

import (
	"reflect"
	"testing"
	"time"

	"github.com/shod/memortex/internal/store"
)

// stallSettings returns the default settings with stall_days = 14.
func stallSettings(stallDays int) DueSettings {
	set := DefaultDueSettings()
	set.StallDays = stallDays
	return set
}

// stallNote builds a tracked note (it has an owner) that changed daysAgo calendar days before
// dueToday, at the same time of day, stored in UTC like the store does.
func stallNote(path string, daysAgo int, fm map[string]any) store.DueNote {
	n := dueNote(path, fm)
	n.ChangedAt = dueToday.AddDate(0, 0, -daysAgo).UTC()
	return n
}

// stallItemByPath returns the item with the given path, or fails the test.
func stallItemByPath(t *testing.T, items []DueItem, path string) DueItem {
	t.Helper()
	for _, it := range items {
		if it.Path == path {
			return it
		}
	}
	t.Fatalf("item %q not found in %v", path, duePaths(items))
	return DueItem{}
}

// TestSelectDueStalledDays checks the stalled mark, days_unchanged and changed (Rule 6).
//
// @created-by T022
// @spec FR-007
func TestSelectDueStalledDays(t *testing.T) {
	owner := map[string]any{"owner": "anna"}
	notes := []store.DueNote{
		stallNote("fresh.md", 3, owner),
		stallNote("old20.md", 20, owner),
		stallNote("old40.md", 40, owner),
	}
	ans, err := SelectDue(notes, stallSettings(14), DueQuery{Scope: "all"}, dueToday)
	if err != nil {
		t.Fatalf("SelectDue: %v", err)
	}
	// Same change date, so the order is by path.
	if got, want := duePaths(ans.Items), []string{"old40.md", "old20.md"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("paths = %v, want %v", got, want)
	}
	old20 := stallItemByPath(t, ans.Items, "old20.md")
	if !reflect.DeepEqual(old20.Marks, []string{"stalled"}) {
		t.Errorf("old20 marks = %v", old20.Marks)
	}
	if old20.DaysUnchanged != 20 {
		t.Errorf("old20 days_unchanged = %d, want 20", old20.DaysUnchanged)
	}
	if want := dueDayOffset(-20); old20.Changed != want {
		t.Errorf("old20 changed = %q, want %q", old20.Changed, want)
	}
	old40 := stallItemByPath(t, ans.Items, "old40.md")
	if old40.DaysUnchanged != 40 {
		t.Errorf("old40 days_unchanged = %d, want 40", old40.DaysUnchanged)
	}
	if ans.Counts.Stalled != 2 || ans.Total != 2 {
		t.Errorf("Counts.Stalled = %d, Total = %d; want 2 and 2", ans.Counts.Stalled, ans.Total)
	}
}

// TestSelectDueStalledEdges checks the limit of the rule: exactly stall_days is not stalled,
// stall_days = 0 turns the rule off, and an untracked note is never listed.
//
// @created-by T022
// @spec FR-007
func TestSelectDueStalledEdges(t *testing.T) {
	owner := map[string]any{"owner": "anna"}
	tests := []struct {
		name      string
		stallDays int
		notes     []store.DueNote
		want      []string
	}{
		{
			name:      "exactly stall_days is not stalled",
			stallDays: 14,
			notes:     []store.DueNote{stallNote("edge14.md", 14, owner)},
			want:      []string{},
		},
		{
			name:      "one day more is stalled",
			stallDays: 14,
			notes:     []store.DueNote{stallNote("edge15.md", 15, owner)},
			want:      []string{"edge15.md"},
		},
		{
			name:      "stall_days zero gives no stalled item",
			stallDays: 0,
			notes:     []store.DueNote{stallNote("old40.md", 40, owner)},
			want:      []string{},
		},
		{
			name:      "untracked note is not listed",
			stallDays: 14,
			notes:     []store.DueNote{stallNote("plain.md", 40, map[string]any{"title": "x"})},
			want:      []string{},
		},
		{
			name:      "note without frontmatter is not listed",
			stallDays: 14,
			notes:     []store.DueNote{stallNote("bare.md", 40, nil)},
			want:      []string{},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ans, err := SelectDue(tc.notes, stallSettings(tc.stallDays), DueQuery{Scope: "all"}, dueToday)
			if err != nil {
				t.Fatalf("SelectDue: %v", err)
			}
			if got := duePaths(ans.Items); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("paths = %v, want %v", got, tc.want)
			}
			if ans.Counts.Stalled != len(tc.want) {
				t.Errorf("Counts.Stalled = %d, want %d", ans.Counts.Stalled, len(tc.want))
			}
		})
	}
}

// TestSelectDueStalledWithDate checks that an overdue and stalled note is one item with both
// marks, in group 1.
//
// @created-by T022
// @spec FR-007
func TestSelectDueStalledWithDate(t *testing.T) {
	notes := []store.DueNote{
		stallNote("upcoming.md", 1, map[string]any{"next_action_date": dueDayOffset(3)}),
		stallNote("late-stalled.md", 30, map[string]any{"next_action_date": dueDayOffset(-2)}),
	}
	ans, err := SelectDue(notes, stallSettings(14), DueQuery{Scope: "all", Days: dueIntPtr(7)}, dueToday)
	if err != nil {
		t.Fatalf("SelectDue: %v", err)
	}
	if got, want := duePaths(ans.Items), []string{"late-stalled.md", "upcoming.md"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("paths = %v, want %v", got, want)
	}
	it := ans.Items[0]
	if !reflect.DeepEqual(it.Marks, []string{"overdue", "stalled"}) {
		t.Errorf("marks = %v, want [overdue stalled]", it.Marks)
	}
	if it.DaysLate != 2 || it.DaysUnchanged != 30 {
		t.Errorf("days_late = %d, days_unchanged = %d; want 2 and 30", it.DaysLate, it.DaysUnchanged)
	}
	if it.DueDate != dueDayOffset(-2) {
		t.Errorf("due_date = %q", it.DueDate)
	}
	if ans.Counts.Overdue != 1 || ans.Counts.Stalled != 1 || ans.Counts.Upcoming != 1 {
		t.Errorf("Counts = %+v", ans.Counts)
	}
	if ans.Total != 2 {
		t.Errorf("Total = %d, want 2", ans.Total)
	}
}

// TestSelectDueStalledGroupTwo checks that stalled notes without a usable date come after all
// dated items, ordered by ChangedAt and then path.
//
// @created-by T022
// @spec FR-007
func TestSelectDueStalledGroupTwo(t *testing.T) {
	notes := []store.DueNote{
		stallNote("z-nodate-30.md", 30, map[string]any{"owner": "anna"}),
		stallNote("a-nodate-20.md", 20, map[string]any{"owner": "anna"}),
		stallNote("b-baddate-20.md", 20, map[string]any{"next_action_date": "soon"}),
		stallNote("c-far-50.md", 50, map[string]any{"next_action_date": dueDayOffset(100)}),
		stallNote("dated-late.md", 40, map[string]any{"next_action_date": dueDayOffset(5)}),
		stallNote("dated-early.md", 1, map[string]any{"next_action_date": dueDayOffset(-1)}),
	}
	ans, err := SelectDue(notes, stallSettings(14), DueQuery{Scope: "all", Days: dueIntPtr(7)}, dueToday)
	if err != nil {
		t.Fatalf("SelectDue: %v", err)
	}
	// Group 2 is ordered by ChangedAt (oldest first), then by path.
	want := []string{
		"dated-early.md",
		"dated-late.md",
		"c-far-50.md",
		"z-nodate-30.md",
		"a-nodate-20.md",
		"b-baddate-20.md",
	}
	if got := duePaths(ans.Items); !reflect.DeepEqual(got, want) {
		t.Fatalf("paths = %v, want %v", got, want)
	}
	for _, p := range []string{"z-nodate-30.md", "a-nodate-20.md", "b-baddate-20.md", "c-far-50.md"} {
		it := stallItemByPath(t, ans.Items, p)
		if !reflect.DeepEqual(it.Marks, []string{"stalled"}) {
			t.Errorf("%s marks = %v, want [stalled]", p, it.Marks)
		}
		if it.DueDate != "" {
			t.Errorf("%s due_date = %q, want empty", p, it.DueDate)
		}
	}
	if ans.Counts.Stalled != 5 {
		t.Errorf("Counts.Stalled = %d, want 5", ans.Counts.Stalled)
	}
	if ans.Counts.BadDates != 1 {
		t.Errorf("Counts.BadDates = %d, want 1", ans.Counts.BadDates)
	}
	if ans.Total != 6 {
		t.Errorf("Total = %d, want 6", ans.Total)
	}
}

// TestSelectDueStalledCountsAllItems checks that counts.stalled counts every stalled item, also
// the items that the limit cuts off.
//
// @created-by T022
// @spec FR-007
func TestSelectDueStalledCountsAllItems(t *testing.T) {
	owner := map[string]any{"owner": "anna"}
	notes := []store.DueNote{
		stallNote("s1.md", 30, owner),
		stallNote("s2.md", 31, owner),
		stallNote("s3.md", 32, owner),
	}
	ans, err := SelectDue(notes, stallSettings(14), DueQuery{Scope: "all", Limit: dueIntPtr(1)}, dueToday)
	if err != nil {
		t.Fatalf("SelectDue: %v", err)
	}
	if len(ans.Items) != 1 {
		t.Errorf("got %d items, want 1", len(ans.Items))
	}
	if ans.Total != 3 || ans.Counts.Stalled != 3 {
		t.Errorf("Total = %d, Counts.Stalled = %d; want 3 and 3", ans.Total, ans.Counts.Stalled)
	}
}

// TestSelectDueStalledLocalDate checks that the day count uses the local date of the zone of
// today, not the UTC date (research R4).
//
// @created-by T022
// @spec FR-007
func TestSelectDueStalledLocalDate(t *testing.T) {
	owner := map[string]any{"owner": "anna"}
	// dueToday is 2026-11-28 in UTC+2.
	// 2026-11-13 23:30 UTC is 2026-11-14 01:30 local: 14 days, not stalled (UTC date: 15 days).
	notStalled := dueNote("local-14.md", owner)
	notStalled.ChangedAt = time.Date(2026, time.November, 13, 23, 30, 0, 0, time.UTC)
	// 2026-11-13 21:30 UTC is 2026-11-13 23:30 local: 15 days, stalled.
	stalled := dueNote("local-15.md", owner)
	stalled.ChangedAt = time.Date(2026, time.November, 13, 21, 30, 0, 0, time.UTC)

	ans, err := SelectDue([]store.DueNote{notStalled, stalled}, stallSettings(14), DueQuery{Scope: "all"}, dueToday)
	if err != nil {
		t.Fatalf("SelectDue: %v", err)
	}
	if got, want := duePaths(ans.Items), []string{"local-15.md"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("paths = %v, want %v", got, want)
	}
	it := ans.Items[0]
	if it.DaysUnchanged != 15 {
		t.Errorf("days_unchanged = %d, want 15", it.DaysUnchanged)
	}
	if it.Changed != "2026-11-13" {
		t.Errorf("changed = %q, want 2026-11-13", it.Changed)
	}
}
