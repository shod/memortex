// Package queue builds batches of segments for card generation.
//
// It selects pending segments from the store, groups them into batches
// within a character budget, and applies backoff when the provider reports
// a limit or an error.
//
// The package never logs segment, card or answer text. Log only counts,
// IDs and durations.
//
// The contracts are in specs/005-card-generation/contracts/ (store-api.md,
// llm-io.md, provider.md).
package queue
