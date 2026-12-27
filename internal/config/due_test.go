package config

import (
	"reflect"
	"strconv"
	"strings"
	"testing"
)

// wantDueDefaults is the [due] table with every default applied.
//
// @created-by T003
// @spec FR-002
// @spec FR-003
// @spec FR-004
// @spec FR-006
// @spec FR-007
var wantDueDefaults = Due{
	DateField:       "next_action_date",
	OwnerField:      "owner",
	NextActionField: "next_action",
	StatusField:     "status",
	ClosedStatuses:  []string{"done", "closed", "cancelled"},
	Days:            7,
	StallDays:       14,
}

// TestDueDefaults checks that a config without the [due] table, and an empty
// table, give every default.
//
// @created-by T003
// @spec FR-002
// @spec FR-003
// @spec FR-004
// @spec FR-006
// @spec FR-007
func TestDueDefaults(t *testing.T) {
	tests := []struct{ name, content string }{
		{"no file content", ""},
		{"other table only", "[instance]\nname = 'x'\n"},
		{"empty table", "[due]\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg, _, err := writeWorktreeConfig(t, tt.content)
			if err != nil {
				t.Fatalf("Resolve error = %v, want nil", err)
			}
			if !reflect.DeepEqual(cfg.Due, wantDueDefaults) {
				t.Errorf("Due = %+v, want %+v", cfg.Due, wantDueDefaults)
			}
		})
	}
}

// TestDueOverrides checks that each key overrides only its own default.
//
// @created-by T003
// @spec FR-002
// @spec FR-003
// @spec FR-004
// @spec FR-006
// @spec FR-007
func TestDueOverrides(t *testing.T) {
	tests := []struct {
		name    string
		content string
		change  func(d *Due)
	}{
		{"date_field", "[due]\ndate_field = 'deadline'\n", func(d *Due) { d.DateField = "deadline" }},
		{"owner_field", "[due]\nowner_field = 'assignee'\n", func(d *Due) { d.OwnerField = "assignee" }},
		{"next_action_field", "[due]\nnext_action_field = 'todo'\n", func(d *Due) { d.NextActionField = "todo" }},
		{"status_field", "[due]\nstatus_field = 'state'\n", func(d *Due) { d.StatusField = "state" }},
		{"closed_statuses", "[due]\nclosed_statuses = ['Shipped', 'dropped']\n", func(d *Due) { d.ClosedStatuses = []string{"Shipped", "dropped"} }},
		{"closed_statuses empty", "[due]\nclosed_statuses = []\n", func(d *Due) { d.ClosedStatuses = []string{} }},
		{"days", "[due]\ndays = 30\n", func(d *Due) { d.Days = 30 }},
		{"days zero", "[due]\ndays = 0\n", func(d *Due) { d.Days = 0 }},
		{"days max", "[due]\ndays = 365\n", func(d *Due) { d.Days = 365 }},
		{"stall_days", "[due]\nstall_days = 30\n", func(d *Due) { d.StallDays = 30 }},
		{"stall_days zero", "[due]\nstall_days = 0\n", func(d *Due) { d.StallDays = 0 }},
		{"stall_days max", "[due]\nstall_days = 3650\n", func(d *Due) { d.StallDays = 3650 }},
		{"field of 100 characters", "[due]\nstatus_field = '" + strings.Repeat("a", 100) + "'\n", func(d *Due) { d.StatusField = strings.Repeat("a", 100) }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			want := wantDueDefaults
			want.ClosedStatuses = append([]string(nil), wantDueDefaults.ClosedStatuses...)
			tt.change(&want)
			cfg, _, err := writeWorktreeConfig(t, tt.content)
			if err != nil {
				t.Fatalf("Resolve error = %v, want nil", err)
			}
			if !reflect.DeepEqual(cfg.Due, want) {
				t.Errorf("Due = %+v, want %+v", cfg.Due, want)
			}
		})
	}
}

// TestDueClosedStatusesEmptyIsNotNil checks that closed_statuses = [] turns the
// rule off with an empty list, not the default list.
//
// @created-by T003
// @spec FR-004
func TestDueClosedStatusesEmptyIsNotNil(t *testing.T) {
	cfg, _, err := writeWorktreeConfig(t, "[due]\nclosed_statuses = []\n")
	if err != nil {
		t.Fatalf("Resolve error = %v, want nil", err)
	}
	if len(cfg.Due.ClosedStatuses) != 0 {
		t.Errorf("ClosedStatuses = %v, want an empty list", cfg.Due.ClosedStatuses)
	}
}

// TestDueInvalid checks the errors of the [due] table: the message and the
// position of the key.
//
// @created-by T003
// @spec FR-002
// @spec FR-003
// @spec FR-004
// @spec FR-006
// @spec FR-007
func TestDueInvalid(t *testing.T) {
	long := strings.Repeat("a", 101)
	tests := []struct {
		name    string
		content string
		line    int
		msg     string
	}{
		{"date_field empty", "[due]\ndate_field = ''\n", 2, "due.date_field: must be 1..100 characters"},
		{"date_field blank", "[due]\ndate_field = '   '\n", 2, "due.date_field: must be 1..100 characters"},
		{"date_field long", "[due]\ndate_field = '" + long + "'\n", 2, "due.date_field: must be 1..100 characters"},
		{"owner_field empty", "[due]\nowner_field = ''\n", 2, "due.owner_field: must be 1..100 characters"},
		{"owner_field long", "[due]\nowner_field = '" + long + "'\n", 2, "due.owner_field: must be 1..100 characters"},
		{"next_action_field blank", "[due]\nnext_action_field = ' '\n", 2, "due.next_action_field: must be 1..100 characters"},
		{"next_action_field long", "[due]\nnext_action_field = '" + long + "'\n", 2, "due.next_action_field: must be 1..100 characters"},
		{"status_field empty", "[due]\nstatus_field = ''\n", 2, "due.status_field: must be 1..100 characters"},
		{"status_field long", "[due]\nstatus_field = '" + long + "'\n", 2, "due.status_field: must be 1..100 characters"},
		{"days negative", "[due]\ndays = -1\n", 2, "due.days: must be 0..365, got -1"},
		{"days too big", "[due]\ndays = 366\n", 2, "due.days: must be 0..365, got 366"},
		{"stall_days negative", "[due]\nstall_days = -5\n", 2, "due.stall_days: must be 0..3650, got -5"},
		{"stall_days too big", "[due]\nstall_days = 3651\n", 2, "due.stall_days: must be 0..3650, got 3651"},
		{"closed_statuses blank item", "[due]\nclosed_statuses = ['done', '  ']\n", 2, "due.closed_statuses: item 1 is empty"},
		{"closed_statuses first item empty", "[due]\nclosed_statuses = ['']\n", 2, "due.closed_statuses: item 0 is empty"},
		{"unknown key", "[due]\nbogus = 1\n", 2, "unknown key due.bogus"},
		{"key after other lines", "[due]\ndays = 7\n\nstall_days = 99999\n", 4, "due.stall_days: must be 0..3650, got 99999"},
		{"indented key", "[due]\n  days = 400\n", 2, "due.days: must be 0..365, got 400"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, path, err := writeWorktreeConfig(t, tt.content)
			col := 1
			if strings.Contains(tt.content, "\n  ") {
				col = 3
			}
			wantError(t, err, path, tt.line, col, tt.msg)
		})
	}
}

// TestDueFieldLengthCountsCharacters checks that the 100-character limit counts
// characters, not bytes.
//
// @created-by T003
// @spec FR-002
func TestDueFieldLengthCountsCharacters(t *testing.T) {
	name := strings.Repeat("ä", 100)
	cfg, _, err := writeWorktreeConfig(t, "[due]\nowner_field = '"+name+"'\n")
	if err != nil {
		t.Fatalf("Resolve error = %v, want nil for 100 characters (%d bytes)", err, len(name))
	}
	if cfg.Due.OwnerField != name {
		t.Errorf("OwnerField = %q, want %q", cfg.Due.OwnerField, name)
	}
}

// TestDueErrorText checks the full text of one [due] error, with the position.
//
// @created-by T003
// @spec FR-006
func TestDueErrorText(t *testing.T) {
	_, path, err := writeWorktreeConfig(t, "[due]\ndays = 366\n")
	want := "config error: " + path + ":2:1: due.days: must be 0..365, got " + strconv.Itoa(366)
	if err == nil || err.Error() != want {
		t.Errorf("error = %v, want %q", err, want)
	}
}
