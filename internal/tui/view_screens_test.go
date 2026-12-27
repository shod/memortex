package tui

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/shod/memortex/pkg/apiproto"
)

// @created-by T020
// @spec FR-016 FR-020 FR-021 FR-022 FR-023 FR-024 FR-028 FR-029
//
// Screen tests of the visual refresh: the rules of
// specs/026-tui-visual-refresh/contracts/ui-visual.md "Screen rules" for
// Search, Recent, Card and Status, checked on the text of the view without
// color. Models are built in the default no-color theme; the models are sized
// with frameLines (view_frame_test.go).

// lineWith returns the first line that holds all the parts, or "" when none
// does.
//
// @created-by T020
func lineWith(lines []string, parts ...string) string {
	for _, l := range lines {
		ok := true
		for _, p := range parts {
			if !strings.Contains(l, p) {
				ok = false
				break
			}
		}
		if ok {
			return l
		}
	}
	return ""
}

// screenSearchModel returns the Search screen with the given hits in the list.
//
// @created-by T020
func screenSearchModel(t *testing.T, hits []apiproto.SearchHit) Model {
	t.Helper()
	m := connectedModel(t, runningBackend())
	m.search.hits, m.search.searched = hits, true
	return m
}

// typedHit builds one hit with a title, type and score.
//
// @created-by T020
func typedHit(id int64, title, typ string, score float64) apiproto.SearchHit {
	day := apiproto.Time{Time: time.Date(2026, 11, 5, 23, 30, 0, 0, time.UTC)}
	return apiproto.SearchHit{
		ShortCard: apiproto.ShortCard{
			ID: id, Title: title, Summary: "summary", Type: typ, Project: "alpha", Date: day,
		},
		Score: score,
	}
}

// TestScreensSearch checks the Search rows: the score meter, the type glyphs
// and the "+ N more" line.
//
// @created-by T020
// @spec FR-016 FR-020 FR-021 FR-022
func TestScreensSearch(t *testing.T) {
	typed := screenSearchModel(t, []apiproto.SearchHit{
		typedHit(1, "Score row", "decision", 0.84),
		typedHit(2, "Note row", "note", 0.60),
		typedHit(3, "Fix row", "error_fix", 0.40),
		typedHit(4, "Person row", "person", 0.20),
	})
	lines := frameLines(typed, 80, 24)

	t.Run("score meter and number", func(t *testing.T) {
		if l := lineWith(lines, "Score row"); !strings.Contains(l, "▮▮▮▮▯ 0.84") {
			t.Errorf("row of score 0.84 lacks %q: %q", "▮▮▮▮▯ 0.84", l)
		}
	})

	for _, tc := range []struct{ title, want string }{
		{"Score row", "◆ decision"},
		{"Note row", "○ note"},
		{"Fix row", "▲ error_fix"},
		{"Person row", "◎ person"},
	} {
		t.Run("type glyph "+tc.want, func(t *testing.T) {
			if l := lineWith(lines, tc.title); !strings.Contains(l, tc.want) {
				t.Errorf("row %q lacks %q: %q", tc.title, tc.want, l)
			}
		})
	}

	t.Run("unknown type has no glyph", func(t *testing.T) {
		l := lineWith(lines, "Person row")
		if !strings.Contains(l, "person") {
			t.Fatalf("row of the unknown type lacks %q: %q", "person", l)
		}
		if regexp.MustCompile(`[◆○▲●■□] person`).MatchString(l) {
			t.Errorf("unknown type %q has a glyph: %q", "person", l)
		}
	})

	t.Run("plus N more when more results exist", func(t *testing.T) {
		const total = 20
		hits := make([]apiproto.SearchHit, total)
		for i := range hits {
			hits[i] = typedHit(int64(i+1), fmt.Sprintf("More %02d", i+1), "note", 0.5)
		}
		more := frameLines(screenSearchModel(t, hits), 80, 24)
		rowRe := regexp.MustCompile(`More \d\d`)
		shown := 0
		for _, l := range more {
			if rowRe.MatchString(l) {
				shown++
			}
		}
		if shown == 0 || shown >= total {
			t.Fatalf("setup: %d of %d rows are shown, want some but not all:\n%s", shown, total, strings.Join(more, "\n"))
		}
		re := regexp.MustCompile(`\+ (\d+) more`)
		var got string
		for _, l := range more {
			if mt := re.FindStringSubmatch(l); mt != nil {
				got = mt[1]
			}
		}
		if got == "" {
			t.Fatalf("no %q line:\n%s", "+ N more", strings.Join(more, "\n"))
		}
		if n, _ := strconv.Atoi(got); n != total-shown {
			t.Errorf("+ %s more, want + %d more (%d hits, %d rows shown)", got, total-shown, total, shown)
		}
	})

	t.Run("no more line when all results fit", func(t *testing.T) {
		re := regexp.MustCompile(`\+ \d+ more`)
		for _, l := range lines {
			if re.MatchString(l) {
				t.Errorf("unexpected more line: %q", l)
			}
		}
	})
}

// TestScreensRecent checks the day heading rule and the empty project mark.
//
// @created-by T020
// @spec FR-023
func TestScreensRecent(t *testing.T) {
	fb := runningBackend()
	fb.OnCards = func(context.Context, apiproto.CardParams) (apiproto.CardPage, error) {
		return apiproto.CardPage{Cards: feedDayCards()}, nil
	}
	m, _ := send(connectedModel(t, fb), key("2"))
	lines := frameLines(m, 80, 24)

	t.Run("day heading rule reaches the frame", func(t *testing.T) {
		l := lineWith(lines, "today ╌")
		if l == "" {
			t.Fatalf("no day heading %q:\n%s", "today ╌", strings.Join(lines, "\n"))
		}
		inner := strings.TrimSuffix(strings.TrimRight(l, " "), "│")
		inner = strings.TrimSuffix(inner, " ") // the mockup keeps one space before the frame
		if !strings.HasSuffix(inner, "╌") {
			t.Errorf("the rule of %q does not reach the frame: %q", "today", l)
		}
	})

	t.Run("card without a project shows a dash", func(t *testing.T) {
		l := lineWith(lines, "Set up the repository")
		if l == "" {
			t.Fatalf("no row of the card without a project:\n%s", strings.Join(lines, "\n"))
		}
		if !strings.Contains(l, "—") {
			t.Errorf("row lacks %q for the empty project: %q", "—", l)
		}
	})
}

// TestScreensCard checks the pinned mark, the meta line, the section titles
// and the keyword chips.
//
// @created-by T020
// @spec FR-024
func TestScreensCard(t *testing.T) {
	c := fullCard(3)
	c.Importance, c.Pinned = 4, true
	c.Keywords = []string{"sqlite", "search", "fts5"}
	lines := frameLines(cardScreen(t, cardBackend(), c), 120, 40)

	t.Run("pinned mark", func(t *testing.T) {
		if l := lineWith(lines, "Title 3"); !strings.Contains(l, "◆ pinned") {
			t.Errorf("title line lacks %q: %q", "◆ pinned", l)
		}
	})

	t.Run("meta line with importance meter", func(t *testing.T) {
		if l := lineWith(lines, "decision", "alpha", "importance"); !strings.Contains(l, "importance ■■■■□") {
			t.Errorf("meta line lacks %q: %q", "importance ■■■■□", l)
		}
	})

	for _, title := range []string{"Summary", "Atoms", "Related", "Source"} {
		t.Run("section title "+title, func(t *testing.T) {
			re := regexp.MustCompile(`│ ` + title + `\b.*─`)
			for _, l := range lines {
				if re.MatchString(l) {
					return
				}
			}
			t.Errorf("no section title %q followed by a rule:\n%s", title, strings.Join(lines, "\n"))
		})
	}

	t.Run("keyword chips", func(t *testing.T) {
		re := regexp.MustCompile(`keywords {2,}sqlite {2,}search {2,}fts5`)
		for _, l := range lines {
			if re.MatchString(l) {
				return
			}
		}
		t.Errorf("no keyword chips line:\n%s", strings.Join(lines, "\n"))
	})
}

// TestScreensStatus checks the queue meters, the paused carder and the MCP
// failures count.
//
// @created-by T020
// @spec FR-028 FR-029
func TestScreensStatus(t *testing.T) {
	answer := statusAnswer()
	answer.Queue = apiproto.StatusQueue{Pending: 7, Processing: 2, Failed: 1}
	answer.Carder.State = apiproto.CarderPausedBudget
	answer.MCPFailures = apiproto.MCPFailures{Count24h: 3, Last: &apiproto.MCPFailureReport{
		Tool:  "brain_search",
		At:    apiproto.Time{Time: time.Date(2026, 11, 8, 10, 15, 0, 0, time.UTC)},
		Error: "daemon unreachable",
	}}
	lines := frameLines(statusScreenModel(t, statusBackend(&answer)), 120, 40)

	t.Run("queue meters", func(t *testing.T) {
		const want = "■■■■■ 7 pending   ■■ 2 processing   ■ 1 failed"
		if l := lineWith(lines, "queue"); !strings.Contains(l, want) {
			t.Errorf("queue line lacks %q: %q", want, l)
		}
	})

	t.Run("paused carder", func(t *testing.T) {
		if l := lineWith(lines, "carder"); !strings.Contains(l, "◇ paused") {
			t.Errorf("carder line lacks %q: %q", "◇ paused", l)
		}
	})

	t.Run("mcp failures count", func(t *testing.T) {
		if l := lineWith(lines, "mcp"); !strings.Contains(l, "● 3 failures") {
			t.Errorf("mcp line lacks %q: %q", "● 3 failures", l)
		}
	})
}
