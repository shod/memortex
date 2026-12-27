package panel

// StateBadge is the view value of the "state" sub-template: a colored dot
// and a word. Kind is one of "ok", "warn", "fail" or "none".
//
// @created-by T005
// @spec FR-021
type StateBadge struct {
	Kind string
	Word string
}

// stateDisabledByConfig is the state word of a collector that is off in the
// config. Its badge is neutral: an off collector is not a failure.
//
// @created-by T024
// @spec 042-agent-collector-switch/FR-009
const stateDisabledByConfig = "disabled (config)"

// stateOf maps a status word to a StateBadge. The word is kept as it is, so
// the badge never shows an empty word. An unknown word has the kind "none".
//
// @created-by T005
// @modified-by T009, T024
// @spec FR-021
func stateOf(word string) StateBadge {
	kind := "none"
	switch word {
	case stateDisabledByConfig:
		kind = "none"
	case "ok", "enabled", "running":
		kind = "ok"
	case "paused", "partial":
		kind = "warn"
	case "failed", "error", "errors", "down":
		kind = "fail"
	}
	return StateBadge{Kind: kind, Word: word}
}
