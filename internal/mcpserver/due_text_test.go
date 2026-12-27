package mcpserver

import (
	"strings"
	"testing"
)

// dueTextLines splits the tool text into lines.
//
// @created-by T011
func dueTextLines(text string) []string {
	return strings.Split(strings.TrimRight(text, "\n"), "\n")
}

// TestFormatDueTextItemLines checks the item lines against the contract examples.
//
// @created-by T011
// @spec FR-018
func TestFormatDueTextItemLines(t *testing.T) {
	t.Parallel()
	zero, four := 0, 4
	tests := []struct {
		name string
		item DueItem
		want string
	}{
		{
			name: "overdue and stalled with every field",
			item: DueItem{
				Title: "Contract renewal", Owner: "anna", NextAction: "send the draft",
				DueDate: "2026-11-25", Marks: []string{"overdue", "stalled"}, DaysLate: 3,
				DaysUnchanged: 20, Changed: "2026-11-08", Path: "contracts/acme.md",
				Source: "notes", Scope: "team", CardID: 412,
			},
			want: "OVERDUE 3d, STALLED 20d | 2026-11-25 | Contract renewal | owner: anna | next: send the draft | contracts/acme.md (notes, team) | card 412",
		},
		{
			name: "today without next action",
			item: DueItem{
				Title: "Weekly report", Owner: "oleg", DueDate: "2026-11-28",
				Marks: []string{"due_today"}, DaysLeft: &zero, Changed: "2026-11-20",
				Path: "reports/week.md", Source: "notes", Scope: "personal", CardID: 77,
			},
			want: "TODAY | 2026-11-28 | Weekly report | owner: oleg | reports/week.md (notes, personal) | card 77",
		},
		{
			name: "stalled without date and card",
			item: DueItem{
				Title: "Vendor list", Owner: "anna", Marks: []string{"stalled"},
				DaysUnchanged: 31, Changed: "2026-10-28", Path: "lists/vendors.md",
				Source: "notes", Scope: "team",
			},
			want: "STALLED 31d | no date | Vendor list | owner: anna | lists/vendors.md (notes, team)",
		},
		{
			name: "upcoming shows the days left",
			item: DueItem{
				Title: "Plan review", DueDate: "2026-12-02", Marks: []string{"upcoming"},
				DaysLeft: &four, Changed: "2026-11-20", Path: "plans/q4.md",
				Source: "notes", Scope: "personal", CardID: 5,
			},
			want: "UPCOMING 4d | 2026-12-02 | Plan review | plans/q4.md (notes, personal) | card 5",
		},
		{
			name: "missing owner and next action are left out",
			item: DueItem{
				Title: "Tax form", NextAction: "file it", DueDate: "2026-11-27",
				Marks: []string{"overdue"}, DaysLate: 1, Changed: "2026-11-01",
				Path: "tax.md", Source: "notes", Scope: "personal",
			},
			want: "OVERDUE 1d | 2026-11-27 | Tax form | next: file it | tax.md (notes, personal)",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ans := DueAnswer{
				Today: "2026-11-28", Days: 7, Scope: "all", Total: 1,
				Items: []DueItem{tc.item},
			}
			lines := dueTextLines(formatDueText(ans))
			if len(lines) < 1 || lines[0] != tc.want {
				t.Fatalf("first line = %q, want %q", lines, tc.want)
			}
			if strings.Contains(lines[0], "owner: -") || strings.Contains(lines[0], "next: -") {
				t.Fatalf("a missing field must be left out: %q", lines[0])
			}
		})
	}
}

// TestFormatDueTextCardOnlyWhenSet checks that "card N" needs a card id.
//
// @created-by T011
// @spec FR-018
func TestFormatDueTextCardOnlyWhenSet(t *testing.T) {
	t.Parallel()
	item := DueItem{
		Title: "Vendor list", Marks: []string{"stalled"}, DaysUnchanged: 15,
		Path: "v.md", Source: "notes", Scope: "team",
	}
	got := formatDueText(DueAnswer{Days: 7, Scope: "all", Total: 1, Items: []DueItem{item}})
	if strings.Contains(got, "card") {
		t.Fatalf("no card id, but the text has a card part: %q", got)
	}
	item.CardID = 9
	got = formatDueText(DueAnswer{Days: 7, Scope: "all", Total: 1, Items: []DueItem{item}})
	if !strings.Contains(got, "| card 9") {
		t.Fatalf("card id 9 missing in %q", got)
	}
}

// TestFormatDueTextCountsLine checks the counts line with singular and plural words.
//
// @created-by T011
// @spec FR-018
func TestFormatDueTextCountsLine(t *testing.T) {
	t.Parallel()
	item := DueItem{
		Title: "A", DueDate: "2026-11-25", Marks: []string{"overdue"}, DaysLate: 3,
		Path: "a.md", Source: "notes", Scope: "team",
	}
	tests := []struct {
		name   string
		total  int
		counts DueCounts
		want   string
	}{
		{
			name: "one bad date", total: 3,
			counts: DueCounts{Overdue: 1, DueToday: 1, Upcoming: 0, Stalled: 2, BadDates: 1},
			want:   "Total 3: 1 overdue, 1 due today, 0 upcoming, 2 stalled, 1 bad date.",
		},
		{
			name: "two bad dates", total: 3,
			counts: DueCounts{Overdue: 1, DueToday: 1, Upcoming: 0, Stalled: 2, BadDates: 2},
			want:   "Total 3: 1 overdue, 1 due today, 0 upcoming, 2 stalled, 2 bad dates.",
		},
		{
			name: "no bad dates", total: 3,
			counts: DueCounts{Overdue: 3},
			want:   "Total 3: 3 overdue, 0 due today, 0 upcoming, 0 stalled, 0 bad dates.",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			// As many items as the total, so the limit does not cut the list.
			items := make([]DueItem, tc.total)
			for i := range items {
				items[i] = item
			}
			ans := DueAnswer{
				Today: "2026-11-28", Days: 7, Scope: "all", Total: tc.total,
				Counts: tc.counts, Items: items,
			}
			lines := dueTextLines(formatDueText(ans))
			if last := lines[len(lines)-1]; last != tc.want {
				t.Fatalf("last line = %q, want %q", last, tc.want)
			}
		})
	}
}

// TestFormatDueTextLimitCut checks the "Showing N of M." note.
//
// @created-by T011
// @spec FR-018
func TestFormatDueTextLimitCut(t *testing.T) {
	t.Parallel()
	items := make([]DueItem, 20)
	for i := range items {
		items[i] = DueItem{
			Title: "Note", DueDate: "2026-11-25", Marks: []string{"overdue"}, DaysLate: 3,
			Path: "n.md", Source: "notes", Scope: "team",
		}
	}
	ans := DueAnswer{
		Today: "2026-11-28", Days: 7, Scope: "all", Total: 32,
		Counts: DueCounts{Overdue: 32}, Items: items,
	}
	lines := dueTextLines(formatDueText(ans))
	if last := lines[len(lines)-1]; !strings.Contains(last, "Showing 20 of 32.") ||
		!strings.Contains(last, "Total 32:") {
		t.Fatalf("last line = %q, want the counts line with %q", last, "Showing 20 of 32.")
	}

	ans.Total = 20
	ans.Counts = DueCounts{Overdue: 20}
	if got := formatDueText(ans); strings.Contains(got, "Showing") {
		t.Fatalf("all items shown, but the text has a Showing note: %q", got)
	}
}

// TestFormatDueTextEmpty checks the text for an empty list.
//
// @created-by T011
// @spec FR-018
func TestFormatDueTextEmpty(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		days int
		want string
	}{
		{name: "window of seven days", days: 7, want: "Nothing is due in the next 7 days."},
		{name: "today only", days: 0, want: "Nothing is due today."},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ans := DueAnswer{Today: "2026-11-28", Days: tc.days, Scope: "all", Items: []DueItem{}}
			lines := dueTextLines(formatDueText(ans))
			if len(lines) != 2 || lines[0] != tc.want {
				t.Fatalf("lines = %q, want first line %q and a counts line", lines, tc.want)
			}
			wantCounts := "Total 0: 0 overdue, 0 due today, 0 upcoming, 0 stalled, 0 bad dates."
			if lines[1] != wantCounts {
				t.Fatalf("counts line = %q, want %q", lines[1], wantCounts)
			}
		})
	}
}
