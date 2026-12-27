package search

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/internal/store/storetest"
)

// @created-by T021
// @spec FR-013, FR-014

// unusualInputs are query texts that must never make Search return an error (SC-003).
var unusualInputs = []string{
	// Empty and blank.
	"",
	" ",
	"\t\n\r",
	string([]rune{0xa0, 0x2003, 0x200b}),

	// Punctuation and symbols only.
	"!!! ...",
	"?!.,;-_+=<>[]{}",
	"@#$%^&*()",
	"~`|\\/",
	"---",
	"'",
	"''",
	`""`,
	`"`,
	`""""`,

	// FTS5 operators and syntax.
	"AND",
	"OR",
	"NOT",
	"NEAR",
	"NEAR(a b)",
	"NEAR(a b, 5)",
	"a AND",
	"OR a",
	"a OR OR b",
	"NOT NOT a",
	"a NOT",
	`"unclosed AND (`,
	"((((",
	"))))",
	"(a OR b",
	"a OR b)",
	`"a" "b" "c`,
	`"foo bar"`,
	`"foo" AND "bar" OR "baz"`,
	"foo*",
	"*",
	"**foo**",
	"^foo",
	"^",
	"- foo",
	"+foo",
	"foo:bar",
	"title:foo",
	"{title summary}: foo",
	"summary:",
	":",
	"::",
	"-title:foo",
	"col1 : col2",
	"a AND b OR c NOT d NEAR e * ^ : ( ) \"",

	// Hostile and odd strings.
	"'; DROP TABLE cards; --",
	`" OR 1=1 --`,
	"cards_fts MATCH 'x'",
	"foo\x00bar",
	"\x00",
	"\xff\xfe",
	"foo\xffbar",
	"\xc3\x28",
	string([]rune{0xfeff}) + "bom",
	string([]rune{0x202e}) + "right-to-left",

	// Unicode.
	"😀",
	"😀🎉🚀",
	"foo😀bar",
	// Cyrillic on purpose: "ё" is folded to "е" by the tokenizer.
	"ёлка",
	"ЁЛКА",
	"ёёё",
	"über straße café",
	"日本語のテキスト",
	"مرحبا بالعالم",
	"naïve café",
	"é",
	"ǅ ß İ ı",
	"①②③",
	"１２３",

	// Digits and mixed.
	"0",
	"007",
	"401",
	"1e9",
	"v1.2.3",
	"a1b2c3",

	// Length extremes.
	"a",
	"é",
	strings.Repeat("a", 10_000),
	strings.Repeat("wörd ", 2_000),
	strings.Repeat("(", 5_000),
	strings.Repeat(`"`, 5_001),
	strings.Repeat("a ", 500),
	func() string {
		var b strings.Builder
		for i := range 300 {
			b.WriteString("tok")
			b.WriteString(strings.Repeat("x", i%7))
			b.WriteByte(' ')
		}
		return b.String()
	}(),
}

func TestSearchUnusualInputs(t *testing.T) {
	if len(unusualInputs) < 50 {
		t.Fatalf("table has %d inputs, want at least 50", len(unusualInputs))
	}
	f := loadFixture(t)
	for _, text := range unusualInputs {
		name := text
		if len(name) > 30 {
			name = name[:30]
		}
		t.Run(name, func(t *testing.T) {
			res, err := f.searcher().Search(t.Context(), Query{Text: text})
			if err != nil {
				t.Fatalf("Search(%q) error = %v, want nil", text, err)
			}
			if res == nil {
				t.Errorf("Search(%q) result is nil, want a non-nil slice", text)
			}
			if len(res) > defaultTopK {
				t.Errorf("Search(%q) returned %d results, want at most %d", text, len(res), defaultTopK)
			}
		})
	}
}

// openSeededStore opens a fresh store with a few cards. Unlike loadFixture it takes a
// testing.TB, because a fuzz target needs the store once, outside the per-input callback.
// It writes through the exported store API: the architecture rules do not let the
// search component import internal/store/storetest.
func openSeededStore(tb testing.TB) *store.Store {
	tb.Helper()
	ctx := tb.Context()
	s, err := store.Open(ctx, filepath.Join(tb.TempDir(), "brain.sqlite"), store.ReadWrite, storetest.WithInstance())
	if err != nil {
		tb.Fatalf("open store: %v", err)
	}
	tb.Cleanup(func() { _ = s.Close() })
	sourceID, err := s.UpsertSource(ctx, store.Source{Kind: "manual", Name: "fuzz-test", Enabled: true})
	if err != nil {
		tb.Fatalf("upsert source: %v", err)
	}
	titles := []string{"Telegram bot auth fix", "Café ünïcode bot errors", "SQLite FTS5 migration"}
	for i, title := range titles {
		itemID, err := s.CreateItem(ctx, store.Item{
			SourceID: sourceID, ExternalID: fmt.Sprintf("fuzz-%d", i), Kind: "note",
			OccurredAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		})
		if err != nil {
			tb.Fatalf("create item: %v", err)
		}
		_, err = s.CreateCard(ctx, store.Card{
			ItemID: itemID, Seq: 1, Type: "note", Title: title, Summary: title,
			AtomsJSON: "[]", Importance: 1,
			OccurredAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
			Model:      "test-model", PromptVersion: 1,
		})
		if err != nil {
			tb.Fatalf("create card: %v", err)
		}
	}
	return s
}

// FuzzBuildMatch runs every expression BuildMatch accepts through a real FTS5 MATCH.
// Any SQLite syntax error fails the run. Run it with: go test ./internal/search -fuzz=FuzzBuildMatch
func FuzzBuildMatch(f *testing.F) {
	for _, text := range unusualInputs {
		f.Add(text)
	}
	st := openSeededStore(f)

	f.Fuzz(func(t *testing.T, text string) {
		expr, ok := BuildMatch(text)
		if !ok {
			if expr != "" {
				t.Fatalf("BuildMatch(%q) ok = false but expr = %q, want empty", text, expr)
			}
			return
		}
		if expr == "" {
			t.Fatalf("BuildMatch(%q) ok = true but expr is empty", text)
		}
		if !utf8.ValidString(expr) {
			t.Fatalf("BuildMatch(%q) = %q is not valid UTF-8", text, expr)
		}
		if _, err := st.SearchCandidates(t.Context(), store.CandidateQuery{Match: expr, Limit: 5}); err != nil {
			t.Fatalf("FTS5 rejected BuildMatch(%q) = %q: %v", text, expr, err)
		}
	})
}
