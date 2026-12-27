// Package obsidian renders the cards, entities and projects of memortex as
// Markdown notes and syncs them into an Obsidian folder (spec 010,
// FR-001...FR-019).
//
// The package never writes to the database: it reads one snapshot from the
// store and only writes files in the export folder. It never logs note paths
// or titles, because they come from card text.
//
// @created-by T001
// @spec FR-001
package obsidian
