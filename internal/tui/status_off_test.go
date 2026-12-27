package tui

import (
	"strings"
	"testing"

	"github.com/shod/memortex/pkg/apiproto"
)

// @created-by T023
//
// Tests of the rows of the off collectors on the status screen
// (specs/042-agent-collector-switch/contracts/outputs.md, "TUI", FR-009).

// TestStatusScreenShowsOneRowPerOffCollector checks the row text of each entry,
// also of a kind with no source row (all counts zero).
//
// @created-by T023
// @spec FR-009
func TestStatusScreenShowsOneRowPerOffCollector(t *testing.T) {
	answer := statusAnswer()
	answer.CollectorsOff = []apiproto.CollectorOff{
		{Kind: "codex", Sources: 1, Sessions: 12, Segments: 40, Cards: 31, Waiting: 3},
		{Kind: "cursor"},
	}
	m := statusScreenModel(t, statusBackend(&answer))
	wantView(t, m,
		"codex  disabled (config) · 12 sessions · 31 cards · 3 waiting",
		"cursor  disabled (config) · 0 sessions · 0 cards · 0 waiting",
		"Warnings 1",
	)
	if n := strings.Count(viewText(m), "disabled (config)"); n != 2 {
		t.Errorf("rows of off collectors = %d, want 2:\n%s", n, viewText(m))
	}
}

// TestStatusScreenWithoutOffCollectorsHasNoRow checks that an answer without the
// field collectors_off adds no row.
//
// @created-by T023
// @spec FR-009
func TestStatusScreenWithoutOffCollectorsHasNoRow(t *testing.T) {
	answer := statusAnswer()
	m := statusScreenModel(t, statusBackend(&answer))
	if v := viewText(m); strings.Contains(v, "disabled (config)") {
		t.Fatalf("view shows an off collector without the field:\n%s", v)
	}
}

// TestStatusScreenSanitizesOffCollectorRow checks that control characters of the
// kind do not reach the terminal and that the row stays one line.
//
// @created-by T023
// @spec FR-009
func TestStatusScreenSanitizesOffCollectorRow(t *testing.T) {
	answer := statusAnswer()
	answer.CollectorsOff = []apiproto.CollectorOff{{Kind: "co\x1b]0;title\adex\r\n\x1b[2Jnext", Sessions: 1}}
	m := statusScreenModel(t, statusBackend(&answer))
	wantView(t, m, "codex next  disabled (config) · 1 sessions · 0 cards · 0 waiting")
	v := viewText(m)
	for _, bad := range []string{"title", "\x1b[2J", "\r"} {
		if strings.Contains(v, bad) {
			t.Errorf("view holds %q:\n%q", bad, v)
		}
	}
}
