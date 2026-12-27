package config

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// Default and allowed values of the [due] table.
//
// @created-by T003
// @spec FR-002
// @spec FR-003
// @spec FR-004
// @spec FR-006
// @spec FR-007
const (
	// DefaultDueDateField is the default due.date_field.
	DefaultDueDateField = "next_action_date"
	// DefaultDueOwnerField is the default due.owner_field.
	DefaultDueOwnerField = "owner"
	// DefaultDueNextActionField is the default due.next_action_field.
	DefaultDueNextActionField = "next_action"
	// DefaultDueStatusField is the default due.status_field.
	DefaultDueStatusField = "status"
	// DefaultDueDays is the default due.days.
	DefaultDueDays = 7
	// DefaultDueStallDays is the default due.stall_days.
	DefaultDueStallDays = 14
)

// DefaultDueClosedStatuses returns a new copy of the default
// due.closed_statuses.
//
// @created-by T003
// @spec FR-004
func DefaultDueClosedStatuses() []string {
	return []string{"done", "closed", "cancelled"}
}

// Due is the resolved [due] table: the frontmatter keys that mark a tracked
// note and the windows of the due items answer.
//
// @created-by T003
// @spec FR-002
// @spec FR-003
// @spec FR-004
// @spec FR-006
// @spec FR-007
type Due struct {
	// DateField is the frontmatter key of the due date.
	DateField string
	// OwnerField is the frontmatter key of the owner.
	OwnerField string
	// NextActionField is the frontmatter key of the next action.
	NextActionField string
	// StatusField is the frontmatter key of the status.
	StatusField string
	// ClosedStatuses are the status values that close a note. An empty list
	// turns the rule off.
	ClosedStatuses []string
	// Days is the default window in days, 0..365.
	Days int
	// StallDays is the number of days without change after which a tracked note
	// is stalled, 0..3650. 0 turns the rule off.
	StallDays int
}

// Limits of the [due] table.
//
// @created-by T004
// @spec FR-006
const (
	maxDueFieldLen   = 100
	maxDueDays       = 365
	maxDueStallDays  = 3650
	dueFieldMinChars = 1
)

// rawDue is the [due] table. A pointer tells a key that is not set from a key
// that is set to its zero value.
//
// @created-by T004
// @spec FR-002
// @spec FR-003
// @spec FR-004
// @spec FR-006
// @spec FR-007
type rawDue struct {
	DateField       *string   `toml:"date_field"`
	OwnerField      *string   `toml:"owner_field"`
	NextActionField *string   `toml:"next_action_field"`
	StatusField     *string   `toml:"status_field"`
	ClosedStatuses  *[]string `toml:"closed_statuses"`
	Days            *int      `toml:"days"`
	StallDays       *int      `toml:"stall_days"`
}

// defaultDue returns the [due] table with every default.
//
// @created-by T004
// @spec FR-002
func defaultDue() Due {
	return Due{
		DateField:       DefaultDueDateField,
		OwnerField:      DefaultDueOwnerField,
		NextActionField: DefaultDueNextActionField,
		StatusField:     DefaultDueStatusField,
		ClosedStatuses:  DefaultDueClosedStatuses(),
		Days:            DefaultDueDays,
		StallDays:       DefaultDueStallDays,
	}
}

// resolveDue applies the defaults and checks the [due] table. A bad value
// returns an error with the position of its key.
//
// @created-by T004
// @spec FR-002
// @spec FR-003
// @spec FR-004
// @spec FR-006
// @spec FR-007
func resolveDue(path string, data []byte, raw *rawDue) (Due, error) {
	due := defaultDue()
	if raw == nil {
		return due, nil
	}
	problem := func(key, format string, args ...any) error {
		line, col := tableKeyPosition(data, "due", key)
		return &Error{Path: path, Line: line, Column: col, Msg: "due." + key + ": " + fmt.Sprintf(format, args...)}
	}
	fields := []struct {
		key string
		in  *string
		out *string
	}{
		{"date_field", raw.DateField, &due.DateField},
		{"owner_field", raw.OwnerField, &due.OwnerField},
		{"next_action_field", raw.NextActionField, &due.NextActionField},
		{"status_field", raw.StatusField, &due.StatusField},
	}
	for _, f := range fields {
		if f.in == nil {
			continue
		}
		n := utf8.RuneCountInString(strings.TrimSpace(*f.in))
		if n < dueFieldMinChars || utf8.RuneCountInString(*f.in) > maxDueFieldLen {
			return Due{}, problem(f.key, "must be %d..%d characters", dueFieldMinChars, maxDueFieldLen)
		}
		*f.out = *f.in
	}
	if raw.ClosedStatuses != nil {
		list := make([]string, 0, len(*raw.ClosedStatuses))
		for i, s := range *raw.ClosedStatuses {
			if strings.TrimSpace(s) == "" {
				return Due{}, problem("closed_statuses", "item %d is empty", i)
			}
			list = append(list, s)
		}
		due.ClosedStatuses = list
	}
	if v := raw.Days; v != nil {
		if *v < 0 || *v > maxDueDays {
			return Due{}, problem("days", "must be 0..%d, got %d", maxDueDays, *v)
		}
		due.Days = *v
	}
	if v := raw.StallDays; v != nil {
		if *v < 0 || *v > maxDueStallDays {
			return Due{}, problem("stall_days", "must be 0..%d, got %d", maxDueStallDays, *v)
		}
		due.StallDays = *v
	}
	return due, nil
}
