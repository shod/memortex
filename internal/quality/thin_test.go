package quality

import "testing"

// TestThin covers the thin rules of FR-001.
//
// @created-by T009
// @spec FR-001
func TestThin(t *testing.T) {
	const thinChars = 40
	longSummary := "The scheduler retries a failed batch job three times and then marks the source as broken."

	tests := []struct {
		name       string
		card       CardInput
		thinChars  int
		wantThin   bool
		wantReason string
	}{
		{
			name:       "short summary without atoms is thin",
			card:       CardInput{Title: "Scheduler retry", Summary: "Retries three times.", Atoms: 0},
			thinChars:  thinChars,
			wantThin:   true,
			wantReason: ReasonShort,
		},
		{
			name:       "short non-ASCII summary counts runes not bytes",
			card:       CardInput{Title: "Task retry", Summary: "Retríes thé fíxed jób thrée tímés.", Atoms: 0},
			thinChars:  thinChars,
			wantThin:   true,
			wantReason: ReasonShort,
		},
		{
			name:       "non-ASCII summary of 27 runes is above a limit of 20 runes",
			card:       CardInput{Title: "Task retry", Summary: "Scheduler repeats a faílure", Atoms: 0},
			thinChars:  20,
			wantThin:   false,
			wantReason: "",
		},
		{
			name:       "empty summary without atoms is thin",
			card:       CardInput{Title: "Scheduler retry", Summary: "", Atoms: 0},
			thinChars:  thinChars,
			wantThin:   true,
			wantReason: ReasonShort,
		},
		{
			name:       "short summary with atoms is not thin",
			card:       CardInput{Title: "Scheduler retry", Summary: "Retries three times.", Atoms: 2},
			thinChars:  thinChars,
			wantThin:   false,
			wantReason: "",
		},
		{
			name:       "long summary without atoms is not thin",
			card:       CardInput{Title: "Retry policy", Summary: longSummary, Atoms: 0},
			thinChars:  thinChars,
			wantThin:   false,
			wantReason: "",
		},
		{
			name: "summary that repeats the title is thin even with atoms",
			card: CardInput{
				Title:   "Sticky view slab loader checkpoint drains overview",
				Summary: "Sticky view slab loader checkpoint drains overview",
				Atoms:   1,
			},
			thinChars:  thinChars,
			wantThin:   true,
			wantReason: ReasonRepeatsTitle,
		},
		{
			name: "summary words that are a subset of the title words are thin",
			card: CardInput{
				Title:   "Sticky view slab loader checkpoint drains overview",
				Summary: "Loader checkpoint drains sticky view slab loader overview",
				Atoms:   3,
			},
			thinChars:  thinChars,
			wantThin:   true,
			wantReason: ReasonRepeatsTitle,
		},
		{
			name: "summary with a new word is not a repeat",
			card: CardInput{
				Title:   "Sticky view slab loader checkpoint drains overview",
				Summary: "Sticky view slab loader checkpoint drains overview before shutdown",
				Atoms:   1,
			},
			thinChars:  thinChars,
			wantThin:   false,
			wantReason: "",
		},
		{
			name:       "pinned card is never thin by short",
			card:       CardInput{Title: "Scheduler retry", Summary: "Short.", Atoms: 0, Pinned: true},
			thinChars:  thinChars,
			wantThin:   false,
			wantReason: "",
		},
		{
			name: "pinned card is never thin by repeats_title",
			card: CardInput{
				Title:   "Sticky view slab loader checkpoint drains overview",
				Summary: "Sticky view slab loader checkpoint drains overview",
				Atoms:   1,
				Pinned:  true,
			},
			thinChars:  thinChars,
			wantThin:   false,
			wantReason: "",
		},
		{
			name:       "thin_chars 0 turns the short rule off",
			card:       CardInput{Title: "Scheduler retry", Summary: "Short.", Atoms: 0},
			thinChars:  0,
			wantThin:   false,
			wantReason: "",
		},
		{
			name: "thin_chars 0 keeps the repeats_title rule",
			card: CardInput{
				Title:   "Sticky view slab loader checkpoint drains overview",
				Summary: "Sticky view slab loader checkpoint drains overview",
				Atoms:   1,
			},
			thinChars:  0,
			wantThin:   true,
			wantReason: ReasonRepeatsTitle,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gotThin, gotReason := Thin(tt.card, tt.thinChars)
			if gotThin != tt.wantThin || gotReason != tt.wantReason {
				t.Errorf("Thin() = (%v, %q), want (%v, %q)", gotThin, gotReason, tt.wantThin, tt.wantReason)
			}
		})
	}
}
