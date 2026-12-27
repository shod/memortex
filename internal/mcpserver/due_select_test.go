package mcpserver

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/shod/memortex/internal/store"
)

// dueToday is the fixed "today" of the SelectDue tests: 2026-11-28 in a fixed zone, with a
// time of day, so the tests also prove that only the calendar date counts (research R4).
var dueToday = time.Date(2026, time.November, 28, 15, 30, 0, 0, time.FixedZone("test", 2*60*60))

// dueTestSettings returns the default settings with the stall rule turned off, so the date
// rules are tested alone.
func dueTestSettings() DueSettings {
	set := DefaultDueSettings()
	set.StallDays = 0
	return set
}

// dueNote builds a note with the given frontmatter. The path is also the title.
func dueNote(path string, fm map[string]any) store.DueNote {
	return store.DueNote{
		ItemID:      1,
		Title:       path,
		Path:        path,
		Source:      "notes",
		Scope:       "team",
		ChangedAt:   dueToday.UTC(),
		Frontmatter: fm,
	}
}

// dueIntPtr returns a pointer to n, for the optional DueQuery fields.
func dueIntPtr(n int) *int { return &n }

// dueDayOffset returns the date that lies n calendar days from dueToday, as YYYY-MM-DD.
func dueDayOffset(n int) string {
	return dueToday.AddDate(0, 0, n).Format(time.DateOnly)
}

// duePaths returns the paths of the items, in order.
func duePaths(items []DueItem) []string {
	out := make([]string, 0, len(items))
	for _, it := range items {
		out = append(out, it.Path)
	}
	return out
}

// TestSelectDueWindow checks the date marks and the window (data-model Rules 5; FR-004, FR-005).
//
// @created-by T009
// @spec FR-004
// @spec FR-005
func TestSelectDueWindow(t *testing.T) {
	notes := []store.DueNote{
		dueNote("d30.md", map[string]any{"next_action_date": dueDayOffset(30)}),
		dueNote("d3.md", map[string]any{"next_action_date": dueDayOffset(3)}),
		dueNote("d0.md", map[string]any{"next_action_date": dueDayOffset(0)}),
		dueNote("dm1.md", map[string]any{"next_action_date": dueDayOffset(-1)}),
	}

	tests := []struct {
		name      string
		days      int
		wantPaths []string
		counts    DueCounts
	}{
		{
			name:      "seven days",
			days:      7,
			wantPaths: []string{"dm1.md", "d0.md", "d3.md"},
			counts:    DueCounts{Overdue: 1, DueToday: 1, Upcoming: 1},
		},
		{
			name:      "zero days gives overdue and due today only",
			days:      0,
			wantPaths: []string{"dm1.md", "d0.md"},
			counts:    DueCounts{Overdue: 1, DueToday: 1},
		},
		{
			name:      "thirty days adds the fourth",
			days:      30,
			wantPaths: []string{"dm1.md", "d0.md", "d3.md", "d30.md"},
			counts:    DueCounts{Overdue: 1, DueToday: 1, Upcoming: 2},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ans, err := SelectDue(notes, dueTestSettings(), DueQuery{Scope: "all", Days: dueIntPtr(tc.days)}, dueToday)
			if err != nil {
				t.Fatalf("SelectDue: %v", err)
			}
			if ans.Today != "2026-11-28" {
				t.Errorf("Today = %q, want 2026-11-28", ans.Today)
			}
			if ans.Days != tc.days {
				t.Errorf("Days = %d, want %d", ans.Days, tc.days)
			}
			if got := duePaths(ans.Items); !reflect.DeepEqual(got, tc.wantPaths) {
				t.Errorf("paths = %v, want %v", got, tc.wantPaths)
			}
			if ans.Total != len(tc.wantPaths) {
				t.Errorf("Total = %d, want %d", ans.Total, len(tc.wantPaths))
			}
			if ans.Counts != tc.counts {
				t.Errorf("Counts = %+v, want %+v", ans.Counts, tc.counts)
			}
		})
	}
}

// TestSelectDueMarks checks the mark and the day numbers of each date state.
//
// @created-by T009
// @spec FR-004
// @spec FR-005
func TestSelectDueMarks(t *testing.T) {
	notes := []store.DueNote{
		dueNote("dm1.md", map[string]any{"next_action_date": dueDayOffset(-1)}),
		dueNote("d0.md", map[string]any{"next_action_date": dueDayOffset(0)}),
		dueNote("d3.md", map[string]any{"next_action_date": dueDayOffset(3)}),
	}
	ans, err := SelectDue(notes, dueTestSettings(), DueQuery{Scope: "all", Days: dueIntPtr(7)}, dueToday)
	if err != nil {
		t.Fatalf("SelectDue: %v", err)
	}
	if len(ans.Items) != 3 {
		t.Fatalf("got %d items, want 3: %v", len(ans.Items), duePaths(ans.Items))
	}

	late, today, soon := ans.Items[0], ans.Items[1], ans.Items[2]

	if !reflect.DeepEqual(late.Marks, []string{"overdue"}) {
		t.Errorf("overdue marks = %v", late.Marks)
	}
	if late.DaysLate != 1 || late.DaysLeft != nil {
		t.Errorf("overdue: days_late = %d, days_left = %v; want 1 and nil", late.DaysLate, late.DaysLeft)
	}
	if late.DueDate != dueDayOffset(-1) {
		t.Errorf("overdue due_date = %q", late.DueDate)
	}

	if !reflect.DeepEqual(today.Marks, []string{"due_today"}) {
		t.Errorf("due today marks = %v", today.Marks)
	}
	if today.DaysLate != 0 || today.DaysLeft == nil || *today.DaysLeft != 0 {
		t.Errorf("due today: days_late = %d, days_left = %v; want 0 and 0", today.DaysLate, today.DaysLeft)
	}

	if !reflect.DeepEqual(soon.Marks, []string{"upcoming"}) {
		t.Errorf("upcoming marks = %v", soon.Marks)
	}
	if soon.DaysLate != 0 || soon.DaysLeft == nil || *soon.DaysLeft != 3 {
		t.Errorf("upcoming: days_late = %d, days_left = %v; want 0 and 3", soon.DaysLate, soon.DaysLeft)
	}
}

// TestSelectDueOrder checks that equal dates are ordered by path (R8).
//
// @created-by T009
// @spec FR-010
func TestSelectDueOrder(t *testing.T) {
	day := dueDayOffset(2)
	notes := []store.DueNote{
		dueNote("c.md", map[string]any{"next_action_date": day}),
		dueNote("a.md", map[string]any{"next_action_date": day}),
		dueNote("b.md", map[string]any{"next_action_date": dueDayOffset(1)}),
		dueNote("a/z.md", map[string]any{"next_action_date": day}),
	}
	ans, err := SelectDue(notes, dueTestSettings(), DueQuery{Scope: "all"}, dueToday)
	if err != nil {
		t.Fatalf("SelectDue: %v", err)
	}
	want := []string{"b.md", "a.md", "a/z.md", "c.md"}
	if got := duePaths(ans.Items); !reflect.DeepEqual(got, want) {
		t.Errorf("paths = %v, want %v", got, want)
	}
}

// TestSelectDueClosedStatus checks the closed rule: the value is compared case-folded and
// trimmed, and an empty ClosedStatuses list turns the rule off (R7).
//
// @created-by T009
// @spec FR-006
func TestSelectDueClosedStatus(t *testing.T) {
	date := dueDayOffset(-2)
	notes := []store.DueNote{
		dueNote("open.md", map[string]any{"next_action_date": date, "status": "in progress"}),
		dueNote("done.md", map[string]any{"next_action_date": date, "status": "Done"}),
		dueNote("upper.md", map[string]any{"next_action_date": date, "status": "DONE"}),
		dueNote("spaces.md", map[string]any{"next_action_date": date, "status": "  Cancelled  "}),
		dueNote("nostatus.md", map[string]any{"next_action_date": date}),
	}

	t.Run("default closed values", func(t *testing.T) {
		ans, err := SelectDue(notes, dueTestSettings(), DueQuery{Scope: "all"}, dueToday)
		if err != nil {
			t.Fatalf("SelectDue: %v", err)
		}
		want := []string{"nostatus.md", "open.md"}
		if got := duePaths(ans.Items); !reflect.DeepEqual(got, want) {
			t.Errorf("paths = %v, want %v", got, want)
		}
		if ans.Counts.Overdue != 2 || ans.Total != 2 {
			t.Errorf("Total = %d, Counts = %+v; want 2 overdue", ans.Total, ans.Counts)
		}
	})

	t.Run("empty list turns the rule off", func(t *testing.T) {
		set := dueTestSettings()
		set.ClosedStatuses = nil
		ans, err := SelectDue(notes, set, DueQuery{Scope: "all"}, dueToday)
		if err != nil {
			t.Fatalf("SelectDue: %v", err)
		}
		if len(ans.Items) != len(notes) || ans.Counts.Overdue != len(notes) {
			t.Errorf("got %d items, Counts = %+v; want all %d notes", len(ans.Items), ans.Counts, len(notes))
		}
	})

	t.Run("closed note with a bad date is not counted", func(t *testing.T) {
		closed := []store.DueNote{dueNote("c.md", map[string]any{"next_action_date": "soon", "status": "done"})}
		ans, err := SelectDue(closed, dueTestSettings(), DueQuery{Scope: "all"}, dueToday)
		if err != nil {
			t.Fatalf("SelectDue: %v", err)
		}
		if ans.Counts.BadDates != 0 {
			t.Errorf("bad_dates = %d, want 0 (the closed rule runs first)", ans.Counts.BadDates)
		}
	})
}

// TestSelectDueUntracked checks that a note with no date, owner or next action value is never
// listed (R7, Rules 3), and that a tracked note with no mark is not listed either.
//
// @created-by T009
// @spec FR-006
func TestSelectDueUntracked(t *testing.T) {
	notes := []store.DueNote{
		dueNote("plain.md", map[string]any{"title": "Plain", "tags": []any{"a"}}),
		dueNote("empty.md", map[string]any{"next_action_date": "", "owner": "", "next_action": ""}),
		dueNote("owner-only.md", map[string]any{"owner": "anna"}),
		dueNote("action-only.md", map[string]any{"next_action": "call"}),
		dueNote("far.md", map[string]any{"next_action_date": dueDayOffset(60)}),
	}
	ans, err := SelectDue(notes, dueTestSettings(), DueQuery{Scope: "all"}, dueToday)
	if err != nil {
		t.Fatalf("SelectDue: %v", err)
	}
	if len(ans.Items) != 0 || ans.Total != 0 {
		t.Errorf("items = %v, Total = %d; want none", duePaths(ans.Items), ans.Total)
	}
	if ans.Counts != (DueCounts{}) {
		t.Errorf("Counts = %+v, want all zero", ans.Counts)
	}
	if ans.Items == nil {
		t.Error("Items is nil, want an empty slice")
	}
}

// TestSelectDueBadDates checks that a present but invalid date grows counts.bad_dates and
// gives no date mark (Rules 4).
//
// @created-by T009
// @spec FR-009
func TestSelectDueBadDates(t *testing.T) {
	notes := []store.DueNote{
		dueNote("word.md", map[string]any{"next_action_date": "soon", "owner": "anna"}),
		dueNote("number.md", map[string]any{"next_action_date": 20261130}),
		dueNote("dotted.md", map[string]any{"next_action_date": "30.11.2026"}),
		dueNote("good.md", map[string]any{"next_action_date": dueDayOffset(1)}),
	}
	ans, err := SelectDue(notes, dueTestSettings(), DueQuery{Scope: "all"}, dueToday)
	if err != nil {
		t.Fatalf("SelectDue: %v", err)
	}
	if ans.Counts.BadDates != 3 {
		t.Errorf("bad_dates = %d, want 3", ans.Counts.BadDates)
	}
	if want := []string{"good.md"}; !reflect.DeepEqual(duePaths(ans.Items), want) {
		t.Errorf("paths = %v, want %v (a bad date gives no mark)", duePaths(ans.Items), want)
	}
	if ans.Total != 1 {
		t.Errorf("Total = %d, want 1", ans.Total)
	}
	if ans.Counts.Overdue != 0 || ans.Counts.DueToday != 0 || ans.Counts.Upcoming != 1 {
		t.Errorf("Counts = %+v, want only one upcoming", ans.Counts)
	}
}

// TestSelectDueItemFields checks the fields of one item and the JSON omit rules (data-model
// DueItem; FR-015, FR-019).
//
// @created-by T009
// @spec FR-015
// @spec FR-019
func TestSelectDueItemFields(t *testing.T) {
	full := store.DueNote{
		ItemID:    7,
		Title:     "Contract renewal",
		Path:      "contracts/acme.md",
		Source:    "notes",
		Scope:     "team",
		ChangedAt: time.Date(2026, time.November, 8, 9, 0, 0, 0, time.UTC),
		CardID:    412,
		Frontmatter: map[string]any{
			"owner":            "anna",
			"next_action":      "send the draft",
			"next_action_date": dueDayOffset(-3),
		},
	}
	bare := store.DueNote{
		ItemID:      8,
		Title:       "Bare",
		Path:        "bare.md",
		Source:      "notes",
		Scope:       "personal",
		ChangedAt:   dueToday.UTC(),
		CardID:      0,
		Frontmatter: map[string]any{"next_action_date": dueDayOffset(1)},
	}
	ans, err := SelectDue([]store.DueNote{full, bare}, dueTestSettings(), DueQuery{Scope: "all"}, dueToday)
	if err != nil {
		t.Fatalf("SelectDue: %v", err)
	}
	if len(ans.Items) != 2 {
		t.Fatalf("got %d items, want 2", len(ans.Items))
	}

	t.Run("full item", func(t *testing.T) {
		it := ans.Items[0]
		if it.Title != "Contract renewal" || it.Owner != "anna" || it.NextAction != "send the draft" {
			t.Errorf("title/owner/next_action = %q / %q / %q", it.Title, it.Owner, it.NextAction)
		}
		if it.DueDate != dueDayOffset(-3) {
			t.Errorf("DueDate = %q, want %q", it.DueDate, dueDayOffset(-3))
		}
		if it.Path != "contracts/acme.md" || it.Source != "notes" || it.Scope != "team" || it.CardID != 412 {
			t.Errorf("path/source/scope/card = %q / %q / %q / %d", it.Path, it.Source, it.Scope, it.CardID)
		}
	})

	t.Run("empty fields and card id 0 are left out of the JSON", func(t *testing.T) {
		raw, err := json.Marshal(ans.Items[1])
		if err != nil {
			t.Fatalf("Marshal: %v", err)
		}
		var m map[string]any
		if err := json.Unmarshal(raw, &m); err != nil {
			t.Fatalf("Unmarshal: %v", err)
		}
		for _, key := range []string{"owner", "next_action", "card_id", "days_late", "days_unchanged"} {
			if _, ok := m[key]; ok {
				t.Errorf("JSON has key %q, want it left out: %s", key, raw)
			}
		}
		for _, key := range []string{"title", "due_date", "marks", "days_left", "changed", "path", "source", "scope"} {
			if _, ok := m[key]; !ok {
				t.Errorf("JSON has no key %q: %s", key, raw)
			}
		}
		if m["scope"] != "personal" {
			t.Errorf("scope = %v, want personal", m["scope"])
		}
	})
}

// TestSelectDueListOwner checks that a list owner is joined with a comma and a space.
//
// @created-by T009
// @spec FR-003
func TestSelectDueListOwner(t *testing.T) {
	notes := []store.DueNote{
		dueNote("team.md", map[string]any{
			"owner":            []any{"anna", "oleg"},
			"next_action_date": dueDayOffset(0),
		}),
	}
	ans, err := SelectDue(notes, dueTestSettings(), DueQuery{Scope: "all"}, dueToday)
	if err != nil {
		t.Fatalf("SelectDue: %v", err)
	}
	if len(ans.Items) != 1 {
		t.Fatalf("got %d items, want 1", len(ans.Items))
	}
	if got := ans.Items[0].Owner; got != "anna, oleg" {
		t.Errorf("Owner = %q, want %q", got, "anna, oleg")
	}
}

// TestSelectDueLimit checks that total and counts cover all matching notes, while items has
// at most limit entries (R8; FR-016).
//
// @created-by T009
// @spec FR-016
func TestSelectDueLimit(t *testing.T) {
	var notes []store.DueNote
	for i := 1; i <= 5; i++ {
		notes = append(notes, dueNote(
			"late"+string(rune('0'+i))+".md",
			map[string]any{"next_action_date": dueDayOffset(-i)},
		))
	}
	notes = append(notes,
		dueNote("today.md", map[string]any{"next_action_date": dueDayOffset(0)}),
		dueNote("soon.md", map[string]any{"next_action_date": dueDayOffset(2)}),
	)

	ans, err := SelectDue(notes, dueTestSettings(), DueQuery{Scope: "all", Limit: dueIntPtr(3)}, dueToday)
	if err != nil {
		t.Fatalf("SelectDue: %v", err)
	}
	if len(ans.Items) != 3 {
		t.Fatalf("got %d items, want 3", len(ans.Items))
	}
	if ans.Total != 7 {
		t.Errorf("Total = %d, want 7", ans.Total)
	}
	want := DueCounts{Overdue: 5, DueToday: 1, Upcoming: 1}
	if ans.Counts != want {
		t.Errorf("Counts = %+v, want %+v", ans.Counts, want)
	}
	// The oldest dates come first.
	if got, wantPaths := duePaths(ans.Items), []string{"late5.md", "late4.md", "late3.md"}; !reflect.DeepEqual(got, wantPaths) {
		t.Errorf("paths = %v, want %v", got, wantPaths)
	}
}

// TestSelectDueFieldNames checks that the field names come from DueSettings.
//
// @created-by T009
// @spec FR-002
// @spec FR-003
func TestSelectDueFieldNames(t *testing.T) {
	set := dueTestSettings()
	set.DateField = "due"
	set.OwnerField = "assignee"
	set.NextActionField = "todo"
	set.StatusField = "state"

	notes := []store.DueNote{
		dueNote("custom.md", map[string]any{
			"due":      dueDayOffset(-1),
			"assignee": "anna",
			"todo":     "send it",
		}),
		// The default names are not used any more.
		dueNote("default.md", map[string]any{"next_action_date": dueDayOffset(-1), "owner": "oleg"}),
		dueNote("closed.md", map[string]any{"due": dueDayOffset(-1), "state": "done"}),
	}
	ans, err := SelectDue(notes, set, DueQuery{Scope: "all"}, dueToday)
	if err != nil {
		t.Fatalf("SelectDue: %v", err)
	}
	if want := []string{"custom.md"}; !reflect.DeepEqual(duePaths(ans.Items), want) {
		t.Fatalf("paths = %v, want %v", duePaths(ans.Items), want)
	}
	it := ans.Items[0]
	if it.Owner != "anna" || it.NextAction != "send it" || it.DueDate != dueDayOffset(-1) {
		t.Errorf("owner/next_action/due_date = %q / %q / %q", it.Owner, it.NextAction, it.DueDate)
	}
	if !strings.EqualFold(it.Marks[0], "overdue") {
		t.Errorf("marks = %v, want overdue first", it.Marks)
	}
}
