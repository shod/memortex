package outcome

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/shod/memortex/internal/store"
)

// buildAt is the fixed call time of the Build tests.
var buildAt = time.Date(2026, 11, 11, 10, 0, 0, 0, time.UTC)

// atomOf is one atom of atoms_json.
//
// @created-by T030
type atomOf struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

// wantAtoms checks the atoms of a card, in order.
//
// @created-by T030
func wantAtoms(t *testing.T, c store.Card, want []atomOf) {
	t.Helper()
	var got []atomOf
	if err := json.Unmarshal([]byte(c.AtomsJSON), &got); err != nil {
		t.Fatalf("atoms_json %q: %v", c.AtomsJSON, err)
	}
	if len(got) != len(want) {
		t.Fatalf("atoms = %+v, want %+v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("atom %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}

// TestBuildValidFixture checks the item and all cards of the main fixture.
//
// @created-by T030
func TestBuildValidFixture(t *testing.T) {
	in := loadInput(t, "valid.json")
	rec := Build(in, buildAt)

	if rec.Project != "stargazer" {
		t.Errorf("Project = %q, want stargazer", rec.Project)
	}
	if rec.Item.Kind != "outcome" {
		t.Errorf("Item.Kind = %q, want outcome", rec.Item.Kind)
	}
	if want := "outcome:" + Hash(in); rec.Item.ExternalID != want {
		t.Errorf("Item.ExternalID = %q, want %q", rec.Item.ExternalID, want)
	}
	if rec.Item.Title != "Feature 031: daily card screen done." {
		t.Errorf("Item.Title = %q", rec.Item.Title)
	}
	if !rec.Item.OccurredAt.Equal(buildAt) {
		t.Errorf("Item.OccurredAt = %v, want %v", rec.Item.OccurredAt, buildAt)
	}

	if len(rec.Cards) != 3 {
		t.Fatalf("cards = %d, want 3 (1 outcome + 2 decisions)", len(rec.Cards))
	}
	for i, ci := range rec.Cards {
		c := ci.Card
		if c.Seq != i {
			t.Errorf("card %d: Seq = %d", i, c.Seq)
		}
		if c.Importance != 4 {
			t.Errorf("card %d: Importance = %d, want 4", i, c.Importance)
		}
		if !c.OccurredAt.Equal(buildAt) {
			t.Errorf("card %d: OccurredAt = %v, want %v", i, c.OccurredAt, buildAt)
		}
		if c.Model != "" || c.PromptVersion != 0 {
			t.Errorf("card %d: Model = %q, PromptVersion = %d, want empty and 0", i, c.Model, c.PromptVersion)
		}
	}

	out := rec.Cards[0].Card
	if out.Type != "outcome" {
		t.Errorf("card 0 Type = %q, want outcome", out.Type)
	}
	if out.Title != "Feature 031: daily card screen done." {
		t.Errorf("card 0 Title = %q", out.Title)
	}
	if out.Summary != in.Summary {
		t.Errorf("card 0 Summary = %q, want %q", out.Summary, in.Summary)
	}
	if out.Keywords != "module:auth, type:feature" {
		t.Errorf("card 0 Keywords = %q", out.Keywords)
	}
	wantAtoms(t, out, []atomOf{
		{"problem", "flaky golden test Fix: fixed font in test"},
		{"rejected", "mock the SDK by hand Reason: too much code"},
	})

	d1 := rec.Cards[1].Card
	if d1.Type != "decision" || d1.Title != "Use Firebase Auth emulator in tests" {
		t.Errorf("card 1 = %q %q", d1.Type, d1.Title)
	}
	if want := "Use Firebase Auth emulator in tests Reason: no network in CI"; d1.Summary != want {
		t.Errorf("card 1 Summary = %q, want %q", d1.Summary, want)
	}
	wantAtoms(t, d1, []atomOf{
		{"decision", "Use Firebase Auth emulator in tests"},
		{"reason", "no network in CI"},
		{"rejected", "mock the SDK by hand Reason: too much code"},
	})

	d2 := rec.Cards[2].Card
	if d2.Type != "decision" || d2.Title != "Keep the card cache in memory" {
		t.Errorf("card 2 = %q %q", d2.Type, d2.Title)
	}
	wantAtoms(t, d2, []atomOf{
		{"decision", "Keep the card cache in memory"},
		{"reason", "the data is small"},
		{"rejected", "mock the SDK by hand Reason: too much code"},
	})
}

// TestBuildMetaJSON checks that meta_json is valid and reflects the input.
//
// @created-by T030
func TestBuildMetaJSON(t *testing.T) {
	in := loadInput(t, "valid.json")
	rec := Build(in, buildAt)

	var meta struct {
		Tags      []string `json:"tags"`
		Decisions int      `json:"decisions"`
		Rejected  int      `json:"rejected"`
		Problems  int      `json:"problems"`
	}
	if err := json.Unmarshal([]byte(rec.Item.MetaJSON), &meta); err != nil {
		t.Fatalf("meta_json %q is not valid JSON: %v", rec.Item.MetaJSON, err)
	}
	if strings.Join(meta.Tags, ",") != "module:auth,type:feature" {
		t.Errorf("meta tags = %v", meta.Tags)
	}
	if meta.Decisions != 2 || meta.Rejected != 1 || meta.Problems != 1 {
		t.Errorf("meta counts = %+v, want 2 / 1 / 1", meta)
	}
}

// TestBuildLongSummaryTitle checks that a long first line is cut to 120 runes.
//
// @created-by T030
func TestBuildLongSummaryTitle(t *testing.T) {
	long := strings.Repeat("é", 150)
	in := Input{Project: "p", Summary: long + "\nsecond line"}
	rec := Build(in, buildAt)

	if len(rec.Cards) == 0 {
		t.Fatal("no cards")
	}
	titles := map[string]string{"item": rec.Item.Title, "card": rec.Cards[0].Card.Title}
	for name, title := range titles {
		if n := len([]rune(title)); n != 120 {
			t.Errorf("%s title has %d runes, want 120", name, n)
		}
	}
	if rec.Cards[0].Card.Summary != in.Summary {
		t.Errorf("summary must keep the full text")
	}
}

// TestBuildFirstLineTitle checks that the title is the first line only.
//
// @created-by T030
func TestBuildFirstLineTitle(t *testing.T) {
	rec := Build(Input{Project: "p", Summary: "First line\nSecond line"}, buildAt)
	if len(rec.Cards) == 0 || rec.Cards[0].Card.Title != "First line" {
		t.Fatalf("cards = %+v", rec.Cards)
	}
}

// TestBuildDecisionWithoutReason checks that no reason atom appears.
//
// @created-by T030
func TestBuildDecisionWithoutReason(t *testing.T) {
	in := Input{Project: "p", Summary: "S", Decisions: []Decision{{Text: "Use FTS5"}}}
	rec := Build(in, buildAt)

	if len(rec.Cards) != 2 {
		t.Fatalf("cards = %d, want 2", len(rec.Cards))
	}
	d := rec.Cards[1].Card
	wantAtoms(t, d, []atomOf{{"decision", "Use FTS5"}})
	if strings.Contains(d.Summary, "Reason") {
		t.Errorf("Summary = %q, want no Reason part", d.Summary)
	}
}

// TestBuildNoDecisions checks that an outcome with no decisions gives one card.
//
// @created-by T030
func TestBuildNoDecisions(t *testing.T) {
	rec := Build(Input{Project: "p", Summary: "Only a summary"}, buildAt)
	if len(rec.Cards) != 1 {
		t.Fatalf("cards = %d, want 1", len(rec.Cards))
	}
	if rec.Cards[0].Card.Type != "outcome" || rec.Cards[0].Card.Seq != 0 {
		t.Errorf("card = %+v", rec.Cards[0].Card)
	}
}

// TestBuildTopicEntities checks the topic entities that come from tags.
//
// @created-by T030
func TestBuildTopicEntities(t *testing.T) {
	tests := []struct {
		name string
		tags []string
		want []store.EntityInput
	}{
		{"module tag", []string{"module:auth"}, []store.EntityInput{{Kind: "topic", Name: "auth"}}},
		{"type tag", []string{"type:feature"}, []store.EntityInput{{Kind: "topic", Name: "feature"}}},
		{"plain tag", []string{"hotfix"}, []store.EntityInput{{Kind: "topic", Name: "hotfix"}}},
		{"no tags", nil, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := Build(Input{Project: "p", Summary: "S", Tags: tt.tags}, buildAt)
			if len(rec.Entities) == 0 {
				t.Fatal("no entity list for the outcome card")
			}
			got := rec.Entities[0]
			if len(got) != len(tt.want) {
				t.Fatalf("entities = %+v, want %+v", got, tt.want)
			}
			for i := range tt.want {
				if got[i] != tt.want[i] {
					t.Errorf("entity %d = %+v, want %+v", i, got[i], tt.want[i])
				}
			}
		})
	}
}
