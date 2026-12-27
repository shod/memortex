# Contract: package `internal/store`

Consumers: `internal/search` (this feature), `internal/app` (feature 002), collectors (004),
queue and carder (005), MCP (006), API (007). Only the daemon opens the store in `ReadWrite` mode.

```go
const SchemaVersion = 1

type Mode int
const (
    ReadWrite Mode = iota // daemon only: migrates, single connection
    ReadOnly              // readers: no migrations, version must match
)

var (
    ErrSchemaTooNew   = errors.New("store: schema version is newer than this build")
    ErrSchemaMismatch = errors.New("store: schema version differs from this build")
    ErrNotFound       = errors.New("store: not found")
    ErrInvalidCard    = errors.New("store: invalid card")
    ErrReadOnly       = errors.New("store: opened read-only")
)

func Open(ctx context.Context, path string, mode Mode, opts ...Option) (*Store, error)
func WithLogger(l *slog.Logger) Option
func WithClock(now func() time.Time) Option // backup file names
func (s *Store) Close() error
func (s *Store) Version(ctx context.Context) (int, error)
```

## Data access (one group per entity; all take `ctx`)

| Group | Methods |
|---|---|
| Cards | `CreateCard(Card) (int64, error)`, `GetCard(id)`, `UpdateCard(Card)`, `DeleteCard(id)`, `ListCards(CardFilter)` |
| Projects | `UpsertProject(Project) (int64, error)`, `GetProjectBySlug(slug)`, `ListProjects()` |
| Sources | `UpsertSource`, `GetSourceByName`, `StartSyncRun`, `FinishSyncRun` |
| Source files | `UpsertSourceFile`, `GetSourceFile(sourceID, path)` |
| Items | `CreateItem`, `GetItem`, `UpdateItem` |
| Segments | `CreateSegment`, `GetSegment`, `ListSegmentsByItem` |
| Entities | `UpsertEntity(Entity) (int64, error)`, `LinkCardEntity(cardID, entityID)`, `ListCardEntities(cardID)` |
| Links | `UpsertCardLink(CardLink)`, `ListCardLinks(cardID)` |
| Settings | `GetSetting(key) (string, bool, error)`, `SetSetting(key, value)`, `SettingInt(key, def, min, max) int` |
| Search | `SearchCandidates(CandidateQuery) ([]Candidate, error)` |

Write methods on a `ReadOnly` store return `ErrReadOnly`.

`SearchCandidates` runs the BM25 part of `docs/design/search.sql` with filters (namespace,
project slug, card type, period) and `LIMIT candidates`. It returns raw BM25 (positive),
importance, pinned and `occurred_at`; `internal/search` ranks.
