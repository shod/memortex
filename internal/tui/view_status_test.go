package tui

import (
	"testing"
	"time"

	"github.com/shod/memortex/pkg/apiproto"
)

// @created-by T030
//
// Golden view test of the status screen at 80×24 with plain styles (research
// R2, R9). The file lives in testdata/status.golden. It is created by T031 with
// `go test ./internal/tui/ -run Golden -update`; review it by hand.

// TestGoldenStatus checks the status screen with one warning and a paused
// carder (paused_budget with a resume time), US4 scenarios 1, 3 and 4.
//
// @created-by T030
func TestGoldenStatus(t *testing.T) {
	answer := statusAnswer() // one warning, carder paused_budget with a resume time
	m := goldenWindow(statusScreenModel(t, statusBackend(&answer)))
	if m.screen != screenStatus {
		t.Fatalf("screen = %v, want the status screen", m.screen)
	}
	assertGolden(t, "status.golden", viewText(m))
}

// TestGoldenStatusMCPFailures checks the MCP failures line with a count of 0
// and with a count above 0 and a last error.
//
// @created-by T056
// @spec FR-052
func TestGoldenStatusMCPFailures(t *testing.T) {
	cases := []struct {
		name     string
		failures apiproto.MCPFailures
		golden   string
	}{
		{"none", apiproto.MCPFailures{}, "status_mcp_none.golden"},
		{"some", apiproto.MCPFailures{Count24h: 3, Last: &apiproto.MCPFailureReport{
			Tool:  "brain_search",
			At:    apiproto.Time{Time: time.Date(2026, 11, 8, 10, 15, 0, 0, time.UTC)},
			Error: "daemon unreachable",
		}}, "status_mcp_failures.golden"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			answer := statusAnswer()
			answer.Warnings = nil
			answer.MCPFailures = tc.failures
			m := goldenWindow(statusScreenModel(t, statusBackend(&answer)))
			assertGolden(t, tc.golden, viewText(m))
		})
	}
}

// TestGoldenStatusQuality checks the status screen with the quality row.
//
// @created-by T050
// @spec FR-008
func TestGoldenStatusQuality(t *testing.T) {
	answer := statusAnswer()
	answer.Warnings = nil
	answer.Quality = &apiproto.QualityStatus{
		Status: "ok", BuiltAt: &apiproto.Time{Time: qualityBuiltAt}, ThinPct: 12, DupGroups: 3, Unused: 40, Wrong: 2,
	}
	m := goldenWindow(statusScreenModel(t, statusBackend(&answer)))
	assertGolden(t, "status_quality.golden", viewText(m))
}
