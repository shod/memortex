package tui

import (
	"strings"
	"testing"

	"github.com/shod/memortex/pkg/apiproto"
)

// TestExchangeLinesMoreWarnings checks the folder-level location and the
// "and N more" line.
//
// @created-by T058
// @spec FR-021
func TestExchangeLinesMoreWarnings(t *testing.T) {
	ex := exchangeAnswer()
	ex.Warnings = []apiproto.ExchangeWarning{{Kind: "folder_unavailable", Message: "sync folder is not available, run skipped"}}
	ex.WarningsTotal = 21
	text := strings.Join(exchangeLines(ex, func(apiproto.Time) string { return "" }), "\n")
	for _, want := range []string{"  warning: sync folder: sync folder is not available, run skipped", "  ... and 20 more warnings"} {
		if !strings.Contains(text, want) {
			t.Errorf("lines have no %q:\n%s", want, text)
		}
	}
}
