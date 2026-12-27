package store

import (
	"context"
	"reflect"
	"strings"
	"testing"
)

// fileBatch seeds a processing batch and turns its item into an item of kind kind with the
// given meta_json. It returns the item ID and the batch.
func fileBatch(ctx context.Context, t *testing.T, s *Store, ext, kind, meta string) (int64, Batch) {
	t.Helper()
	src := seedQueueSource(ctx, t, s, "work")
	itemID, b := processingBatch(ctx, t, s, src, ext, nil)
	if err := execSQL(ctx, s, `UPDATE items SET kind = ?, meta_json = ? WHERE id = ?`, kind, meta, itemID); err != nil {
		t.Fatalf("set item kind and meta_json: %v", err)
	}
	return itemID, b
}

// keywordList splits a keywords string into its trimmed, non-empty words.
func keywordList(kw string) []string {
	var out []string
	for _, w := range strings.Split(kw, ",") {
		if w = strings.TrimSpace(w); w != "" {
			out = append(out, w)
		}
	}
	return out
}

// countFold counts the words that equal want, ignoring case.
func countFold(words []string, want string) int {
	n := 0
	for _, w := range words {
		if strings.EqualFold(w, want) {
			n++
		}
	}
	return n
}

// TestApplyCardResultFileTags checks that the frontmatter tags of a file item (a list or a
// comma string) are added to the card keywords once, next to the keywords of the LLM. A tag that
// equals an LLM keyword, ignoring case, is not added again; an empty tag is dropped.
//
// @created-by T035
// @spec FR-022
func TestApplyCardResultFileTags(t *testing.T) {
	cases := []struct {
		name string
		meta string
		want []string // tags that must appear exactly once
	}{
		{"list", `{"frontmatter":{"tags":["gamma","delta"]}}`, []string{"gamma", "delta"}},
		{"comma string", `{"frontmatter":{"tags":"gamma, delta ,, "}}`, []string{"gamma", "delta"}},
		{"duplicate and case", `{"frontmatter":{"tags":["gamma","Gamma","ALPHA","delta",""]}}`, []string{"gamma", "alpha", "delta"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			s := openProjectsStore(t)
			_, b := fileBatch(ctx, t, s, "tags", "file", tc.meta)
			ids, err := s.ApplyCardResult(ctx, CardResult{
				Batch: b, Cards: []CardInput{answerCard("Tagged note", "")},
				Calls: []LLMCall{okCall(b, "cards", 1)},
			})
			if err != nil || len(ids) != 1 {
				t.Fatalf("ApplyCardResult = %v, %v, want one id", ids, err)
			}
			c, err := s.GetCard(ctx, ids[0])
			if err != nil {
				t.Fatalf("GetCard: %v", err)
			}
			words := keywordList(c.Keywords)
			for _, w := range append([]string{"alpha", "beta"}, tc.want...) {
				if n := countFold(words, w); n != 1 {
					t.Errorf("keyword %q appears %d times in %q, want 1", w, n, c.Keywords)
				}
			}
			if strings.Contains(c.Keywords, ",,") || strings.HasSuffix(strings.TrimSpace(c.Keywords), ",") {
				t.Errorf("keywords %q hold an empty word", c.Keywords)
			}
		})
	}
}

// TestApplyCardResultOtherKindKeepsKeywords checks that a card of an item that is not a file
// keeps the LLM keywords, even when its meta_json holds frontmatter tags, and shows no frontmatter.
//
// @created-by T035
// @spec FR-022
func TestApplyCardResultOtherKindKeepsKeywords(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	_, b := fileBatch(ctx, t, s, "other", "session", `{"frontmatter":{"tags":["gamma"]}}`)
	ids, err := s.ApplyCardResult(ctx, CardResult{
		Batch: b, Cards: []CardInput{answerCard("Plain card", "")},
		Calls: []LLMCall{okCall(b, "cards", 1)},
	})
	if err != nil || len(ids) != 1 {
		t.Fatalf("ApplyCardResult = %v, %v, want one id", ids, err)
	}
	d, err := s.CardDetail(ctx, "", ids[0], 5)
	if err != nil {
		t.Fatalf("CardDetail: %v", err)
	}
	if d.Card.Keywords != "alpha, beta" {
		t.Errorf("keywords = %q, want the LLM keywords %q", d.Card.Keywords, "alpha, beta")
	}
	if d.Frontmatter != nil {
		t.Errorf("frontmatter = %v, want nil for a card that is not from a file", d.Frontmatter)
	}
}

// TestCardDetailFrontmatter checks that the card view returns the frontmatter object of the
// file item, with the stored (already masked) values unchanged, and not the raw meta_json.
//
// @created-by T035
// @spec FR-022, FR-029
func TestCardDetailFrontmatter(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	meta := `{"frontmatter":{"title":"Setup","owner":"[REDACTED:aws_key]","tags":["gamma"],"draft":true}}`
	_, b := fileBatch(ctx, t, s, "view", "file", meta)
	ids, err := s.ApplyCardResult(ctx, CardResult{
		Batch: b, Cards: []CardInput{answerCard("Setup guide", "")},
		Calls: []LLMCall{okCall(b, "cards", 1)},
	})
	if err != nil || len(ids) != 1 {
		t.Fatalf("ApplyCardResult = %v, %v, want one id", ids, err)
	}
	d, err := s.CardDetail(ctx, "", ids[0], 5)
	if err != nil {
		t.Fatalf("CardDetail: %v", err)
	}
	want := map[string]any{
		"title": "Setup", "owner": "[REDACTED:aws_key]", "tags": []any{"gamma"}, "draft": true,
	}
	if !reflect.DeepEqual(d.Frontmatter, want) {
		t.Errorf("frontmatter = %#v, want %#v", d.Frontmatter, want)
	}
}
