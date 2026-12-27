package app

import (
	"strings"
	"testing"

	"github.com/shod/memortex/pkg/apiproto"
)

// TestExchangeLinesWarningLocationAndMore checks that a folder-level warning has no
// "/" prefix and that the list ends with the count of the hidden warnings.
//
// @created-by T058
// @spec FR-021
func TestExchangeLinesWarningLocationAndMore(t *testing.T) {
	ex := &apiproto.ExchangeStatus{
		Enabled: true,
		Warnings: []apiproto.ExchangeWarning{
			{Kind: "folder_unavailable", Message: "sync folder is not available, run skipped"},
			{Folder: "cloudpc--01J", Kind: "bad_header", Message: "bad header"},
		},
		WarningsTotal: 25,
	}
	_, lines := exchangeLines(ex)
	text := strings.Join(lines, "\n")
	for _, want := range []string{
		"  warning: sync folder: sync folder is not available, run skipped",
		"  warning: cloudpc--01J: bad header",
		"  ... and 23 more warnings",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("lines have no %q:\n%s", want, text)
		}
	}
}
