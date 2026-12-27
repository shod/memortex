package mcpserver

import (
	"fmt"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/shod/memortex/internal/store"
)

// padRunes returns s repeated and cut to exactly n runes.
func padRunes(s string, n int) string {
	r := []rune(strings.Repeat(s, n/utf8.RuneCountInString(s)+1))
	return string(r[:n])
}

// TestSearchTextSize checks FR-052 and SC-004: a search answer with 8 worst-case
// cards (80-rune titles, 400-rune summaries, mixed Russian and English) stays
// under 2000 tokens by the estimate runes/3.
//
// @created-by T034
// @spec FR-052
// @spec SC-004
func TestSearchTextSize(t *testing.T) {
	st := newStore(t)
	at := time.Date(2026, 11, 3, 12, 0, 0, 0, time.UTC)
	cards := make([]store.Card, 0, 8)
	slugs := make([]string, 0, 8)
	for i := range 8 {
		titleBase, summaryBase := "sqlite storage decision for the acme-store daemon ", "sqlite database tuning and FTS5 search notes for the daemon. "
		if i%2 == 0 {
			titleBase, summaryBase = "sqlite elección del almacén para el demonio acme-store ", "sqlite configuración de la base de datos y notas sobre búsqueda FTS5 para el demonio. "
		}
		title := fmt.Sprintf("sqlite %d ", i) + padRunes(titleBase, 80)
		title = string([]rune(title)[:80])
		cards = append(cards, store.Card{
			Namespace: "personal", Type: "decision", Title: title,
			Summary: padRunes(summaryBase, 400), Importance: 2, OccurredAt: at,
		})
		slugs = append(slugs, "acme-store")
	}
	seedCards(t, st, cards, slugs...)
	cs := connectStore(t, st)

	res := callTool(t, cs, "search", map[string]any{"query": "sqlite"})
	if res.IsError {
		t.Fatalf("search: isError; text %q", resultText(t, res))
	}
	var ans SearchAnswer
	decodeStructured(t, res, &ans)
	if ans.Count != 8 {
		t.Fatalf("count = %d; want 8 cards", ans.Count)
	}
	text := resultText(t, res)
	runes := utf8.RuneCountInString(text)
	tokens := runes / 3
	t.Logf("search text: %d runes, estimate %d tokens (limit 2000)", runes, tokens)
	if tokens >= 2000 {
		t.Errorf("estimate = %d tokens (%d runes); want under 2000", tokens, runes)
	}
}
