# Contract: Go API between the collector, the store and the app

Internal contract. Names are binding for the tasks; bodies are not part of this file.

## `internal/collector/claudecode`

```go
type Options struct {
    SourceID    int64
    Config      Config             // decoded config_json (contracts/source-config.md)
    LLMWorkDir  string             // always excluded (FR-020)
    Store       *store.Store
    Now         func() time.Time   // injected clock
    Getenv      func(string) string
    Logger      *slog.Logger       // never gets collected text
}

func ParseConfig(configJSON string) (Config, error)
func New(opts Options) (*Collector, error)

func (c *Collector) Discover(ctx context.Context) ([]string, error)          // all candidate files
func (c *Collector) Process(ctx context.Context, path string) (FileResult, error)
func (c *Collector) Sync(ctx context.Context, mode SyncMode) (SyncResult, error)
func (c *Collector) MarkDirty(path string)
func (c *Collector) HasOpenSegments(ctx context.Context) (bool, error)

type SyncMode int // SyncFull (timer, manual) | SyncDirty (watcher)

type SyncResult struct {
    ItemsSeen, ItemsNew, ItemsUpdated   int
    SegmentsNew, SegmentsSkipped        int
    LinesTotal, ParseErrors             int
    Partial                             bool // some files failed; their position is kept
}

type Watcher struct{ /* fsnotify-based */ }
func NewWatcher(c *Collector, roots []string, trigger func(), opts ...WatcherOption) (*Watcher, error)
func (w *Watcher) Run(ctx context.Context) error // returns after ctx is cancelled
```

## `internal/store` additions

```go
type FileUpdate struct {
    File            SourceFile      // with ByteOffset, OpenOffset, size, mtime, state
    Item            Item            // upsert by (SourceID, ExternalID)
    ReplaceFromSeq  int             // 0 = no rebuild; else delete open/pending segments with seq >= it
    Segments        []Segment       // inserted; IDs are filled by the store
}
func (s *Store) ApplyFileUpdate(ctx context.Context, u FileUpdate) (FileUpdateResult, error)
func (s *Store) ListSourceFiles(ctx context.Context, sourceID int64) ([]SourceFile, error)
func (s *Store) MarkSourceFilesGone(ctx context.Context, sourceID int64, paths []string) error
func (s *Store) ListOpenSegments(ctx context.Context, sourceID int64) ([]OpenSegment, error)
func (s *Store) CloseSegments(ctx context.Context, closes []SegmentClose) error
func (s *Store) GetItemByExternalID(ctx context.Context, sourceID int64, externalID string) (Item, error)
func (s *Store) EnsureSource(ctx context.Context, src Source) (int64, bool, error) // create if kind missing
func (s *Store) RaiseWarning(ctx context.Context, w SourceWarning) error
func (s *Store) ClearWarning(ctx context.Context, sourceID int64, kind string) error
func (s *Store) ListWarnings(ctx context.Context) ([]SourceWarning, error)
func (s *Store) BackfillProgress(ctx context.Context) (map[int64]Progress, error)
```

`SyncRun` and `SourceFile` get the new fields of migration 0002.

## `internal/app/scheduler` additions

```go
const TriggerWatcher Trigger = "watcher"
func (s *Scheduler) TriggerWith(sourceID int64, trig Trigger)
// Result gets SegmentsNew, SegmentsSkipped, LinesTotal, ParseErrors; execute() stores them.
```

## `internal/config` addition

```go
func LLMWorkDir(dataDir string) string // <dataDir>/llm-workdir
```

## `internal/app` wiring

- Register the `claude_code` factory in the scheduler registry. The factory decodes the source
  config, builds the `Collector`, and returns an adapter that maps `TriggerTimer`/`TriggerManual` to
  `SyncFull` and `TriggerWatcher` to `SyncDirty`.
- Start one `Watcher` per enabled `claude_code` source with the daemon context; its `trigger` calls
  `sched.TriggerWith(id, scheduler.TriggerWatcher)`.
- Call `EnsureSource` for the default row after the store opens (research R10).
- `status` reads `ListWarnings` and `BackfillProgress` (contracts/status-output.md).
