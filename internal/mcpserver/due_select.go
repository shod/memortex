package mcpserver

import (
	"errors"
	"path"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/shod/memortex/internal/store"
)

// defaultDueLimit is the default maximum number of items.
//
// @created-by T014
const defaultDueLimit = 20

// dueParams are the checked and resolved values of a DueQuery.
//
// @created-by T014
type dueParams struct {
	scope string
	// owner is the trimmed owner filter. Empty means no filter.
	owner string
	days  int
	limit int
}

// dueEntry is a note that has a due date mark, with its sort key.
//
// @created-by T014
type dueEntry struct {
	item DueItem
	// date is the due date. It is the sort key of group 1.
	date time.Time
	// changed is the change time. It is the sort key of group 2.
	changed time.Time
	// dated is true for group 1: a valid due date inside the window.
	dated bool
}

// resolveDueQuery checks the query and fills the defaults (research R12).
//
// @created-by T014
// @spec FR-013
// @spec FR-017
func resolveDueQuery(set DueSettings, q DueQuery) (dueParams, error) {
	p := dueParams{scope: q.Scope, days: set.Days, limit: defaultDueLimit}
	if p.scope == "" {
		p.scope = "all"
	}
	switch p.scope {
	case "personal", "team", "all":
	default:
		return p, errors.New("invalid scope: must be personal, team or all")
	}
	if q.Days != nil {
		p.days = *q.Days
	}
	if p.days < 0 || p.days > 365 {
		return p, errors.New("invalid days: must be 0–365")
	}
	if q.Limit != nil {
		p.limit = *q.Limit
	}
	if p.limit < 1 || p.limit > 100 {
		return p, errors.New("invalid limit: must be 1–100")
	}
	if q.Owner != "" {
		p.owner = strings.TrimSpace(q.Owner)
		if n := utf8.RuneCountInString(p.owner); n < 1 || n > 200 {
			return p, errors.New("invalid owner: must be 1–200 characters")
		}
	}
	return p, nil
}

// lessDueEntry returns the order of research R8: group 1 (dated) first, by due date and then
// by path; group 2 (stalled, no date in the window) after it, by change time and then by path.
//
// @created-by T024
// @spec FR-010
// @spec FR-016
func lessDueEntry(entries []dueEntry) func(i, j int) bool {
	return func(i, j int) bool {
		a, b := entries[i], entries[j]
		if a.dated != b.dated {
			return a.dated
		}
		if a.dated {
			if !a.date.Equal(b.date) {
				return a.date.Before(b.date)
			}
		} else if !a.changed.Equal(b.changed) {
			return a.changed.Before(b.changed)
		}
		return a.item.Path < b.item.Path
	}
}

// SelectDue picks the due items from the notes (data-model Rules 1-7, research R8).
// All day counts use calendar dates in the zone of today (research R4).
//
// @created-by T007
// @modified-by T014
// @modified-by T024
// @spec FR-004
// @spec FR-005
// @spec FR-010
// @spec FR-016
func SelectDue(notes []store.DueNote, set DueSettings, q DueQuery, today time.Time) (DueAnswer, error) {
	p, err := resolveDueQuery(set, q)
	if err != nil {
		return DueAnswer{}, err
	}
	ans := DueAnswer{
		scopeFields: defaultScopeFields(p.scope),
		Today:       civilDate(today).Format(time.DateOnly),
		Days:        p.days,
		Scope:       p.scope,
		Owner:       p.owner,
		Items:       []DueItem{},
	}
	var entries []dueEntry
	for _, n := range notes {
		if p.scope != "all" && n.Scope != p.scope {
			continue
		}
		if e, ok := evalDueNote(n, set, p, today, &ans.Counts); ok {
			entries = append(entries, e)
		}
	}
	sort.SliceStable(entries, lessDueEntry(entries))
	ans.Total = len(entries)
	for i := 0; i < len(entries) && i < p.limit; i++ {
		ans.Items = append(ans.Items, entries[i].item)
	}
	return ans, nil
}

// evalDueNote applies the rules 1-7 to one note. It adds to the counts and returns the entry
// when the note has at least one mark.
//
// @created-by T014
// @modified-by T024
func evalDueNote(n store.DueNote, set DueSettings, p dueParams, today time.Time, counts *DueCounts) (dueEntry, bool) {
	fm := n.Frontmatter
	if p.owner != "" && !ownerMatches(fm[set.OwnerField], p.owner) {
		return dueEntry{}, false
	}
	if isClosedStatus(fm[set.StatusField], set.ClosedStatuses) {
		return dueEntry{}, false
	}
	rawDate := fm[set.DateField]
	if !hasValue(rawDate) && !hasValue(fm[set.OwnerField]) && !hasValue(fm[set.NextActionField]) {
		return dueEntry{}, false
	}
	item := DueItem{
		Title:      dueTitle(n),
		Owner:      valueText(fm[set.OwnerField]),
		NextAction: valueText(fm[set.NextActionField]),
		Marks:      []string{},
		Changed:    n.ChangedAt.In(today.Location()).Format(time.DateOnly),
		Path:       n.Path,
		Source:     n.Source,
		Scope:      n.Scope,
		CardID:     n.CardID,
	}
	e := dueEntry{changed: n.ChangedAt}
	if hasValue(rawDate) {
		date, ok := parseDueDate(rawDate)
		if !ok {
			counts.BadDates++
		} else if mark, late, left := dateMark(date, civilDate(today), p.days); mark != "" {
			switch mark {
			case "overdue":
				counts.Overdue++
			case "due_today":
				counts.DueToday++
			default:
				counts.Upcoming++
			}
			item.DueDate = date.Format(time.DateOnly)
			item.Marks = append(item.Marks, mark)
			item.DaysLate = late
			if left >= 0 {
				item.DaysLeft = &left
			}
			e.date, e.dated = date, true
		}
	}
	// Rule 6: a stalled note gets the mark, also when it has a date mark.
	if days := daysUnchanged(n.ChangedAt, today); set.StallDays > 0 && days > set.StallDays {
		counts.Stalled++
		item.Marks = append(item.Marks, "stalled")
		item.DaysUnchanged = days
	}
	if len(item.Marks) == 0 {
		return dueEntry{}, false
	}
	e.item = item
	return e, true
}

// daysUnchanged returns the whole calendar days from the change date to today, both taken in
// the zone of today (research R4).
//
// @created-by T024
// @spec FR-007
func daysUnchanged(changed, today time.Time) int {
	return int(civilDate(today).Sub(civilDate(changed.In(today.Location()))).Hours() / 24)
}

// dateMark returns the date mark of a valid date, the days late and the days left (-1 when the
// mark has no days left). The mark is empty when the date is after the window (Rules 5).
//
// @created-by T014
func dateMark(date, today time.Time, days int) (mark string, late, left int) {
	diff := int(date.Sub(today).Hours() / 24)
	switch {
	case diff < 0:
		return "overdue", -diff, -1
	case diff == 0:
		return "due_today", 0, 0
	case diff <= days:
		return "upcoming", 0, diff
	default:
		return "", 0, -1
	}
}

// civilDate returns the calendar date of t, in its own zone, as midnight UTC. The difference of
// two such values is a whole number of days, so a daylight saving change cannot shift it.
//
// @created-by T014
func civilDate(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// dueTitle returns the title of the note. An empty title falls back to the file name (FR-011).
//
// @created-by T014
func dueTitle(n store.DueNote) string {
	if t := strings.TrimSpace(n.Title); t != "" {
		return t
	}
	return path.Base(n.Path)
}

// hasValue reports whether a frontmatter value is present and not empty.
//
// @created-by T014
func hasValue(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case string:
		return strings.TrimSpace(x) != ""
	case []any:
		return len(x) > 0
	default:
		return true
	}
}

// valueStrings returns the strings of a frontmatter value: one string, or the strings of a list.
//
// @created-by T014
func valueStrings(v any) []string {
	switch x := v.(type) {
	case string:
		return []string{x}
	case []string:
		return x
	case []any:
		var out []string
		for _, e := range x {
			if s, ok := e.(string); ok {
				out = append(out, s)
			}
		}
		return out
	default:
		return nil
	}
}

// valueText renders a frontmatter value as text. A list is joined with a comma and a space.
//
// @created-by T014
// @spec FR-003
func valueText(v any) string {
	parts := valueStrings(v)
	trimmed := make([]string, 0, len(parts))
	for _, s := range parts {
		if s = strings.TrimSpace(s); s != "" {
			trimmed = append(trimmed, s)
		}
	}
	return strings.Join(trimmed, ", ")
}

// ownerMatches reports whether the owner value matches the filter, trimmed and case-folded.
// A list matches when one of its strings matches (research R12).
//
// @created-by T014
// @spec FR-013
func ownerMatches(v any, filter string) bool {
	for _, s := range valueStrings(v) {
		if strings.EqualFold(strings.TrimSpace(s), filter) {
			return true
		}
	}
	return false
}

// isClosedStatus reports whether the status is a string equal, trimmed and case-folded, to
// one of the closed values (research R7).
//
// @created-by T014
// @spec FR-006
func isClosedStatus(v any, closed []string) bool {
	s, ok := v.(string)
	if !ok {
		return false
	}
	s = strings.TrimSpace(s)
	for _, c := range closed {
		if strings.EqualFold(s, strings.TrimSpace(c)) {
			return true
		}
	}
	return false
}
