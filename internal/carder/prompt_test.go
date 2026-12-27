package carder

import (
	"os"
	"strings"
	"testing"
)

const (
	designPromptPath = "../../docs/design/card-prompt.md"
	designSchemaPath = "../../docs/design/card.schema.json"
	fence            = "```"
)

// readLF reads a file and normalizes CRLF to LF.
func readLF(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return strings.ReplaceAll(string(raw), "\r\n", "\n")
}

// promptSection2 returns the text block of section 2 of card-prompt.md.
// It finds the "## 2." heading, then the first ```text fence after it,
// and takes the lines up to the closing fence. Each line ends with LF.
func promptSection2(t *testing.T, doc string) string {
	t.Helper()
	lines := strings.Split(doc, "\n")
	i := 0
	for ; i < len(lines); i++ {
		if strings.HasPrefix(lines[i], "## 2.") {
			break
		}
	}
	if i == len(lines) {
		t.Fatal("section 2 heading not found in card-prompt.md")
	}
	for ; i < len(lines); i++ {
		if strings.TrimSpace(lines[i]) == fence+"text" {
			break
		}
	}
	if i == len(lines) {
		t.Fatal("text fence of section 2 not found in card-prompt.md")
	}
	var b strings.Builder
	for i++; i < len(lines); i++ {
		if strings.TrimSpace(lines[i]) == fence {
			return b.String()
		}
		b.WriteString(lines[i])
		b.WriteString("\n")
	}
	t.Fatal("closing fence of section 2 not found in card-prompt.md")
	return ""
}

// TestCardSchemaMatchesDesign guards the embedded schema against drift from
// docs/design/card.schema.json.
func TestCardSchemaMatchesDesign(t *testing.T) {
	want := readLF(t, designSchemaPath)
	got := strings.ReplaceAll(string(CardSchema), "\r\n", "\n")
	if got != want {
		t.Fatal("CardSchema differs from docs/design/card.schema.json; copy the design file to internal/carder/schema/")
	}
}

// TestSystemPromptMatchesDesign guards the embedded prompt against drift from
// section 2 of docs/design/card-prompt.md.
func TestSystemPromptMatchesDesign(t *testing.T) {
	want := promptSection2(t, readLF(t, designPromptPath))
	got := strings.ReplaceAll(SystemPrompt, "\r\n", "\n")
	if got != want {
		t.Fatal("SystemPrompt differs from section 2 of docs/design/card-prompt.md; update internal/carder/prompt/system_v1.txt")
	}
}
