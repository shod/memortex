// Package contradict finds cards whose statements contradict each other.
//
// It looks up candidate cards with internal/search, asks an LLM provider to
// compare them, redacts the answer with pkg/redact, and stores the
// result with internal/store.
//
// The package never logs card text or LLM answers. Log only counts, IDs,
// durations and error classes.
//
// The design is in specs/023-card-contradictions/ (plan.md, research.md).
//
// @created-by T001
package contradict
