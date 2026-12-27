# Contract: package `internal/search`

Consumers: `cmd` debug subcommand `search` (feature 002), `internal/mcpserver` (feature 006),
`internal/api` (feature 007). Go signatures are the contract; names may gain fields, never lose them.

```go
type Searcher struct { /* store reader, clock, logger */ }

func New(r *store.Store, opts ...Option) *Searcher
func WithClock(now func() time.Time) Option
func WithLogger(l *slog.Logger) Option

// Search returns ranked cards. It never returns an error because of q.Text.
// Errors are only store errors (closed store, I/O) and context cancellation.
func (s *Searcher) Search(ctx context.Context, q Query) ([]Result, error)

// BuildMatch converts free text to an FTS5 MATCH expression.
// ok == false means the text has no searchable words (caller returns an empty result).
func BuildMatch(text string) (expr string, ok bool)
```

## Behavior

| Input | Output |
|---|---|
| `Text` with no letters or digits | `[]Result{}`, `nil` |
| `Limit <= 0` | `search.top_k` setting (default 8) |
| `Limit > 50` | 50 |
| `From > To` | `[]Result{}`, `nil` |
| unknown `Project` or `Type` | `[]Result{}`, `nil` |
| `Namespace == ""` | `personal` |

## `BuildMatch` examples

| Text | Expression |
|---|---|
| `ошибки клубного бота` (Russian: "club bot errors") | `"ошибки"* OR "клубного"* OR "бота"*` |
| `go db` | `"go" OR "db"` |
| `SQLite FTS5 migration` | `"sqlite"* OR "fts5"* OR "migration"*` |
| `"unclosed AND (` | `"unclosed"* OR "and"` |
| `ёлка` (Russian: "fir tree"; `ё` is folded to `е`) | `"елка"*` |
| `!!! ...` | `""`, `ok=false` |

Order of tokens follows the input; duplicates are removed.
