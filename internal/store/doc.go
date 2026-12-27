// Package store owns the SQLite database of memortex: the schema, migrations,
// backups and the repositories for cards, sessions and settings, including the
// FTS5 index. Only the daemon opens the store in ReadWrite mode; other readers
// use ReadOnly mode. The public API is described in
// specs/001-storage-search/contracts/store.md.
package store
