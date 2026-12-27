package carder

import (
	"math"
	"strings"
	"testing"

	"github.com/shod/memortex/internal/store"
)

// @created-by T022
// @spec FR-007, FR-018, FR-021

// mapToken builds a synthetic GitHub token at run time from parts, never as one literal.
func mapToken() string {
	return "ghp_" + strings.Repeat("aB3dE", 7) + "xYzQwK1"
}

func mapAnswerOf(cards ...AnswerCard) Answer { return Answer{Cards: cards} }

func mapCard(title string) AnswerCard {
	return AnswerCard{
		CardType:   "note",
		Title:      title,
		Summary:    "A valid summary with enough length.",
		Keywords:   []string{"alpha", "beta", "gamma"},
		Questions:  []string{"What is this card about?", "Why was it written?"},
		Atoms:      []Atom{{Type: "fact", Text: "first fact"}, {Type: "command", Text: "go test ./..."}},
		Entities:   []Entity{{Kind: "tech", Name: "go"}},
		Importance: 2,
	}
}

func micro(v float64) int64 { return int64(math.Round(v * 1e6)) }

func microSum(cards []store.CardInput) int64 {
	var sum int64
	for _, c := range cards {
		sum += micro(c.Card.CostUSD)
	}
	return sum
}

func TestMapAnswerJoins(t *testing.T) {
	hint := "acme-store"
	card := mapCard("Title one")
	card.ProjectHint = &hint
	res := MapAnswer(store.Batch{ID: 7}, mapAnswerOf(card),
		Response{Model: "haiku-x", TokensIn: 10, TokensOut: 5, CostUSD: 0.01, CostReported: true}, Settings{}, 3)

	if res.Batch.ID != 7 || len(res.Cards) != 1 || res.SkipReason != "" {
		t.Fatalf("unexpected result: %+v", res)
	}
	in := res.Cards[0]
	c := in.Card
	checks := map[string][2]string{
		"keywords":   {c.Keywords, "alpha, beta, gamma"},
		"questions":  {c.Questions, "What is this card about?\nWhy was it written?"},
		"atoms_text": {c.AtomsText, "fact: first fact\ncommand: go test ./..."},
		"atoms_json": {c.AtomsJSON, `[{"type":"fact","text":"first fact"},{"type":"command","text":"go test ./..."}]`},
		"type":       {c.Type, "note"},
		"model":      {c.Model, "haiku-x"},
		"hint":       {in.ProjectHint, "acme-store"},
	}
	for name, p := range checks {
		if p[0] != p[1] {
			t.Errorf("%s = %q, want %q", name, p[0], p[1])
		}
	}
	if c.PromptVersion != 3 || c.Importance != 2 {
		t.Errorf("prompt version %d, importance %d", c.PromptVersion, c.Importance)
	}
	if len(in.Entities) != 1 || in.Entities[0] != (store.EntityInput{Kind: "tech", Name: "go"}) {
		t.Errorf("entities = %+v", in.Entities)
	}
}

func TestMapAnswerEmptyAtomsAndNoHint(t *testing.T) {
	card := mapCard("Title one")
	card.Atoms = []Atom{}
	res := MapAnswer(store.Batch{}, mapAnswerOf(card), Response{}, Settings{}, 1)
	c := res.Cards[0]
	if c.Card.AtomsJSON != "[]" || c.Card.AtomsText != "" || c.ProjectHint != "" {
		t.Errorf("atoms_json %q, atoms_text %q, hint %q", c.Card.AtomsJSON, c.Card.AtomsText, c.ProjectHint)
	}
}

func TestMapAnswerRedactsAgain(t *testing.T) {
	secret := mapToken()
	card := mapCard("Title " + secret)
	card.Summary = "Summary with " + secret + " inside it."
	card.Keywords = []string{"alpha", secret}
	card.Questions = []string{"What is " + secret + "?", "Why was it written?"}
	card.Atoms = []Atom{{Type: "config", Text: "token=" + secret}}
	card.Entities = []Entity{{Kind: "topic", Name: secret}}

	res := MapAnswer(store.Batch{}, mapAnswerOf(card), Response{}, Settings{}, 1)
	in := res.Cards[0]
	c := in.Card
	all := []string{c.Title, c.Summary, c.Keywords, c.Questions, c.AtomsJSON, c.AtomsText, in.Entities[0].Name}
	for i, s := range all {
		if strings.Contains(s, secret) {
			t.Errorf("field %d still holds the secret: %q", i, s)
		}
	}
}

func TestMapAnswerRedactsSkipReason(t *testing.T) {
	secret := mapToken()

	for _, a := range []Answer{
		{Skip: true, SkipReason: "not_useful " + secret},
		{Skip: false, SkipReason: "empty_answer " + secret}, // no cards: a skip as well
	} {
		res := MapAnswer(store.Batch{ID: 2}, a, Response{}, Settings{}, 1)
		if strings.Contains(res.SkipReason, secret) {
			t.Errorf("SkipReason still holds the secret: %q", res.SkipReason)
		}
		if !strings.Contains(res.SkipReason, "_") {
			t.Errorf("SkipReason lost its text: %q", res.SkipReason)
		}
	}
}

func TestMapAnswerSkip(t *testing.T) {
	res := MapAnswer(store.Batch{ID: 2}, Answer{Skip: true, SkipReason: "not_useful"},
		Response{TokensIn: 5}, Settings{}, 1)
	if len(res.Cards) != 0 || res.SkipReason != "not_useful" || res.Batch.ID != 2 {
		t.Errorf("unexpected skip result: %+v", res)
	}
}

func TestMapAnswerSplitIsExact(t *testing.T) {
	cases := []struct {
		name        string
		n           int
		in, out     int
		cost        float64
		wantSum     int64
		first, last int64
	}{
		{"one card", 1, 101, 53, 0.000123, 123, 123, 123},
		{"three cards rest to last", 3, 100, 10, 0.000010, 10, 3, 4},
		{"two cards even", 2, 10, 4, 0.000100, 100, 50, 50},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cards := make([]AnswerCard, tc.n)
			for i := range cards {
				cards[i] = mapCard("Title one")
			}
			resp := Response{TokensIn: tc.in, TokensOut: tc.out, CostUSD: tc.cost, CostReported: true}
			res := MapAnswer(store.Batch{}, mapAnswerOf(cards...), resp, Settings{}, 1)

			var sumIn, sumOut int
			for _, c := range res.Cards {
				sumIn += c.Card.TokensIn
				sumOut += c.Card.TokensOut
			}
			if sumIn != tc.in || sumOut != tc.out {
				t.Errorf("tokens sum %d/%d, want %d/%d", sumIn, sumOut, tc.in, tc.out)
			}
			if got := microSum(res.Cards); got != tc.wantSum {
				t.Errorf("cost sum %d micro-USD, want %d", got, tc.wantSum)
			}
			first, last := res.Cards[0].Card, res.Cards[tc.n-1].Card
			if got := micro(first.CostUSD); got != tc.first {
				t.Errorf("first cost %d micro-USD, want %d", got, tc.first)
			}
			if got := micro(last.CostUSD); got != tc.last {
				t.Errorf("last cost %d micro-USD, want %d", got, tc.last)
			}
			if tc.n == 3 && (first.TokensIn != 33 || last.TokensIn != 34 || last.TokensOut != 4) {
				t.Errorf("rest not on the last card: first in %d, last in %d, last out %d",
					first.TokensIn, last.TokensIn, last.TokensOut)
			}
		})
	}
}

func TestCallCost(t *testing.T) {
	set := Settings{PriceIn: 0.10, PriceOut: 0.50}
	cases := []struct {
		name string
		resp Response
		want float64
	}{
		{"reported wins", Response{TokensIn: 1_000_000, CostUSD: 0.42, CostReported: true}, 0.42},
		{"estimated from tokens", Response{TokensIn: 2_000_000, TokensOut: 1_000_000}, 0.70},
		{"no tokens", Response{}, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := CallCost(tc.resp, set); math.Abs(got-tc.want) > 1e-9 {
				t.Errorf("cost = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestMapAnswerEstimatesCost(t *testing.T) {
	set := Settings{PriceIn: 0.10, PriceOut: 0.50}
	cards := []AnswerCard{mapCard("Title one"), mapCard("Title two")}
	res := MapAnswer(store.Batch{}, mapAnswerOf(cards...),
		Response{TokensIn: 1_000_000, TokensOut: 1_000_000}, set, 1)
	if got := microSum(res.Cards); got != 600000 {
		t.Errorf("estimated cost sum %d micro-USD, want 600000", got)
	}
}
