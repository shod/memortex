package tui

import (
	"context"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/shod/memortex/pkg/apiproto"
)

// @created-by T017
//
// Golden view tests of the search and card screens at 80×24 with plain
// (no color) styles (research R2). The files live in testdata/*.golden.
// Run `go test ./internal/tui/ -run Golden -update` to rewrite them, then
// review the diff by hand.

// update rewrites the golden files instead of comparing with them.
var update = flag.Bool("update", false, "rewrite golden files")

// goldenWidth and goldenHeight are the window size of the golden views.
const (
	goldenWidth  = 80
	goldenHeight = 24
)

// normalizeNewlines turns \r\n into \n, so a Windows checkout compares well.
//
// @created-by T017
func normalizeNewlines(s string) string { return strings.ReplaceAll(s, "\r\n", "\n") }

// assertGolden compares got with testdata/<name>. With -update it writes the
// file (with \n line ends) instead. A missing or different file fails the test
// with both texts.
//
// @created-by T017
func assertGolden(t *testing.T, name, got string) {
	t.Helper()
	got = normalizeNewlines(got)
	path := filepath.Join("testdata", name)
	if *update {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatalf("create golden dir: %v", err)
		}
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatalf("write golden file: %v", err)
		}
		return
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("golden file %s is missing (%v); run with -update to create it.\ngot:\n%s", path, err, got)
	}
	if want := normalizeNewlines(string(raw)); want != got {
		t.Fatalf("view differs from %s; run with -update to rewrite it.\n--- want ---\n%s\n--- got ---\n%s", path, want, got)
	}
}

// goldenWindow sets the window to 80×24.
//
// @created-by T017
func goldenWindow(m Model) Model {
	m, _ = send(m, tea.WindowSizeMsg{Width: goldenWidth, Height: goldenHeight})
	return m
}

// requireIdle fails when a search is still running, so the view has no spinner frame.
//
// @created-by T017
func requireIdle(t *testing.T, m Model) {
	t.Helper()
	if m.search.searching {
		t.Fatal("the search is still running; the view would show a spinner frame")
	}
}

// @modified-by review-phase-3
func TestGoldenSearchList(t *testing.T) {
	fb := runningBackend()
	fb.OnSearch = func(_ context.Context, p apiproto.SearchParams) (apiproto.SearchAnswer, error) {
		return apiproto.SearchAnswer{Query: p.Query, Hits: makeHits("Card", 8)}, nil
	}
	// The list has the focus, so the bottom line shows the contract line (FR-050).
	m := goldenWindow(focusList(doSearch(connectedModel(t, fb), "sqlite")))
	requireIdle(t, m)
	assertGolden(t, "search_list.golden", viewText(m))
}

func TestGoldenSearchEmpty(t *testing.T) {
	fb := runningBackend()
	fb.OnSearch = func(_ context.Context, p apiproto.SearchParams) (apiproto.SearchAnswer, error) {
		return apiproto.SearchAnswer{Query: p.Query}, nil
	}
	m := goldenWindow(doSearch(connectedModel(t, fb), "nothing here"))
	requireIdle(t, m)
	assertGolden(t, "search_empty.golden", viewText(m))
}

func TestGoldenCardFull(t *testing.T) {
	m := goldenWindow(cardScreen(t, cardBackend(), fullCard(3)))
	if m.screen != screenCard {
		t.Fatalf("screen = %v, want the card screen", m.screen)
	}
	assertGolden(t, "card_full.golden", viewText(m))
}

// TestGoldenCardMarkedWrong checks the card with the feedback line.
//
// @created-by T050
// @spec FR-008
func TestGoldenCardMarkedWrong(t *testing.T) {
	c := fullCard(3)
	c.Feedback = &apiproto.Feedback{Useful: 1, Wrong: 3, MarkedWrong: true}
	m := goldenWindow(cardScreen(t, cardBackend(), c))
	assertGolden(t, "card_marked_wrong.golden", viewText(m))
}
