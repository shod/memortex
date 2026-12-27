package panel

import (
	"strings"
	"testing"

	"github.com/shod/memortex/pkg/apiproto"
)

// TestNewExchangeBlockMoreWarnings checks the folder-level location and the
// "and N more" line.
//
// @created-by T058
// @spec FR-021
func TestNewExchangeBlockMoreWarnings(t *testing.T) {
	ex := exchangeStatus()
	ex.Warnings = []apiproto.ExchangeWarning{{Kind: "folder_unavailable", Message: "sync folder is not available, run skipped"}}
	ex.WarningsTotal = 21
	text := strings.Join(newExchangeBlock(ex).Details, "\n")
	for _, want := range []string{"warning: sync folder: sync folder is not available, run skipped", "... and 20 more warnings"} {
		if !strings.Contains(text, want) {
			t.Errorf("details have no %q:\n%s", want, text)
		}
	}
}

// TestNewExchangeBlockExportFilter checks the export filter line in the details:
// the slugs joined by a comma, "all projects" for an empty list, and no line
// when the exchange is off.
//
// @created-by T018
// @spec FR-017
func TestNewExchangeBlockExportFilter(t *testing.T) {
	tests := []struct {
		name     string
		enabled  bool
		projects []string
		want     string // empty means no filter line at all
	}{
		{"one slug", true, []string{"a"}, "Export filter: a"},
		{"several slugs", true, []string{"a", "b"}, "Export filter: a, b"},
		{"empty list", true, nil, "Export filter: all projects"},
		{"exchange off", false, []string{"a"}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ex := exchangeStatus()
			ex.Enabled = tt.enabled
			ex.ExportProjects = tt.projects
			details := newExchangeBlock(ex).Details
			found := false
			for _, d := range details {
				if strings.TrimSpace(d) == tt.want {
					found = true
				}
			}
			text := strings.Join(details, "\n")
			if tt.want != "" && !found {
				t.Errorf("details have no line %q:\n%s", tt.want, text)
			}
			if tt.want == "" && strings.Contains(text, "Export filter") {
				t.Errorf("details have a filter line while the exchange is off:\n%s", text)
			}
		})
	}
}
