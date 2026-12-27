package panel

import (
	"strings"
	"testing"

	"github.com/shod/memortex/pkg/apiproto"
)

// Tests of the "wrong" chip on card rows (feature 028, US5; contracts/ui.md
// "Panel search, feed and summary rows").

// wrongChip is the markup of the chip in a card row.
const wrongChip = `<span class="chip chip-wrong">wrong</span>`

// TestCardRowsShowWrongChipOnlyForMarkedCard checks that search, feed and
// summary rows show the chip once, on the marked card only.
//
// @created-by T048
// @spec FR-091
func TestCardRowsShowWrongChipOnlyForMarkedCard(t *testing.T) {
	fb := summaryBackend()
	cards := fb.OnCards.V.Cards
	cards[0].Feedback = &apiproto.Feedback{Useful: 1, Wrong: 2, MarkedWrong: true}
	cards[1].Feedback = &apiproto.Feedback{Useful: 4, Wrong: 1}
	hits := make([]apiproto.SearchHit, 0, len(cards))
	for i, c := range cards {
		hits = append(hits, apiproto.SearchHit{ShortCard: c, Score: 1 - float64(i)/20, AgeDays: 1})
	}
	fb.OnSearch.V = apiproto.SearchAnswer{Query: "summary", Hits: hits}

	srv, client := newTestPanel(t, fb)
	login(t, srv, client)

	for _, path := range []string{"/", "/feed", "/search?q=summary"} {
		_, body := getBody(t, srv, client, path)
		if n := strings.Count(body, wrongChip); n != 1 {
			t.Errorf("%s: chip count = %d, want 1", path, n)
			continue
		}
		// The chip sits in the row of card 520 and nowhere else.
		i := strings.Index(body, wrongChip)
		j := strings.LastIndex(body[:i], `href="/cards/`)
		if !strings.HasPrefix(body[j:], `href="/cards/520"`) {
			t.Errorf("%s: chip is not in the row of card 520", path)
		}
	}
}
