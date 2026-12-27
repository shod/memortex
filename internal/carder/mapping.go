package carder

import (
	"encoding/json"
	"math"
	"strings"

	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/pkg/redact"
)

// microUSD is the unit of the cost split: the rest of a division is counted
// in whole millionths of a dollar, so the shares add up exactly.
const microUSD = 1e6

// tokensPerMillion is the unit of llm.price_in_usd_per_mtok and
// llm.price_out_usd_per_mtok.
const tokensPerMillion = 1e6

// MapAnswer maps a validated answer to the result the store applies. The
// text of every card and the skip reason are redacted once more (FR-009). The tokens and the cost
// of the call are split over the cards (research R9). Calls is left empty:
// the batch code adds the llm_calls rows.
//
// @created-by T022
// @modified-by T032
// @spec FR-007, FR-009, FR-018
func MapAnswer(b store.Batch, a Answer, resp Response, set Settings, promptVersion int) store.CardResult {
	res := store.CardResult{Batch: b}
	r := redact.Default()
	if a.Skip || len(a.Cards) == 0 {
		res.SkipReason = r.Redact(a.SkipReason).Text
		return res
	}

	clean := func(s string) string { return r.Redact(s).Text }

	n := len(a.Cards)
	tokensIn := splitInt(resp.TokensIn, n)
	tokensOut := splitInt(resp.TokensOut, n)
	cost := splitCost(CallCost(resp, set), n)

	res.Cards = make([]store.CardInput, 0, n)
	for i, c := range a.Cards {
		keywords := make([]string, len(c.Keywords))
		for j, k := range c.Keywords {
			keywords[j] = clean(k)
		}
		questions := make([]string, len(c.Questions))
		for j, q := range c.Questions {
			questions[j] = clean(q)
		}
		atoms := make([]Atom, len(c.Atoms))
		lines := make([]string, len(c.Atoms))
		for j, at := range c.Atoms {
			atoms[j] = Atom{Type: at.Type, Text: clean(at.Text)}
			lines[j] = atoms[j].Type + ": " + atoms[j].Text
		}
		atomsJSON, err := json.Marshal(atoms)
		if err != nil { // a slice of two strings never fails to encode
			atomsJSON = []byte("[]")
		}
		entities := make([]store.EntityInput, len(c.Entities))
		for j, e := range c.Entities {
			entities[j] = store.EntityInput{Kind: e.Kind, Name: clean(e.Name)}
		}
		hint := ""
		if c.ProjectHint != nil {
			hint = *c.ProjectHint
		}

		res.Cards = append(res.Cards, store.CardInput{
			Card: store.Card{
				Type:          c.CardType,
				Title:         clean(c.Title),
				Summary:       clean(c.Summary),
				Keywords:      strings.Join(keywords, ", "),
				Questions:     strings.Join(questions, "\n"),
				AtomsJSON:     string(atomsJSON),
				AtomsText:     strings.Join(lines, "\n"),
				Importance:    c.Importance,
				Model:         resp.Model,
				PromptVersion: promptVersion,
				TokensIn:      tokensIn[i],
				TokensOut:     tokensOut[i],
				CostUSD:       cost[i],
			},
			Entities:    entities,
			ProjectHint: hint,
		})
	}
	return res
}

// StampProfile writes the profile id and version on every card of res. It
// keeps the MapAnswer signature stable for callers that do not use profiles.
//
// @created-by T015
func StampProfile(res *store.CardResult, p Profile) {
	for i := range res.Cards {
		res.Cards[i].Card.ProfileID = p.ID
		res.Cards[i].Card.ProfileVersion = p.Version
	}
}

// CallCost returns the cost of one call: the reported cost, or an estimate
// from the tokens and the llm.price_* settings when the provider reports none.
//
// @created-by T022
// @spec FR-018
func CallCost(resp Response, set Settings) float64 {
	if resp.CostReported {
		return resp.CostUSD
	}
	return (float64(resp.TokensIn)*set.PriceIn + float64(resp.TokensOut)*set.PriceOut) / tokensPerMillion
}

// splitInt splits total into n shares. Every share is total/n; the last one
// also takes the rest, so the shares add up to total.
//
// @created-by T022
func splitInt(total, n int) []int {
	out := make([]int, n)
	share := total / n
	for i := range out {
		out[i] = share
	}
	out[n-1] += total - share*n
	return out
}

// roundCost rounds a cost to whole millionths of a dollar, the same rounding
// splitCost uses, so the llm_calls cost equals the sum of the card shares.
//
// @created-by T032
func roundCost(total float64) float64 {
	return math.Round(total*microUSD) / microUSD
}

// splitCost splits a cost into n shares in whole millionths of a dollar. The
// last share takes the rest, so the shares add up to the rounded cost.
//
// @created-by T022
func splitCost(total float64, n int) []float64 {
	micro := splitInt(int(math.Round(total*microUSD)), n)
	out := make([]float64, n)
	for i, m := range micro {
		out[i] = float64(m) / microUSD
	}
	return out
}
