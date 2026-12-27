package outcome

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"
	"strings"

	"github.com/shod/memortex/pkg/redact"
)

// Mask returns a copy of the outcome with every secret in every text field
// replaced by a redaction marker. The original input stays unchanged.
//
// @created-by T029
// @modified-by T037
func Mask(in Input, r *redact.Redactor) Input {
	mask := func(s string) string { return r.Redact(s).Text }
	out := Input{Project: mask(in.Project), Summary: mask(in.Summary)}
	if in.Decisions != nil {
		out.Decisions = make([]Decision, len(in.Decisions))
		for i, d := range in.Decisions {
			out.Decisions[i] = Decision{Text: mask(d.Text), Reason: mask(d.Reason)}
		}
	}
	if in.Rejected != nil {
		out.Rejected = make([]Rejected, len(in.Rejected))
		for i, x := range in.Rejected {
			out.Rejected[i] = Rejected{Option: mask(x.Option), Reason: mask(x.Reason)}
		}
	}
	if in.Problems != nil {
		out.Problems = make([]Problem, len(in.Problems))
		for i, p := range in.Problems {
			out.Problems[i] = Problem{Problem: mask(p.Problem), Fix: mask(p.Fix)}
		}
	}
	if in.Tags != nil {
		out.Tags = make([]string, len(in.Tags))
		for i, t := range in.Tags {
			out.Tags[i] = mask(t)
		}
	}
	return out
}

// Hash returns the hex sha256 of the canonical JSON of the outcome.
// Canonical form: text fields trimmed, project lower-cased, tags trimmed, lower-cased, sorted and
// without duplicates. The order of decisions, rejected options and problems
// is kept. Call Hash on the masked input.
//
// @created-by T029
// @modified-by T037
func Hash(in Input) string {
	t := strings.TrimSpace
	c := Input{Project: strings.ToLower(t(in.Project)), Summary: t(in.Summary)}
	for _, d := range in.Decisions {
		c.Decisions = append(c.Decisions, Decision{Text: t(d.Text), Reason: t(d.Reason)})
	}
	for _, x := range in.Rejected {
		c.Rejected = append(c.Rejected, Rejected{Option: t(x.Option), Reason: t(x.Reason)})
	}
	for _, p := range in.Problems {
		c.Problems = append(c.Problems, Problem{Problem: t(p.Problem), Fix: t(p.Fix)})
	}
	for _, tag := range in.Tags {
		c.Tags = append(c.Tags, strings.ToLower(t(tag)))
	}
	slices.Sort(c.Tags)
	c.Tags = slices.Compact(c.Tags)
	data, err := json.Marshal(c)
	if err != nil {
		// Marshal of plain string structs cannot fail.
		panic(err)
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
