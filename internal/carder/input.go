package carder

import (
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/pkg/redact"
)

// BuildInput builds the user input of one LLM request: the <meta> block and
// the <content> block (contracts/llm-io.md, User input). part is empty for a
// normal batch, or "part k of n" for one part of an oversize segment.
//
// Segment texts come from the database and are already redacted. The title
// and the previous card are redacted once more to guard against older rows.
//
// @created-by T016
// @modified-by T020
// @spec FR-006
func BuildInput(bc store.BatchContext, b store.Batch, part string) string {
	known := append([]string(nil), bc.KnownProjects...)
	sort.Strings(known)

	segments := part
	if segments == "" {
		segments = strconv.Itoa(len(b.Segments))
	}

	texts := make([]string, len(b.Segments))
	for i, s := range b.Segments {
		texts[i] = s.Text
	}

	var sb strings.Builder
	sb.WriteString("<meta>\n")
	sb.WriteString("source: " + bc.SourceKind + "\n")
	sb.WriteString("kind: " + bc.ItemKind + "\n")
	sb.WriteString("date: " + bc.ItemOccurredAt.UTC().Format(time.RFC3339) + "\n")
	sb.WriteString("project: " + orUnknown(bc.ProjectSlug) + "\n")
	sb.WriteString("known_projects: " + strings.Join(known, ", ") + "\n")
	sb.WriteString("title: " + orUnknown(redact.Default().Redact(bc.ItemTitle).Text) + "\n")
	sb.WriteString("mode: " + batchMode(b) + "\n")
	sb.WriteString("segments: " + segments + "\n")
	sb.WriteString("previous_card: " + previousCard(bc) + "\n")
	sb.WriteString("</meta>\n<content>\n")
	sb.WriteString(strings.Join(texts, "\n\n"))
	sb.WriteString("\n</content>")
	return sb.String()
}

// orUnknown returns "unknown" for an empty value.
//
// @created-by T020
func orUnknown(s string) string {
	if strings.TrimSpace(s) == "" {
		return "unknown"
	}
	return s
}

// batchMode is "run" when the batch has a run segment, else "dialog".
//
// @created-by T020
func batchMode(b store.Batch) string {
	if b.Mode == "run" {
		return "run"
	}
	for _, s := range b.Segments {
		if s.Kind == "run" {
			return "run"
		}
	}
	return "dialog"
}

// previousCard renders "<title> — <summary>" of the last card, or "none".
//
// @created-by T020
func previousCard(bc store.BatchContext) string {
	if bc.PreviousTitle == "" && bc.PreviousText == "" {
		return "none"
	}
	r := redact.Default()
	title := r.Redact(bc.PreviousTitle).Text
	text := r.Redact(bc.PreviousText).Text
	return title + " — " + text
}
