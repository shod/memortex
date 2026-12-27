package brainsync

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/shod/memortex/internal/export/obsidian"
	"github.com/shod/memortex/internal/store"
)

// @created-by T016
// @spec FR-006
func TestParseFrontmatterScalars(t *testing.T) {
	raw := []byte("---\n" +
		"title: \"Use \\\"FTS5\\\" \\u2014 search\\nline two\"\n" +
		"count: 42\n" +
		"neg: -7\n" +
		"pinned: true\n" +
		"hidden: false\n" +
		"occurred: 2026-11-10\n" +
		"shodbrain: card\n" +
		"---\n" +
		"\n# Body\n")
	fm, body, err := ParseFrontmatter(raw)
	if err != nil {
		t.Fatalf("ParseFrontmatter: %v", err)
	}
	if s, ok := fm.String("title"); !ok || s != "Use \"FTS5\" — search\nline two" {
		t.Fatalf("title = %q, %v", s, ok)
	}
	if n, ok := fm.Int("count"); !ok || n != 42 {
		t.Fatalf("count = %d, %v", n, ok)
	}
	if n, ok := fm.Int("neg"); !ok || n != -7 {
		t.Fatalf("neg = %d, %v", n, ok)
	}
	if b, ok := fm.Bool("pinned"); !ok || !b {
		t.Fatalf("pinned = %v, %v", b, ok)
	}
	if b, ok := fm.Bool("hidden"); !ok || b {
		t.Fatalf("hidden = %v, %v", b, ok)
	}
	if s, ok := fm.String("occurred"); !ok || s != "2026-11-10" {
		t.Fatalf("occurred = %q, %v", s, ok)
	}
	if s, ok := fm.String("shodbrain"); !ok || s != "card" {
		t.Fatalf("shodbrain = %q, %v", s, ok)
	}
	if string(body) != "\n# Body\n" {
		t.Fatalf("body = %q", body)
	}
}

// @created-by T016
// @spec FR-006
func TestParseFrontmatterLists(t *testing.T) {
	raw := []byte("---\n" +
		"empty: []\n" +
		"keywords:\n" +
		"  - \"fts5\"\n" +
		"  - \"tourn\\u00e9e\"\n" +
		"  - \"a \\\"b\\\"\"\n" +
		"after: 1\n" +
		"---\n")
	fm, body, err := ParseFrontmatter(raw)
	if err != nil {
		t.Fatalf("ParseFrontmatter: %v", err)
	}
	if l, ok := fm.List("empty"); !ok || len(l) != 0 {
		t.Fatalf("empty = %v, %v", l, ok)
	}
	want := []string{"fts5", "tournée", `a "b"`}
	if l, ok := fm.List("keywords"); !ok || !reflect.DeepEqual(l, want) {
		t.Fatalf("keywords = %v, %v; want %v", l, ok, want)
	}
	if n, ok := fm.Int("after"); !ok || n != 1 {
		t.Fatalf("after = %d, %v", n, ok)
	}
	if len(body) != 0 {
		t.Fatalf("body = %q, want empty", body)
	}
}

// @created-by T016
// @spec FR-006
func TestParseFrontmatterCRLF(t *testing.T) {
	raw := []byte("---\r\n" +
		"title: \"Hello\"\r\n" +
		"count: 3\r\n" +
		"keywords:\r\n" +
		"  - \"a\"\r\n" +
		"  - \"b\"\r\n" +
		"---\r\n" +
		"\r\n# Body\r\n")
	fm, body, err := ParseFrontmatter(raw)
	if err != nil {
		t.Fatalf("ParseFrontmatter: %v", err)
	}
	if s, ok := fm.String("title"); !ok || s != "Hello" {
		t.Fatalf("title = %q, %v", s, ok)
	}
	if n, ok := fm.Int("count"); !ok || n != 3 {
		t.Fatalf("count = %d, %v", n, ok)
	}
	if l, ok := fm.List("keywords"); !ok || !reflect.DeepEqual(l, []string{"a", "b"}) {
		t.Fatalf("keywords = %v, %v", l, ok)
	}
	if string(body) != "\r\n# Body\r\n" {
		t.Fatalf("body = %q", body)
	}
}

// @created-by T016
// @spec FR-006
func TestParseFrontmatterKeepsUnknownKeys(t *testing.T) {
	raw := []byte("---\nfuture_field: \"x\"\nfuture_list:\n  - \"y\"\nid: 5\n---\nbody")
	fm, body, err := ParseFrontmatter(raw)
	if err != nil {
		t.Fatalf("ParseFrontmatter: %v", err)
	}
	if s, ok := fm.String("future_field"); !ok || s != "x" {
		t.Fatalf("future_field = %q, %v", s, ok)
	}
	if l, ok := fm.List("future_list"); !ok || !reflect.DeepEqual(l, []string{"y"}) {
		t.Fatalf("future_list = %v, %v", l, ok)
	}
	if n, ok := fm.Int("id"); !ok || n != 5 {
		t.Fatalf("id = %d, %v", n, ok)
	}
	if _, ok := fm.String("missing"); ok {
		t.Fatal("a missing key must report false")
	}
	if string(body) != "body" {
		t.Fatalf("body = %q", body)
	}
}

// @created-by T016
// @spec FR-006
func TestParseFrontmatterBodyIsEveryByteAfterClosingLine(t *testing.T) {
	body := "\n# Title\n\n---\nnot: frontmatter\n---\n\ttab\n"
	fm, got, err := ParseFrontmatter([]byte("---\na: 1\n---\n" + body))
	if err != nil {
		t.Fatalf("ParseFrontmatter: %v", err)
	}
	if n, ok := fm.Int("a"); !ok || n != 1 {
		t.Fatalf("a = %d, %v", n, ok)
	}
	if string(got) != body {
		t.Fatalf("body = %q, want %q", got, body)
	}
}

// @created-by T016
// @spec FR-006
func TestParseFrontmatterErrors(t *testing.T) {
	cases := []struct {
		name string
		raw  string
	}{
		{"missing closing line", "---\na: 1\nb: 2\n"},
		{"missing opening line", "a: 1\n---\n"},
		{"empty input", ""},
		{"bad JSON string", "---\ntitle: \"unterminated\n---\n"},
		{"bad JSON escape", "---\ntitle: \"bad \\q escape\"\n---\n"},
		{"bad JSON list item", "---\nk:\n  - \"ok\"\n  - \"bad\n---\n"},
		{"tab indent", "---\nk:\n\t- \"a\"\n---\n"},
		{"tab indent after a space indent", "---\nk:\n  - \"a\"\n\t- \"b\"\n---\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, _, err := ParseFrontmatter([]byte(tc.raw)); err == nil {
				t.Fatalf("ParseFrontmatter(%q) returned no error", tc.raw)
			}
		})
	}
}

// TestParseFrontmatterRoundTrip parses a note that obsidian.RenderCard made.
//
// @created-by T016
// @spec FR-006
func TestParseFrontmatterRoundTrip(t *testing.T) {
	view := obsidian.ExportCardView{
		Card: store.Card{
			ID:         12,
			Namespace:  "personal",
			Type:       "decision",
			Title:      "Choose FTS5 for search",
			Summary:    "Use FTS5 for card search.",
			Keywords:   "fts5, search",
			Importance: 2,
			Pinned:     true,
			OccurredAt: time.Date(2026, 11, 10, 8, 30, 0, 0, time.UTC),
		},
		ProjectSlug: "scribe",
		ProjectName: "scribe",
		Source:      store.SourceRef{SourceName: "claude-code", RecordKind: "session", RecordID: "s-12"},
	}
	note := obsidian.RenderCard(view)

	fm, body, err := ParseFrontmatter(note.Body)
	if err != nil {
		t.Fatalf("ParseFrontmatter: %v", err)
	}
	if s, ok := fm.String("shodbrain"); !ok || s != "card" {
		t.Fatalf("shodbrain = %q, %v", s, ok)
	}
	if n, ok := fm.Int("id"); !ok || n != 12 {
		t.Fatalf("id = %d, %v", n, ok)
	}
	if s, ok := fm.String("type"); !ok || s != "decision" {
		t.Fatalf("type = %q, %v", s, ok)
	}
	if s, ok := fm.String("project"); !ok || s != "scribe" {
		t.Fatalf("project = %q, %v", s, ok)
	}
	if s, ok := fm.String("occurred"); !ok || s != "2026-11-10" {
		t.Fatalf("occurred = %q, %v", s, ok)
	}
	if n, ok := fm.Int("importance"); !ok || n != 2 {
		t.Fatalf("importance = %d, %v", n, ok)
	}
	if b, ok := fm.Bool("pinned"); !ok || !b {
		t.Fatalf("pinned = %v, %v", b, ok)
	}
	if l, ok := fm.List("keywords"); !ok || !reflect.DeepEqual(l, []string{"fts5", "search"}) {
		t.Fatalf("keywords = %v, %v", l, ok)
	}
	if l, ok := fm.List("entities"); !ok || len(l) != 0 {
		t.Fatalf("entities = %v, %v", l, ok)
	}
	if l, ok := fm.List("tags"); !ok || !reflect.DeepEqual(l, []string{"shodbrain/decision"}) {
		t.Fatalf("tags = %v, %v", l, ok)
	}
	if !strings.HasPrefix(string(body), "\n# Choose FTS5 for search\n") {
		t.Fatalf("body starts with %q", body)
	}
	// The body must be the tail of the note, right after the closing line.
	if !strings.HasSuffix(string(note.Body), string(body)) {
		t.Fatal("body is not the tail of the note")
	}
}

// @created-by T027
// @spec FR-006
func TestParseFrontmatterRejectsDuplicateKey(t *testing.T) {
	raw := []byte("---\ntitle: \"a\"\ntitle: \"b\"\n---\nbody\n")
	if _, _, err := ParseFrontmatter(raw); err == nil {
		t.Fatal("want an error for a duplicate key")
	}
}

// TestParseFrontmatterBadQuotedStringErrorHoldsNoFileText checks that the error
// of a bad quoted value never holds a character of the file. The json error
// would repeat the bad character, for example "invalid character 'é'".
//
// @created-by T061
// @spec FR-015
func TestParseFrontmatterBadQuotedStringErrorHoldsNoFileText(t *testing.T) {
	const marker = "é" // a character that no fixed error text holds
	for name, value := range map[string]string{
		"bad escape":    `"ab\` + marker + `cd"`,
		"after closing": `"ab"` + marker,
	} {
		raw := []byte("---\ntitle: " + value + "\n---\nbody\n")
		_, _, err := ParseFrontmatter(raw)
		if err == nil {
			t.Fatalf("%s: want an error", name)
		}
		if strings.Contains(err.Error(), marker) || strings.Contains(err.Error(), "ab") {
			t.Errorf("%s: error holds file text: %q", name, err.Error())
		}
		if _, uerr := unquote(value); uerr == nil || strings.Contains(uerr.Error(), marker) {
			t.Errorf("%s: unquote error = %v, want a fixed text", name, uerr)
		}
	}
}

// @created-by T027
// @spec FR-006
func TestParseFrontmatterStripsBOM(t *testing.T) {
	raw := []byte("\xef\xbb\xbf---\nshodbrain: card\n---\nbody\n")
	fm, body, err := ParseFrontmatter(raw)
	if err != nil {
		t.Fatalf("ParseFrontmatter: %v", err)
	}
	if s, _ := fm.String("shodbrain"); s != "card" {
		t.Fatalf("shodbrain = %q", s)
	}
	if string(body) != "body\n" {
		t.Fatalf("body = %q", body)
	}
}
