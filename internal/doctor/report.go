package doctor

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"

	"github.com/shod/memortex/pkg/redact"
)

// WriteText prints the report as text: one line per check, the hint on an
// indented Fix: line for WARN and FAIL, then one Result: summary line.
//
// Every printed name, message and hint goes through redact here, so no secret
// reaches the output. The text has no colors.
//
// @created-by T005
// @modified-by T006
func WriteText(w io.Writer, r Report) {
	names := make([]string, len(r.Results))
	width := 0
	for i, res := range r.Results {
		names[i] = redact.Redact(res.Name).Text
		if n := utf8.RuneCountInString(names[i]); n > width {
			width = n
		}
	}

	var b strings.Builder
	for i, res := range r.Results {
		name := names[i]
		pad := strings.Repeat(" ", width-utf8.RuneCountInString(name))
		msg := redact.Redact(res.Message).Text
		line := fmt.Sprintf("%-4s  %s%s  %s", string(res.Status), name, pad, msg)
		b.WriteString(strings.TrimRight(line, " "))
		b.WriteString("\n")
		if (res.Status == StatusWarn || res.Status == StatusFail) && res.Hint != "" {
			b.WriteString("      Fix: ")
			b.WriteString(redact.Redact(res.Hint).Text)
			b.WriteString("\n")
		}
	}
	fmt.Fprintf(&b, "Result: %d ok, %d warn, %d fail, %d skipped\n",
		r.Summary.OK, r.Summary.Warn, r.Summary.Fail, r.Summary.Skip)

	_, _ = io.WriteString(w, b.String())
}

// WriteJSON prints the report as one JSON document in the shape of
// contracts/cli.md. Every string value goes through redact before encoding.
//
// The report is copied first, so the caller's data is not changed. The output
// is indented with two spaces and ends with a newline.
//
// @created-by T020
// @modified-by T022
func WriteJSON(w io.Writer, r Report) error {
	out := r
	out.Version = redact.Redact(r.Version).Text
	out.Results = make([]Result, len(r.Results))
	for i, res := range r.Results {
		res.ID = redact.Redact(res.ID).Text
		res.Name = redact.Redact(res.Name).Text
		res.Status = Status(redact.Redact(string(res.Status)).Text)
		res.Message = redact.Redact(res.Message).Text
		res.Hint = redact.Redact(res.Hint).Text
		out.Results[i] = res
	}

	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(out); err != nil {
		return fmt.Errorf("doctor: encode JSON report: %w", err)
	}
	return nil
}
