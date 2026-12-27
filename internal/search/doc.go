// Package search ranks cards from the store: it builds a safe FTS5 MATCH
// expression from free text, applies BM25 ranking with a freshness boost and
// returns results with filters and limits applied. It depends only on the
// store package. The public API is described in
// specs/001-storage-search/contracts/search.md.
package search
