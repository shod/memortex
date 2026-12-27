package quality

// Default values of the quality rules (data-model.md).
const (
	// DefaultThinChars is the default length limit of a short summary.
	//
	// @created-by T012
	DefaultThinChars = 40
	// DefaultDupThresholdPct is the default duplicate threshold in percent.
	//
	// @created-by T012
	DefaultDupThresholdPct = 80
)

// Config holds the settings of the quality build.
//
// @created-by T012
// @spec FR-001
type Config struct {
	ThinChars       int
	DupThresholdPct int
}

// DefaultConfig returns the default settings.
//
// @created-by T012
func DefaultConfig() Config {
	return Config{ThinChars: DefaultThinChars, DupThresholdPct: DefaultDupThresholdPct}
}

// CardResult is the quality result of one card.
//
// @created-by T012
// @spec FR-001
type CardResult struct {
	ID         int64
	Thin       bool
	ThinReason string
	DupGroup   int64 // 0 = no group
	DupScore   int
}

// Stats counts the result of one build.
//
// @created-by T012
type Stats struct {
	Checked   int
	Thin      int
	DupGroups int
	DupCards  int
}

// Build checks every card and returns one result per card, in input order, with the totals.
//
// A card is thin when Thin says so (cfg.ThinChars). Duplicate groups come from Duplicates
// (cfg.DupThresholdPct) over all cards, thin cards included.
//
// @created-by T012
// @created-by T016
// @spec FR-001
// @spec FR-002
func Build(cards []CardInput, cfg Config) ([]CardResult, Stats) {
	dups := Duplicates(cards, cfg.DupThresholdPct)
	results := make([]CardResult, len(cards))
	stats := Stats{Checked: len(cards)}
	groups := make(map[int64]struct{})
	for i, c := range cards {
		r := CardResult{ID: c.ID}
		r.Thin, r.ThinReason = Thin(c, cfg.ThinChars)
		if r.Thin {
			stats.Thin++
		}
		if d, ok := dups[c.ID]; ok {
			r.DupGroup, r.DupScore = d.Group, d.Score
			stats.DupCards++
			groups[d.Group] = struct{}{}
		}
		results[i] = r
	}
	stats.DupGroups = len(groups)
	return results, stats
}
