package mcpserver

import (
	"regexp"
	"slices"
	"strings"
	"testing"
)

// maxInstructionsBytes leaves a reserve below the 2 KB limit of Claude Code.
//
// @created-by T001
const maxInstructionsBytes = 2000

// instructionToolNames returns the tool names in the text: each word after "call" and each word
// with "_", except the card type error_fix.
//
// @created-by T001
func instructionToolNames(text string) []string {
	words := regexp.MustCompile(`[A-Za-z0-9_]+`).FindAllString(text, -1)
	var names []string
	for i, w := range words {
		afterCall := i > 0 && strings.EqualFold(words[i-1], "call")
		if w == "error_fix" || (!afterCall && !strings.Contains(w, "_")) {
			continue
		}
		if !slices.Contains(names, w) {
			names = append(names, w)
		}
	}
	return names
}

// TestInitializeInstructions checks that a client gets the instructions in the initialize answer.
//
// @created-by T001
func TestInitializeInstructions(t *testing.T) {
	cs := connectStore(t, newStore(t))
	if got := cs.InitializeResult().Instructions; got != agentInstructions {
		t.Errorf("instructions = %q, want the agentInstructions constant", got)
	}
}

// TestInstructionsSize checks that the text is not empty and fits the client limit.
//
// @created-by T001
func TestInstructionsSize(t *testing.T) {
	if n := len(agentInstructions); n == 0 || n > maxInstructionsBytes {
		t.Errorf("instructions have %d bytes, want 1-%d", n, maxInstructionsBytes)
	}
}

// TestInstructionsNameCoreTools checks that each tool name in the text is a registered tool of a
// server without modules.
//
// @created-by T001
func TestInstructionsNameCoreTools(t *testing.T) {
	registered := New(nil, "brain.sqlite", "test").ToolNames()
	names := instructionToolNames(agentInstructions)
	// get_card comes from the "_" rule and search from the "call" rule.
	for _, want := range []string{"search", "get_card"} {
		if !slices.Contains(names, want) {
			t.Fatalf("names found in the text = %v, want %q among them", names, want)
		}
	}
	for _, n := range names {
		if !slices.Contains(registered, n) {
			t.Errorf("the text names %q, which is not a registered tool: %v", n, registered)
		}
	}
}
