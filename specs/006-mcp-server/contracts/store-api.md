# Contract: New Store Methods

All read methods work on a `ReadOnly` store. `ReplaceProfileCards` needs a `ReadWrite` store and
returns `ErrReadOnly` otherwise. Times are UTC.

```go
// ShortCardRow is a card with its project slug, for list answers.
type ShortCardRow struct {
    ID         int64
    Title      string
    Summary    string
    Type       string
    Project    string // slug, "" when none
    OccurredAt time.Time
}

// RecentCards returns cards of the namespace with occurred_at >= since, newest first.
// projectSlug "" means all projects. An unknown slug gives an empty list.
func (s *Store) RecentCards(ctx context.Context, ns, projectSlug string, since time.Time, limit int) ([]ShortCardRow, error)

// ShortCardsByID returns the cards in the order of ids; missing ids are skipped.
func (s *Store) ShortCardsByID(ctx context.Context, ids []int64) ([]ShortCardRow, error)

// CardDetail is one card with everything get_card shows.
type CardDetail struct {
    Card     Card
    Project  string
    Entities []Entity          // kind + display name
    Related  []ShortCardRow    // up to relatedLimit, both link directions, weight desc, date desc
    Source   SourceRef
}

type SourceRef struct {
    SourceName  string
    RecordKind  string
    RecordID    string // items.external_id
    RecordTitle string
    Location    string // items.url
}

// CardDetail returns ErrNotFound for an unknown id.
func (s *Store) CardDetail(ctx context.Context, id int64, relatedLimit int) (CardDetail, error)

// ActiveProject is one row of the about_me project summary.
type ActiveProject struct {
    Slug, Name string
    Cards      int
    LastAt     time.Time
    Latest     []ShortCardRow // up to latestN, newest first
}

// ActiveProjects returns projects with cards of the namespace since `since`,
// newest LastAt first, at most maxProjects, each with up to latestN newest cards.
func (s *Store) ActiveProjects(ctx context.Context, ns string, since time.Time, maxProjects, latestN int) ([]ActiveProject, error)

// ProfileCards returns the pinned person cards of the profile item (source kind
// "manual", name "profile"), ordered by seq. No profile item gives an empty list.
func (s *Store) ProfileCards(ctx context.Context) ([]Card, error)

// ProfileSection is one parsed, redacted section.
type ProfileSection struct {
    Title, Summary, Keywords string
}

// ReplaceProfileCards writes the profile in one transaction: it upserts the item
// (external id "profile.md"), updates cards whose text changed (same id), inserts
// new positions, deletes cards with seq >= len(sections), and sets the item
// occurred_at. Cards with unchanged text keep occurred_at. Returns counts.
func (s *Store) ReplaceProfileCards(ctx context.Context, sourceID int64, location string,
    modTime time.Time, sections []ProfileSection) (ProfileWriteResult, error)

type ProfileWriteResult struct{ Inserted, Updated, Deleted, Unchanged int }
```

`ErrNotFound` is the existing not-found error of the store. Schema version errors from
`store.Open` must be distinguishable (`errors.Is`) so that the MCP server can name both versions
(contract [mcp-tools.md](mcp-tools.md) "Schema mismatch"); add a typed error if the store does not
have one yet.
