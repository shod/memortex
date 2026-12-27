// Package carder turns batches of segments into search cards with an LLM.
//
// It sends a batch to a provider, validates the structured answer, redacts
// the answer and any error text with pkg/redact, and stores the cards.
//
// The package never logs segment, card or answer text. Log only counts,
// IDs, durations and error classes.
//
// The contracts are in specs/005-card-generation/contracts/ (llm-io.md,
// provider.md, store-api.md, status-output.md).
package carder
