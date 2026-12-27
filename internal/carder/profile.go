package carder

import (
	"encoding/json"
	"fmt"
	"slices"

	"github.com/shod/memortex/internal/store"
)

// Profile is the prompt profile of one batch: the extra instruction block and
// the card types the model may use.
//
// @created-by T010
type Profile struct {
	ID      string
	Version int
	// Block is appended to SystemPrompt after a blank line. Empty means no block.
	Block string
	// Types is the allowed card_type list; its order is the order of the schema enum.
	Types []string
}

// ProfileFunc picks the profile for one batch.
//
// @created-by T010
type ProfileFunc func(store.BatchContext) Profile

// DefaultProfile returns the built-in profile: SystemPrompt and CardSchema as they are.
//
// @created-by T010
func DefaultProfile() Profile {
	return Profile{
		ID:      "default",
		Version: 1,
		Types:   append([]string(nil), cardTypes...),
	}
}

// ComposeSystem returns the system prompt of the profile.
//
// A profile without a block gets SystemPrompt byte for byte. A profile with a
// block gets SystemPrompt, a blank line and the block.
//
// @created-by T010
// @modified-by T011
func ComposeSystem(p Profile) string {
	if p.Block == "" {
		return SystemPrompt
	}
	return SystemPrompt + "\n\n" + p.Block
}

// ComposeSchema returns the answer schema of the profile. mode is "dialog" or "run".
//
// The built-in default profile gets CardSchema byte for byte. Any other profile
// gets a copy of CardSchema with only the card_type enum replaced by the
// allowed list of allowedTypes: empty Types means the built-in list, and in
// mode "run" the enum also lists "run" when Types does not. Validate uses the
// same rule.
//
// @created-by T010
// @modified-by T011
// @modified-by REVIEW-FIX-032
func ComposeSchema(p Profile, mode string) ([]byte, error) {
	types := allowedTypes(p.Types, mode)
	if p.Block == "" && slices.Equal(types, cardTypes) {
		return CardSchema, nil
	}

	var doc map[string]any
	if err := json.Unmarshal(CardSchema, &doc); err != nil {
		return nil, fmt.Errorf("carder: decode card schema: %w", err)
	}
	ct, err := cardTypeProperty(doc)
	if err != nil {
		return nil, err
	}

	enum := make([]any, len(types))
	for i, t := range types {
		enum[i] = t
	}
	ct["enum"] = enum

	out, err := json.Marshal(doc)
	if err != nil {
		return nil, fmt.Errorf("carder: encode profile schema: %w", err)
	}
	return out, nil
}

// allowedTypes returns the card_type list of a profile for one mode. An empty
// list means the built-in list. In mode "run" the run card is always allowed
// (FR-013), so "run" is added at the end when the list does not name it. The
// result is a new slice.
//
// @created-by REVIEW-FIX-032
func allowedTypes(types []string, mode string) []string {
	if len(types) == 0 {
		types = cardTypes
	}
	out := slices.Clone(types)
	if mode == "run" && !slices.Contains(out, "run") {
		out = append(out, "run")
	}
	return out
}

// cardTypeProperty returns the $defs.card.properties.card_type object of a decoded schema.
//
// @created-by T011
func cardTypeProperty(doc map[string]any) (map[string]any, error) {
	node := doc
	for _, key := range []string{"$defs", "card", "properties", "card_type"} {
		next, ok := node[key].(map[string]any)
		if !ok {
			return nil, fmt.Errorf("carder: card schema has no %q object", key)
		}
		node = next
	}
	return node, nil
}
