package contradict

import (
	_ "embed"
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/pkg/redact"
)

// PromptVersion is the version of the system prompt in prompt/system_v1.txt.
// Bump it together with a new prompt file.
//
// @created-by T014
// @spec FR-006
const PromptVersion = 1

// SystemPrompt is the contradiction check system prompt (contracts/llm-io.md).
//
// @created-by T014
//
//go:embed prompt/system_v1.txt
var SystemPrompt string

// VerdictSchema is the JSON schema of the model answer.
//
// @created-by T014
//
//go:embed schema/verdict.schema.json
var VerdictSchema []byte

// AtomsMax is the number of atoms of a card that go into the input.
//
// @created-by T014
const AtomsMax = 10

// CardText is the part of a card that the model sees.
//
// @created-by T014
// @spec FR-006
type CardText struct {
	ID      int64
	Date    time.Time
	Type    string
	Title   string
	Summary string
	Atoms   []string
}

// NewCardText builds the model view of a stored card. Atoms come from atoms_json; a card
// with malformed atoms_json falls back to the lines of atoms_text.
//
// @created-by T014
func NewCardText(c store.Card) CardText {
	return CardText{
		ID:      c.ID,
		Date:    c.OccurredAt,
		Type:    c.Type,
		Title:   c.Title,
		Summary: c.Summary,
		Atoms:   cardAtoms(c),
	}
}

func cardAtoms(c store.Card) []string {
	var parsed []struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal([]byte(c.AtomsJSON), &parsed); err == nil {
		out := make([]string, 0, len(parsed))
		for _, a := range parsed {
			out = append(out, a.Text)
		}
		return out
	}
	var out []string
	for line := range strings.SplitSeq(c.AtomsText, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			out = append(out, line)
		}
	}
	return out
}

// BuildInput builds the user message of the first attempt. The older card comes first.
// All card text is masked with redact.Default().
//
// @created-by T014
// @spec FR-006
func BuildInput(older, newer CardText) string {
	var b strings.Builder
	writeCard(&b, "older_card", older)
	writeCard(&b, "newer_card", newer)
	return b.String()
}

// BuildRepeatInput builds the user message of the repeat after an invalid answer. It adds
// a <validation_error> block with the masked error text.
//
// @created-by T014
// @spec FR-006
func BuildRepeatInput(older, newer CardText, validationErr string) string {
	return BuildInput(older, newer) +
		"<validation_error>" + mask(validationErr) + "</validation_error>\n"
}

func writeCard(b *strings.Builder, tag string, c CardText) {
	b.WriteString("<" + tag + ">\n")
	b.WriteString("id: " + strconv.FormatInt(c.ID, 10) + "\n")
	b.WriteString("date: " + c.Date.UTC().Format("2006-01-02") + "\n")
	b.WriteString("type: " + maskLine(c.Type) + "\n")
	b.WriteString("title: " + maskLine(c.Title) + "\n")
	b.WriteString("summary: " + maskLine(c.Summary) + "\n")
	b.WriteString("atoms:\n")
	atoms := c.Atoms
	if len(atoms) > AtomsMax {
		atoms = atoms[:AtomsMax]
	}
	for _, a := range atoms {
		b.WriteString("- " + maskLine(a) + "\n")
	}
	b.WriteString("</" + tag + ">\n")
}

// mask replaces secrets with the redact placeholders.
func mask(s string) string {
	return redact.Default().Redact(s).Text
}

// oneLine joins the lines of a value so that one field stays on one line.
func oneLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

// maskLine masks the secrets first, so that a secret over several lines is found, and
// then puts the value on one line.
func maskLine(s string) string {
	return oneLine(mask(s))
}
