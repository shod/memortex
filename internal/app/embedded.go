package app

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path"
	"runtime"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/shod/memortex/ext"
	"github.com/shod/memortex/internal/app/scheduler"
	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/exthost"
	"github.com/shod/memortex/internal/mcpserver"
	"github.com/shod/memortex/internal/perfslack"
	"github.com/shod/memortex/internal/store"
)

// This file is the entry of the test kit (ext/exttest). It starts the real daemon in the
// current process with the test hooks of runHooks. It never imports package testing, so no
// test flag reaches a production binary.

// missingClaudeCommand is the claude command of an embedded daemon when the caller gives none.
// No program with this name exists, so no real LLM runs.
//
// @created-by T017
const missingClaudeCommand = "memortex-embedded-missing-claude"

// missingCodexCommand is the codex command of an embedded daemon. No program with
// this name exists, so no real LLM runs.
//
// @created-by T010
const missingCodexCommand = "memortex-embedded-missing-codex"

// embeddedReadyWait is the time that StartEmbedded waits for the ready record.
//
// @created-by T017
const embeddedReadyWait = 15 * time.Second

// embeddedStopWait is the time that Stop waits for the daemon to end.
//
// @created-by T017
const embeddedStopWait = 20 * time.Second

// EmbeddedClock is a fake clock. It moves only when Advance or Set is called. It is the
// clock of a module, the contradiction check and the export runners of an embedded daemon, and
// the clock that a module sees through ext.Daemon.Now.
//
// @created-by T017
type EmbeddedClock struct {
	mu      sync.Mutex
	now     time.Time
	waiters []embeddedWaiter
}

// embeddedWaiter is one pending After call.
type embeddedWaiter struct {
	at time.Time
	ch chan time.Time
}

// NewEmbeddedClock returns a fake clock that starts at start.
//
// @created-by T017
func NewEmbeddedClock(start time.Time) *EmbeddedClock {
	return &EmbeddedClock{now: start}
}

// Now returns the time of the clock.
//
// @created-by T017
func (c *EmbeddedClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

// After returns a channel that gets the time once the clock has moved by d.
//
// @created-by T017
func (c *EmbeddedClock) After(d time.Duration) <-chan time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	ch := make(chan time.Time, 1)
	at := c.now.Add(d)
	if d <= 0 {
		ch <- c.now
		return ch
	}
	c.waiters = append(c.waiters, embeddedWaiter{at: at, ch: ch})
	return ch
}

// Advance moves the clock forward by d and fires the waiters that are due.
//
// @created-by T017
func (c *EmbeddedClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.setLocked(c.now.Add(d))
}

// Set moves the clock to t and fires the waiters that are due.
//
// @created-by T017
func (c *EmbeddedClock) Set(t time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.setLocked(t)
}

// setLocked sets the time and fires the due waiters. The caller holds c.mu.
func (c *EmbeddedClock) setLocked(t time.Time) {
	c.now = t
	kept := c.waiters[:0]
	for _, w := range c.waiters {
		if w.at.After(t) {
			kept = append(kept, w)
			continue
		}
		w.ch <- t
	}
	c.waiters = kept
}

// EmbeddedOptions are the settings of StartEmbedded.
//
// @created-by T017
type EmbeddedOptions struct {
	// ConfigPath is the config file. The caller writes it before the start.
	ConfigPath string
	// DataDir is the data folder.
	DataDir string
	// Modules are the extension modules of the daemon.
	Modules []ext.Module
	// Clock is the fake clock. Nil gives a new clock that starts at ClockStart.
	Clock *EmbeddedClock
	// ClockStart is the start time of a new fake clock. The zero value gives 2026-01-01 UTC.
	ClockStart time.Time
	// ClaudeCommand replaces the claude command. Empty gives a missing command.
	ClaudeCommand string
	// Tick replaces the scheduler tick (0 = default).
	Tick time.Duration
	// AfterTick is called after each planning pass of the scheduler (nil = none).
	AfterTick func()
}

// Embedded is a daemon that runs in the current process.
//
// @created-by T017
// @modified-by T023
type Embedded struct {
	cfg    config.Config
	clock  *EmbeddedClock
	claude string
	cancel context.CancelFunc
	done   chan int
	stderr *embeddedBuffer
	st     *store.Store
	host   *exthost.Host

	mu      sync.Mutex
	stopped bool
	code    int
}

// embeddedBuffer is a bytes.Buffer that many goroutines can write.
type embeddedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

// Write appends p to the buffer.
func (l *embeddedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

// String returns the text written so far.
func (l *embeddedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

// embeddedEnv returns the environment of an embedded daemon and of its CLI calls. It holds
// only the test variables of the claude and codex commands, so nothing of the real environment
// leaks in.
//
// @created-by T017
// @modified-by T010
func embeddedEnv(claude string) func(string) string {
	return func(key string) string {
		switch key {
		case claudeCommandEnv:
			return claude
		case codexCommandEnv:
			return missingCodexCommand
		}
		return ""
	}
}

// resolveEmbedded resolves the config of an embedded daemon from its two paths.
func resolveEmbedded(configPath, dataDir, claude string) (config.Config, error) {
	home, _ := os.UserHomeDir()
	cfg, err := config.Resolve(config.Overrides{ConfigPath: configPath, DataDir: dataDir},
		embeddedEnv(claude), runtime.GOOS, home)
	if err != nil {
		return config.Config{}, errors.New(configMessage(err))
	}
	return cfg, nil
}

// StartEmbedded runs the real daemon in this process and returns when it is ready. The
// daemon uses the config at o.ConfigPath, so the caller sets api_port there. Stop ends it. A
// cancelled ctx stops it too.
//
// @created-by T017
// @spec FR-026b
func StartEmbedded(ctx context.Context, o EmbeddedOptions) (*Embedded, error) {
	claude := o.ClaudeCommand
	if claude == "" {
		claude = missingClaudeCommand
	}
	cfg, err := resolveEmbedded(o.ConfigPath, o.DataDir, claude)
	if err != nil {
		return nil, err
	}
	clock := o.Clock
	if clock == nil {
		start := o.ClockStart
		if start.IsZero() {
			start = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
		}
		clock = NewEmbeddedClock(start)
	}
	var host *exthost.Host
	if len(o.Modules) > 0 {
		host, err = exthost.Build(o.Modules, cfg, coreNames(commands()))
		if err != nil {
			return nil, errors.New("memortex: " + moduleBuildMessage(err))
		}
	}

	e := &Embedded{cfg: cfg, clock: clock, claude: claude, done: make(chan int, 1), stderr: &embeddedBuffer{}, host: host}
	ready := make(chan struct{})
	var readyOnce sync.Once
	hooks := &runHooks{
		host: host, moduleNames: moduleNamesOf(o.Modules), tick: o.Tick, claudeCommand: claude, codexCommand: missingCodexCommand,
		afterTick:   o.AfterTick,
		moduleClock: clock.Now, exportClock: clock, exchangeClock: clock, contradictClock: clock,
		jobClock: clock, scopeClock: clock,
		afterStart: func(_ *scheduler.Scheduler, st *store.Store) { e.st = st },
		afterReady: func(*slog.Logger) { readyOnce.Do(func() { close(ready) }) },
	}
	runCtx, cancel := context.WithCancel(ctx)
	e.cancel = cancel
	go func() { e.done <- runDaemonWith(runCtx, cfg, e.stderr, hooks) }()

	select {
	case <-ready:
		return e, nil
	case code := <-e.done:
		cancel()
		return nil, fmt.Errorf("daemon ended with code %d before it was ready: %s", code, e.stderr.String())
	case <-time.After(perfslack.Scale(embeddedReadyWait)):
		cancel()
		<-e.done
		return nil, fmt.Errorf("daemon was not ready in time: %s", e.stderr.String())
	}
}

// Config returns the resolved config of the daemon.
//
// @created-by T017
func (e *Embedded) Config() config.Config { return e.cfg }

// Clock returns the fake clock of the daemon.
//
// @created-by T017
func (e *Embedded) Clock() *EmbeddedClock { return e.clock }

// Env returns the environment function for CLI calls against this daemon.
//
// @created-by T017
func (e *Embedded) Env() func(string) string { return embeddedEnv(e.claude) }

// Stderr returns the text that the daemon wrote to its error stream.
//
// @created-by T017
func (e *Embedded) Stderr() string { return e.stderr.String() }

// Stop stops the daemon, waits for it to end and returns its exit code. A second call returns
// the same code.
//
// @created-by T017
func (e *Embedded) Stop() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.stopped {
		return e.code
	}
	e.cancel()
	select {
	case e.code = <-e.done:
	case <-time.After(perfslack.Scale(embeddedStopWait)):
		e.code = ExitFailure
	}
	e.stopped = true
	return e.code
}

// EmbeddedCard is one card that SeedCards writes. Empty fields get a default.
//
// @created-by T017
type EmbeddedCard struct {
	// Project is the project slug. Empty means no project.
	Project string
	// Type is the card type (default "note").
	Type string
	// Title is the card title.
	Title string
	// Summary is the card text (default: the title).
	Summary string
	// Keywords is the keyword text.
	Keywords string
	// Importance is 1..3 (default 2).
	Importance int
	// OccurredAt is the time of the event (default: the fake clock time).
	OccurredAt time.Time
	// Entities maps an entity kind (tech, person, topic, org, file) to the names that the card links to.
	//
	// @created-by T026
	Entities map[string][]string
	// SegmentText is the text of the segment of the card. A non-empty text makes the seed create one
	// carded segment for the item and link the card to it, so the card is evidence with a segment.
	//
	// @created-by T053
	SegmentText string
	// RepoRoot is the root folder of the repository of the item of the card. A non-empty value
	// makes the item a session item (source kind claude_code) that is linked to a scope repository
	// with this root, so the scope recompute of the daemon decides the scope of the card from the
	// origin that it reads in that folder.
	//
	// @created-by T055
	RepoRoot string
	// ItemPath is the relative slash path of a markdown file. A non-empty value makes the item a
	// file item of a markdown source, with this path as its external id and its url, so a rule
	// of a module that reads the path of a markdown card can match the card. It cannot be set
	// together with RepoRoot.
	//
	// @created-by T057
	ItemPath string
	// ItemTitle is the title of the item (default: the last element of ItemPath). It is used only
	// with ItemPath.
	//
	// @created-by T057
	ItemTitle string
}

// SeedCards writes the cards into the store of the daemon, one item for each card, and returns
// the card ids. It does the work of the store seed helper without package testing.
//
// @created-by T017
func (e *Embedded) SeedCards(ctx context.Context, cards []EmbeddedCard) ([]int64, error) {
	if e.st == nil {
		return nil, errors.New("daemon store is not open")
	}
	sourceID, err := e.st.UpsertSource(ctx, store.Source{Kind: "manual", Name: "exttest", Enabled: true})
	if err != nil {
		return nil, fmt.Errorf("upsert source: %w", err)
	}
	// A card with a repository root belongs to a session item: the scope rule of the core makes
	// only such an item team when its repository is team.
	var sessionSourceID, markdownSourceID int64
	projects := map[string]int64{}
	ids := make([]int64, 0, len(cards))
	for _, c := range cards {
		var projectID *int64
		if c.Project != "" {
			id, ok := projects[c.Project]
			if !ok {
				if id, err = e.st.UpsertProject(ctx, store.Project{Slug: c.Project, Name: c.Project}); err != nil {
					return nil, fmt.Errorf("upsert project: %w", err)
				}
				projects[c.Project] = id
			}
			projectID = &id
		}
		occurred := c.OccurredAt
		if occurred.IsZero() {
			occurred = e.clock.Now()
		}
		itemSource, itemKind := sourceID, "note"
		item := store.Item{ExternalID: fmt.Sprintf("seed-%d", embeddedSeq.next()), ProjectID: projectID, OccurredAt: occurred}
		if c.ItemPath != "" {
			if c.RepoRoot != "" {
				return nil, errors.New("seed card: ItemPath and RepoRoot cannot be set together")
			}
			if markdownSourceID == 0 {
				if markdownSourceID, err = e.st.UpsertSource(ctx, store.Source{Kind: "markdown", Name: "exttest-docs", Enabled: true}); err != nil {
					return nil, fmt.Errorf("upsert markdown source: %w", err)
				}
			}
			itemSource, itemKind = markdownSourceID, "file"
			item.ExternalID, item.URL, item.Title = c.ItemPath, c.ItemPath, c.ItemTitle
			if item.Title == "" {
				item.Title = path.Base(c.ItemPath)
			}
		}
		if c.RepoRoot != "" {
			if sessionSourceID == 0 {
				if sessionSourceID, err = e.st.UpsertSource(ctx, store.Source{Kind: "claude_code", Name: "exttest-session", Enabled: true}); err != nil {
					return nil, fmt.Errorf("upsert session source: %w", err)
				}
			}
			itemSource, itemKind = sessionSourceID, "session"
		}
		item.SourceID, item.Kind = itemSource, itemKind
		itemID, err := e.st.CreateItem(ctx, item)
		if err != nil {
			return nil, fmt.Errorf("create item: %w", err)
		}
		if c.RepoRoot != "" {
			if err := e.linkSeedRepo(ctx, itemSource, itemID, c.RepoRoot); err != nil {
				return nil, err
			}
		}
		typ, importance := c.Type, c.Importance
		if typ == "" {
			typ = "note"
		}
		if importance == 0 {
			importance = 2
		}
		summary := c.Summary
		if summary == "" {
			summary = c.Title
		}
		var segmentID *int64
		if c.SegmentText != "" {
			sum := sha256.Sum256([]byte(c.SegmentText))
			seg, err := e.st.CreateSegment(ctx, store.Segment{
				ItemID: itemID, Seq: 1, Text: c.SegmentText, ContentHash: hex.EncodeToString(sum[:]),
				StartedAt: occurred, EndedAt: occurred.Add(time.Minute), Status: "carded",
			})
			if err != nil {
				return nil, fmt.Errorf("create segment: %w", err)
			}
			segmentID = &seg
		}
		id, err := e.st.CreateCard(ctx, store.Card{
			ItemID: itemID, SegmentID: segmentID, Seq: 1, ProjectID: projectID, Type: typ, Title: c.Title,
			Summary: summary, Keywords: c.Keywords, Importance: importance, OccurredAt: occurred,
		})
		if err != nil {
			return nil, fmt.Errorf("create card: %w", err)
		}
		if err := e.linkSeedEntities(ctx, id, c.Entities); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, nil
}

// EmbeddedCardUpdate is the change that UpdateSeedCard applies to a card. An empty field is left
// as it is.
//
// @created-by T057
type EmbeddedCardUpdate struct {
	// Summary is the new card text.
	Summary string
	// SegmentText is the new text of the segment of the card.
	SegmentText string
}

// UpdateSeedCard changes a stored card in place, as the card writer does when a collected file
// changes: the card keeps its id and gets a new updated_at, and its segment gets the new text. It
// fails when the card has no segment and a segment text is given.
//
// @created-by T057
func (e *Embedded) UpdateSeedCard(ctx context.Context, id int64, u EmbeddedCardUpdate) error {
	if e.st == nil {
		return errors.New("daemon store is not open")
	}
	card, err := e.st.GetCard(ctx, id)
	if err != nil {
		return fmt.Errorf("read card %d: %w", id, err)
	}
	if u.Summary != "" {
		card.Summary = u.Summary
	}
	if err := e.st.UpdateCard(ctx, card); err != nil {
		return fmt.Errorf("update card %d: %w", id, err)
	}
	if u.SegmentText == "" {
		return nil
	}
	if card.SegmentID == nil {
		return fmt.Errorf("card %d has no segment", id)
	}
	// The store has no call that rewrites the text of a segment: a collector replaces a changed
	// file through its own path. A second connection does the same UPDATE.
	if _, err := ExecEmbeddedDatabase(ctx, e.cfg.DataDir, "UPDATE segments SET text = ? WHERE id = ?", u.SegmentText, *card.SegmentID); err != nil {
		return fmt.Errorf("update the segment of card %d: %w", id, err)
	}
	return nil
}

// linkSeedRepo links the seeded item to the scope repository with the given root. It uses the
// store call of the collector, so the repository fact is the same as a collected session has. The
// repository stays personal until the scope recompute of the daemon runs.
//
// @created-by T055
func (e *Embedded) linkSeedRepo(ctx context.Context, sourceID, itemID int64, root string) error {
	rows, err := e.Query(ctx, "SELECT external_id, kind, COALESCE(title, ''), occurred_at FROM items WHERE id = ?", itemID)
	if err != nil || len(rows) != 1 {
		return fmt.Errorf("read seeded item %d: %w", itemID, err)
	}
	occurred, err := time.Parse(time.RFC3339Nano, fmt.Sprint(rows[0][3]))
	if err != nil {
		return fmt.Errorf("read time of seeded item %d: %w", itemID, err)
	}
	_, err = e.st.ApplyFileUpdate(ctx, store.FileUpdate{
		File: store.SourceFile{SourceID: sourceID, Path: fmt.Sprintf("seed/item-%d", itemID)},
		Item: store.Item{
			SourceID: sourceID, ExternalID: fmt.Sprint(rows[0][0]), Kind: fmt.Sprint(rows[0][1]),
			Title: fmt.Sprint(rows[0][2]), OccurredAt: occurred,
		},
		RepoRoot: root,
	})
	if err != nil {
		return fmt.Errorf("link seeded item %d to repository: %w", itemID, err)
	}
	return nil
}

// linkSeedEntities creates the entities of a seeded card and links the card to them.
//
// @created-by T026
func (e *Embedded) linkSeedEntities(ctx context.Context, cardID int64, entities map[string][]string) error {
	for kind, names := range entities {
		for _, name := range names {
			entityID, err := e.st.UpsertEntity(ctx, store.Entity{Kind: kind, Name: name})
			if err != nil {
				return fmt.Errorf("upsert entity: %w", err)
			}
			if err := e.st.LinkCardEntity(ctx, cardID, entityID); err != nil {
				return fmt.Errorf("link entity: %w", err)
			}
		}
	}
	return nil
}

// embeddedSeq makes the external ids of seeded items unique in the process.
var embeddedSeq seqCounter

// seqCounter is a counter that many goroutines can use.
type seqCounter struct {
	mu sync.Mutex
	n  int64
}

// next returns the next number.
func (s *seqCounter) next() int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.n++
	return s.n
}

// Query runs a read query on the store of the daemon and returns all rows. A []byte value
// is returned as a string.
//
// @created-by T017
func (e *Embedded) Query(ctx context.Context, query string, args ...any) ([][]any, error) {
	if e.st == nil {
		return nil, errors.New("daemon store is not open")
	}
	return queryRows(ctx, e.st, query, args...)
}

// queryRows runs query on the read handle of st and collects every row.
func queryRows(ctx context.Context, st *store.Store, query string, args ...any) ([][]any, error) {
	rows, err := st.Reader().QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	cols, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	var out [][]any
	for rows.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, err
		}
		for i, v := range vals {
			if b, ok := v.([]byte); ok {
				vals[i] = string(b)
			}
		}
		out = append(out, vals)
	}
	return out, rows.Err()
}

// EmbeddedHostOptions are the settings of NewEmbeddedHost.
//
// @created-by T017
type EmbeddedHostOptions struct {
	// ConfigPath is the config file (may not exist).
	ConfigPath string
	// DataDir is the data folder.
	DataDir string
	// Modules are the extension modules. The first enabled one gives the ext.Daemon.
	Modules []ext.Module
	// Clock is the fake clock (nil = a new clock at 2026-01-01 UTC).
	Clock *EmbeddedClock
}

// NewEmbeddedHost opens a store in the data folder, applies the module tracks, calls the start
// hooks and returns the ext.Daemon of the first enabled module. There is no daemon loop, no
// runner and no API. The returned function closes the store.
//
// @created-by T017
// @spec FR-026b
func NewEmbeddedHost(ctx context.Context, o EmbeddedHostOptions) (ext.Daemon, func() error, error) {
	cfg, err := resolveEmbedded(o.ConfigPath, o.DataDir, missingClaudeCommand)
	if err != nil {
		return nil, nil, err
	}
	if err := os.MkdirAll(cfg.DataDir, 0o700); err != nil {
		return nil, nil, fmt.Errorf("create data folder: %w", err)
	}
	host, err := exthost.Build(o.Modules, cfg, coreNames(commands()))
	if err != nil {
		return nil, nil, errors.New("memortex: " + moduleBuildMessage(err))
	}
	names := host.Names()
	if len(names) == 0 {
		return nil, nil, errors.New("no enabled module")
	}
	clock := o.Clock
	if clock == nil {
		clock = NewEmbeddedClock(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	}
	_, instOpt, err := loadInstance(cfg)
	if err != nil {
		return nil, nil, err
	}
	st, err := store.Open(ctx, config.StorePath(cfg.DataDir), store.ReadWrite, instOpt)
	if err != nil {
		return nil, nil, fmt.Errorf("open store: %w", err)
	}
	deps := exthost.DaemonDeps{Store: st, Now: clock.Now, Scope: moduleScopeState(cfg)}
	if err := host.Prepare(ctx, deps); err != nil {
		_ = st.Close()
		return nil, nil, err
	}
	d, ok := host.Daemon(names[0], deps)
	if !ok {
		_ = st.Close()
		return nil, nil, errors.New("module daemon not found")
	}
	return d, st.Close, nil
}

// EmbeddedToolOptions select the MCP server of Embedded.CallTool and Embedded.ToolNames.
//
// @created-by T020
type EmbeddedToolOptions struct {
	// Modules are the modules of the MCP server. Nil means the modules of the daemon. A test
	// sets other modules to model an mcp process that is newer than the daemon.
	Modules []ext.Module
	// Profile is the name of a client profile of the config (--profile). Empty is the default.
	Profile string
}

// EmbeddedToolAnswer is the answer of one MCP tool call.
//
// @created-by T020
type EmbeddedToolAnswer struct {
	Text    string
	IsError bool
}

// ToolNames lists the tools of an MCP server for the modules and the profile of o.
//
// @created-by T020
func (e *Embedded) ToolNames(ctx context.Context, modules []ext.Module, o EmbeddedToolOptions) ([]string, error) {
	var names []string
	err := e.withMCPSession(ctx, modules, o, func(cs *mcp.ClientSession) error {
		for t, err := range cs.Tools(ctx, nil) {
			if err != nil {
				return err
			}
			names = append(names, t.Name)
		}
		return nil
	})
	return names, err
}

// CallTool calls one tool of an MCP server that runs in this process. The server is the real
// server of `memortex mcp`: it opens the store read-only and uses the profile of o. The
// server ends before the call returns, so no file stays open.
//
// @created-by T020
// @spec FR-006
func (e *Embedded) CallTool(ctx context.Context, modules []ext.Module, o EmbeddedToolOptions, name string, args any) (EmbeddedToolAnswer, error) {
	var ans EmbeddedToolAnswer
	err := e.withMCPSession(ctx, modules, o, func(cs *mcp.ClientSession) error {
		res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
		if err != nil {
			return err
		}
		ans.IsError = res.IsError
		for _, c := range res.Content {
			if tc, ok := c.(*mcp.TextContent); ok {
				ans.Text += tc.Text
			}
		}
		return nil
	})
	return ans, err
}

// withMCPSession runs the MCP server of the daemon config over an in-memory transport and
// gives fn the client side. `modules` is the module list of the daemon; o.Modules replaces it.
func (e *Embedded) withMCPSession(ctx context.Context, modules []ext.Module, o EmbeddedToolOptions, fn func(*mcp.ClientSession) error) error {
	if o.Modules != nil {
		modules = o.Modules
	}
	profile, msg := resolveMCPProfile(e.cfg, o.Profile)
	if msg != "" {
		return errors.New(msg)
	}
	opts := []mcpserver.Option{mcpserver.WithProfile(profile), mcpserver.WithClock(e.clock.Now)}
	if len(modules) > 0 {
		host, err := exthost.Build(modules, e.cfg, coreNames(commands()))
		if err != nil {
			return errors.New("memortex: " + moduleBuildMessage(err))
		}
		opts = append(opts, mcpserver.WithTools(moduleTools(host, e.cfg, noEnv)),
			mcpserver.WithDerivedCardTypes(moduleCardTypes(host)))
	}
	srv := newMCPServer(e.cfg, opts...)

	runCtx, cancel := context.WithCancel(ctx)
	serverT, clientT := mcp.NewInMemoryTransports()
	done := make(chan error, 1)
	go func() { done <- srv.Run(runCtx, serverT) }()
	// Cancel first, then wait: Run closes the store when it returns.
	defer func() {
		cancel()
		// Run ends with the cancel; its error is not a test result.
		if err := <-done; err != nil && !errors.Is(err, context.Canceled) {
			slog.Default().Debug("embedded MCP server ended with an error")
		}
	}()
	client := mcp.NewClient(&mcp.Implementation{Name: "exttest", Version: "1"}, nil)
	cs, err := client.Connect(runCtx, clientT, nil)
	if err != nil {
		return fmt.Errorf("connect to the MCP server: %w", err)
	}
	defer func() { _ = cs.Close() }()
	return fn(cs)
}

// RunJob starts one pass of a job of a module and waits until it ends or ctx ends. The pause
// policy of the job applies.
//
// @created-by T023
func (e *Embedded) RunJob(ctx context.Context, module, job string) error {
	if e.host == nil {
		return errors.New("no module is enabled")
	}
	return e.host.RunJob(ctx, module, job)
}

// moduleNamesOf returns the names of the modules.
//
// @created-by T030
func moduleNamesOf(modules []ext.Module) []string {
	names := make([]string, 0, len(modules))
	for _, m := range modules {
		names = append(names, m.Name())
	}
	return names
}

// noEnv is the environment of the embedded host: it has no variable, so a test never finds the
// live daemon through an environment override.
func noEnv(string) string { return "" }

// SeedEmbeddedDatabase loads the SQL file sqlPath into a new database in dataDir, before the
// store is opened. The file is a dump with CREATE statements and a user_version. It fails when
// the database exists already, so a test cannot seed one folder twice.
//
// @created-by T042
func SeedEmbeddedDatabase(ctx context.Context, dataDir, sqlPath string) error {
	text, err := os.ReadFile(sqlPath) //nolint:gosec // G304: the path is a test fixture chosen by the test author
	if err != nil {
		return fmt.Errorf("seed database: %w", err)
	}
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return fmt.Errorf("seed database: create data folder: %w", err)
	}
	path := config.StorePath(dataDir)
	if _, err := os.Stat(path); err == nil {
		return errors.New("seed database: the database exists already")
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return fmt.Errorf("seed database: %w", err)
	}
	defer func() { _ = db.Close() }()
	if _, err := db.ExecContext(ctx, string(text)); err != nil {
		return fmt.Errorf("seed database: %w", err)
	}
	return nil
}

// ExecEmbeddedDatabase runs one write statement on the database file in dataDir and returns the
// number of rows that it changed. The daemon must not run: the caller stops it first. A test uses
// it to damage the cache columns of a table and then starts the daemon again.
//
// @created-by T055
func ExecEmbeddedDatabase(ctx context.Context, dataDir, query string, args ...any) (int64, error) {
	db, err := sql.Open("sqlite", config.StorePath(dataDir)+"?_pragma=busy_timeout(5000)")
	if err != nil {
		return 0, fmt.Errorf("exec on database: %w", err)
	}
	defer func() { _ = db.Close() }()
	res, err := db.ExecContext(ctx, query, args...)
	if err != nil {
		return 0, fmt.Errorf("exec on database: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("exec on database: %w", err)
	}
	return n, nil
}
