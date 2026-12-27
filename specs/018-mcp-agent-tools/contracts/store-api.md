# Contract: Store and Package API

Go API between packages. Names are binding for the tasks; bodies are the implementer's choice.

## `internal/store`

```go
// Reads (MCP process, read-only handle)
func (s *Store) ProjectBySlugFold(ctx, slug string) (Project, error)              // ErrNotFound
func (s *Store) ProjectSummary(ctx, ns string, projectID int64, now time.Time) (ProjectSummaryRow, error)
func (s *Store) DecisionRows(ctx, ns string, projectID int64, max int) ([]DecisionRow, error)
func (s *Store) MCPFailureSummary(ctx, now time.Time) (MCPFailureSummary, error)

// Writes (daemon only)
func (s *Store) RecordOutcome(ctx, in OutcomeRecord) (OutcomeIDs, error)         // one transaction
func (s *Store) AddMCPFailure(ctx, f MCPFailure, now time.Time) error            // insert + prune 7 days

// Search (extended, R13)
type CandidateQuery struct { /* existing fields */ Types []string; ExcludeProject string }
```

- `RecordOutcome`: upsert the outcome source, ensure the project, insert the item
  (`ON CONFLICT (source_id, external_id) DO NOTHING`); on conflict return the existing card ids with
  `Duplicate: true`; else insert the cards, entities, links (R7) and return the new ids.
- `validateCard` accepts type `outcome` and importance 1..4.
- `DecisionRow` = card fields + `AtomIndex` (-1 for a decision card) + `SourceKind` + entity names.

## `internal/search`

```go
type Query struct { /* existing fields */ Types []string; ExcludeProject string }
// importanceFactor(4) == 1.75
```

## `internal/outcome` (new component, `mayDependOn: [store, redact]`)

```go
type Input struct { Project, Summary string; Decisions []Decision; Rejected []Rejected; Problems []Problem; Tags []string }
func Validate(in Input) []FieldProblem                    // R3; empty = valid
func Mask(in Input, r *redact.Redactor) Input              // FR-042
func Hash(in Input) string                                 // R4, on masked input
func Build(in Input, at time.Time) store.OutcomeRecord     // R5, R7 (entities from tags)
type Recorder struct { /* store, redactor, clock */ }
func (r *Recorder) Record(ctx, in Input) (store.OutcomeIDs, []FieldProblem, error)
```

## `internal/api`

```go
type OutcomeRecorder interface {
    RecordOutcome(ctx context.Context, req apiproto.OutcomeRequest) (apiproto.OutcomeAnswer, []apiproto.FieldProblem, error)
}
type MCPFailureRecorder interface {
    RecordMCPFailure(ctx context.Context, rep apiproto.MCPFailureReport) error
}
// Deps gets: Outcomes OutcomeRecorder; MCPFailures MCPFailureRecorder (nil → 503 unavailable)
```

## `internal/apiclient`

```go
func (c *Client) RecordOutcome(ctx, req apiproto.OutcomeRequest) (apiproto.OutcomeAnswer, error) // *APIError with Fields on 400
func (c *Client) ReportMCPFailure(ctx, rep apiproto.MCPFailureReport) error
```

## `internal/mcpserver`

```go
type Daemon interface {
    RecordOutcome(ctx context.Context, in OutcomeInput) (OutcomeResult, error)   // ErrDaemonNotRunning, *DaemonError
    ReportFailure(ctx context.Context, f Failure) error
}
func WithDaemon(d Daemon) Option
func WithCurrentProject(slug string) Option   // R11
var ErrDaemonNotRunning error
```

`internal/app` implements `Daemon` with `apiclient` (lazy `Discover` on each call, so a daemon started
after the MCP process is found).
