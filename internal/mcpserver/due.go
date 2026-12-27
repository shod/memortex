package mcpserver

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/shod/memortex/internal/store"
)

// Defaults of the due settings. They copy the defaults of the config [due] table, because
// mcpserver must not import config.
//
// @created-by T007
// @spec FR-002
// @spec FR-006
const (
	defaultDueDateField       = "next_action_date"
	defaultDueOwnerField      = "owner"
	defaultDueNextActionField = "next_action"
	defaultDueStatusField     = "status"
	defaultDueDays            = 7
	defaultDueStallDays       = 14
)

// DueSettings are the resolved [due] settings. The fields match config.Due.
//
// @created-by T007
// @spec FR-002
// @spec FR-003
// @spec FR-004
// @spec FR-006
// @spec FR-007
type DueSettings struct {
	// DateField is the frontmatter key of the due date.
	DateField string
	// OwnerField is the frontmatter key of the owner.
	OwnerField string
	// NextActionField is the frontmatter key of the next action.
	NextActionField string
	// StatusField is the frontmatter key of the status.
	StatusField string
	// ClosedStatuses are the status values that close a note. An empty list turns the rule off.
	ClosedStatuses []string
	// Days is the default window in days.
	Days int
	// StallDays is the number of days without change after which a note is stalled. 0 turns the rule off.
	StallDays int
}

// DefaultDueSettings returns the settings with every default. The app test compares it with
// the config defaults, so the two copies cannot drift.
//
// @created-by T007
// @modified-by T017
func DefaultDueSettings() DueSettings {
	return DueSettings{
		DateField:       defaultDueDateField,
		OwnerField:      defaultDueOwnerField,
		NextActionField: defaultDueNextActionField,
		StatusField:     defaultDueStatusField,
		ClosedStatuses:  []string{"done", "closed", "cancelled"},
		Days:            defaultDueDays,
		StallDays:       defaultDueStallDays,
	}
}

// WithDueSettings sets the [due] settings of the due items tool. The default is the
// config default.
//
// @created-by T007
// @spec FR-002
func WithDueSettings(set DueSettings) Option {
	return func(s *Server) { s.due = set }
}

// DueQuery is the request of SelectDue.
//
// @created-by T007
type DueQuery struct {
	// Scope is "personal", "team" or "all".
	Scope string
	// Owner filters by owner, case-folded. Empty means no filter.
	Owner string
	// Days is the window in days. nil means DueSettings.Days.
	Days *int
	// Limit is the maximum number of items. nil means 20.
	Limit *int
}

// DueArgs is the argument set of Server.Due, the same as the list_due tool.
//
// @created-by T016
type DueArgs = DueQuery

// Due returns the due items of the markdown notes, with the text of the list_due answer. It
// opens the store with the server opener, reads "today" from the server clock and returns the
// same errors as the list_due tool.
//
// @created-by T016
// @spec FR-018
// @spec FR-019
func (s *Server) Due(ctx context.Context, a DueArgs) (DueAnswer, string, error) {
	st, err := s.getStore(ctx)
	if err != nil {
		return DueAnswer{}, "", err
	}
	// Check the input first, so a bad scope never reaches the store.
	p, err := resolveDueQuery(s.due, a)
	if err != nil {
		return DueAnswer{}, "", userError(err.Error())
	}
	hidden, err := s.hidesAll(ctx, st)
	if err != nil {
		return DueAnswer{}, "", err
	}
	var notes []store.DueNote
	if !hidden {
		// Team-only mode without a valid allowlist: no note (FR-025).
		notes, err = st.DueNotes(ctx, p.scope)
		if err != nil {
			return DueAnswer{}, "", err
		}
	}
	ans, err := SelectDue(notes, s.due, a, s.now())
	if err != nil {
		return DueAnswer{}, "", userError(err.Error())
	}
	if hidden {
		ans.scopeFields = hiddenScopeFields(a.Scope)
	}
	return ans, formatDueText(ans), nil
}

// DueItem is one item of the due items answer.
//
// @created-by T007
type DueItem struct {
	Title         string   `json:"title"`
	Owner         string   `json:"owner,omitempty"`
	NextAction    string   `json:"next_action,omitempty"`
	DueDate       string   `json:"due_date,omitempty"`
	Marks         []string `json:"marks"`
	DaysLate      int      `json:"days_late,omitempty"`
	DaysLeft      *int     `json:"days_left,omitempty"`
	DaysUnchanged int      `json:"days_unchanged,omitempty"`
	Changed       string   `json:"changed"`
	Path          string   `json:"path"`
	Source        string   `json:"source"`
	Scope         string   `json:"scope"`
	CardID        int64    `json:"card_id,omitempty"`
}

// DueCounts are the totals of the due items answer.
//
// @created-by T007
type DueCounts struct {
	Overdue  int `json:"overdue"`
	DueToday int `json:"due_today"`
	Upcoming int `json:"upcoming"`
	Stalled  int `json:"stalled"`
	BadDates int `json:"bad_dates"`
}

// DueAnswer is the answer of SelectDue.
//
// @created-by T007
// @modified-by T013
type DueAnswer struct {
	scopeFields
	Today  string    `json:"today"`
	Days   int       `json:"days"`
	Scope  string    `json:"scope"`
	Owner  string    `json:"owner,omitempty"`
	Total  int       `json:"total"`
	Counts DueCounts `json:"counts"`
	// Items is never nil, so it encodes as [] and not as null.
	Items []DueItem `json:"items"`
}

// parseDueDate parses a frontmatter value as a calendar date (research R3). Only a string is
// valid. Its first 10 characters must parse with time.DateOnly, and the rest must be empty,
// start with "T" or start with a space. A time and a zone are ignored.
//
// @created-by T007
// @modified-by T013
// @spec FR-002
func parseDueDate(v any) (time.Time, bool) {
	s, ok := v.(string)
	if !ok || len(s) < len(time.DateOnly) {
		return time.Time{}, false
	}
	rest := s[len(time.DateOnly):]
	if rest != "" && rest[0] != 'T' && rest[0] != ' ' {
		return time.Time{}, false
	}
	d, err := time.Parse(time.DateOnly, s[:len(time.DateOnly)])
	if err != nil {
		return time.Time{}, false
	}
	return d, true
}

// formatDueText renders the text content of the list_due tool: one line per item, then the
// counts line. With no items, the first line says that nothing is due.
//
// @created-by T011
// @modified-by T015
// @spec FR-018
func formatDueText(ans DueAnswer) string {
	var b strings.Builder
	if len(ans.Items) == 0 {
		if ans.Days == 0 {
			b.WriteString("Nothing is due today.\n")
		} else {
			fmt.Fprintf(&b, "Nothing is due in the next %d days.\n", ans.Days)
		}
	}
	for _, it := range ans.Items {
		b.WriteString(formatDueLine(it))
		b.WriteByte('\n')
	}
	b.WriteString(formatDueCounts(ans))
	b.WriteByte('\n')
	return b.String()
}

// formatDueLine renders one item line. A missing field is left out of the line.
//
// @created-by T015
// @spec FR-018
func formatDueLine(it DueItem) string {
	date := it.DueDate
	if date == "" {
		date = "no date"
	}
	parts := []string{formatDueMarks(it), date, it.Title}
	if it.Owner != "" {
		parts = append(parts, "owner: "+it.Owner)
	}
	if it.NextAction != "" {
		parts = append(parts, "next: "+it.NextAction)
	}
	parts = append(parts, fmt.Sprintf("%s (%s, %s)", it.Path, it.Source, it.Scope))
	if it.CardID != 0 {
		parts = append(parts, fmt.Sprintf("card %d", it.CardID))
	}
	return strings.Join(parts, " | ")
}

// formatDueMarks renders the mark part of an item line, for example "OVERDUE 3d, STALLED 20d".
//
// @created-by T015
// @spec FR-018
func formatDueMarks(it DueItem) string {
	labels := make([]string, 0, len(it.Marks))
	for _, m := range it.Marks {
		switch m {
		case "overdue":
			labels = append(labels, fmt.Sprintf("OVERDUE %dd", it.DaysLate))
		case "due_today":
			labels = append(labels, "TODAY")
		case "upcoming":
			days := 0
			if it.DaysLeft != nil {
				days = *it.DaysLeft
			}
			labels = append(labels, fmt.Sprintf("UPCOMING %dd", days))
		case "stalled":
			labels = append(labels, fmt.Sprintf("STALLED %dd", it.DaysUnchanged))
		}
	}
	return strings.Join(labels, ", ")
}

// formatDueCounts renders the counts line. It adds "Showing N of M." when the limit cut the list.
//
// @created-by T015
// @spec FR-018
func formatDueCounts(ans DueAnswer) string {
	c := ans.Counts
	badWord := "bad dates"
	if c.BadDates == 1 {
		badWord = "bad date"
	}
	line := fmt.Sprintf("Total %d: %d overdue, %d due today, %d upcoming, %d stalled, %d %s.",
		ans.Total, c.Overdue, c.DueToday, c.Upcoming, c.Stalled, c.BadDates, badWord)
	if len(ans.Items) < ans.Total {
		line += fmt.Sprintf(" Showing %d of %d.", len(ans.Items), ans.Total)
	}
	return line
}
