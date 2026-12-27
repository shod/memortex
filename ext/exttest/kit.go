package exttest

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/shod/memortex/ext"
	"github.com/shod/memortex/internal/app"
	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/perfslack"
	"github.com/shod/memortex/pkg/apiclient"
	"github.com/shod/memortex/pkg/apiproto"
)

// eventBuffer is the size of the channel that Kit.Events returns.
const eventBuffer = 256

// Options are the settings of Start.
//
// @created-by T017
type Options struct {
	// Modules are the modules of the daemon.
	Modules []ext.Module
	// Config is TOML text that is added to the test config, after the lines of the kit.
	Config string
	// Start is the start time of the fake clock. The zero value gives 2026-01-01 UTC.
	Start time.Time
	// Bundle holds the files of a settings bundle: the path inside the bundle folder (with
	// slashes) and the file text. A non-nil map (also an empty one) makes the kit create the
	// bundle folder and set bundle.path in the config; Config must not set it. Use
	// Kit.WriteBundle to change the files later.
	//
	// @created-by T031
	Bundle map[string]string
	// SeedSQL is the path of a SQL dump. The kit loads it into the new database of the data
	// folder before the first start, so the core migrates an old database. The dump has a
	// PRAGMA user_version. A restart does not load it again.
	//
	// @created-by T042
	SeedSQL string
}

// SeedCard is one card that Kit.SeedCards stores. An empty field gets a default.
//
// @created-by T017
type SeedCard struct {
	// Project is the project slug (empty = no project).
	Project string
	// Type is the card type (default "note").
	Type string
	// Title is the card title.
	Title string
	// Summary is the card text.
	Summary string
	// Keywords is the keyword text.
	Keywords string
	// Importance is 1..3 (default 2).
	Importance int
	// OccurredAt is the time of the event (default: the time of the fake clock).
	OccurredAt time.Time
	// Entities maps an entity kind (tech, person, topic, org, file) to the names that the card links to.
	//
	// @created-by T026
	Entities map[string][]string
	// SegmentText is the text of the segment of the card. A non-empty text gives the card one
	// segment, so the card works as the evidence of a module event.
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

// CardUpdate is the change that Kit.UpdateCard applies to a seeded card. An empty field is left as
// it is.
//
// @created-by T057
type CardUpdate struct {
	// Summary is the new card text.
	Summary string
	// SegmentText is the new text of the segment of the card.
	SegmentText string
}

// Note is one manual record for Kit.RecordNote (the body of POST /notes).
//
// @created-by T017
type Note struct {
	// Text is the text of the note.
	Text string
	// Type is the card type (default "note").
	Type string
	// Reason is the reason of a decision.
	Reason string
	// Project is the project slug.
	Project string
	// Tags are the tags of the note.
	Tags []string
}

// CLIResult is the result of one CLI call.
//
// @created-by T017
type CLIResult struct {
	// Code is the exit code.
	Code int
	// Stdout is the text that the command wrote to the standard output.
	Stdout string
	// Stderr is the text that the command wrote to the error output.
	Stderr string
}

// Clock is the fake clock of the daemon. It moves only when the test calls Advance or Set.
//
// @created-by T017
type Clock struct{ c *app.EmbeddedClock }

// Now returns the time of the clock.
func (c *Clock) Now() time.Time { return c.c.Now() }

// Advance moves the clock forward by d.
func (c *Clock) Advance(d time.Duration) { c.c.Advance(d) }

// Set moves the clock to t.
func (c *Clock) Set(t time.Time) { c.c.Set(t) }

// Kit is a running daemon with the helpers of a test.
//
// @created-by T017
type Kit struct {
	t          testing.TB
	opts       Options
	configPath string
	dataDir    string
	// bundleDir is the bundle folder; empty when Options.Bundle is nil.
	bundleDir string
	clock     *Clock
	events    chan apiproto.Event

	mu  sync.Mutex
	emb *app.Embedded
	// stopped is the last daemon after Stop. CallTool and ToolNames still use its config and clock,
	// so a test can call a tool on a machine where the daemon is off.
	stopped *app.Embedded
	// env is the environment of the CLI calls. It stays after Stop.
	env       func(string) string
	modules   []ext.Module
	stopEvent context.CancelFunc
}

// Start starts the real daemon of the modules in o and returns when it is ready. The port is
// a free loopback port, the data folder is a short temp folder, and the Claude command is a
// missing command. Cleanup stops the daemon and removes the folder.
//
// @created-by T017
// @spec FR-019b
func Start(t testing.TB, o Options) *Kit {
	t.Helper()
	k, err := TryStart(t, o)
	if err != nil {
		t.Fatalf("exttest: %v", err)
	}
	return k
}

// TryStart is Start, but it returns the start error instead of failing the test. Use it to
// check that a module stops the start. The error text is the text of the daemon start error.
// After an error the kit is nil and the temp folder is removed at cleanup.
//
// @created-by T019
// @spec FR-019b
func TryStart(t testing.TB, o Options) (*Kit, error) {
	t.Helper()
	root, err := os.MkdirTemp("", "kb")
	if err != nil {
		t.Fatalf("exttest: temp folder: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(root) })
	if err := os.MkdirAll(filepath.Join(root, "config"), 0o700); err != nil {
		t.Fatalf("exttest: config folder: %v", err)
	}
	k := &Kit{
		t: t, opts: o, modules: o.Modules, events: make(chan apiproto.Event, eventBuffer),
		configPath: filepath.Join(root, "config", "config.toml"), dataDir: filepath.Join(root, "data"),
	}
	start := o.Start
	if start.IsZero() {
		start = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	}
	k.clock = &Clock{c: app.NewEmbeddedClock(start)}
	if o.Bundle != nil {
		k.bundleDir = filepath.Join(root, "bundle")
		if err := os.MkdirAll(k.bundleDir, 0o700); err != nil {
			t.Fatalf("exttest: bundle folder: %v", err)
		}
		if err := writeBundleFiles(k.bundleDir, o.Bundle); err != nil {
			t.Fatalf("exttest: %v", err)
		}
	}
	if o.SeedSQL != "" {
		if err := app.SeedEmbeddedDatabase(t.Context(), k.dataDir, o.SeedSQL); err != nil {
			t.Fatalf("exttest: %v", err)
		}
	}
	// Cleanups run last in, first out: the daemon stops before the folder is removed.
	t.Cleanup(k.stop)
	if err := k.startDaemon(t.Context()); err != nil {
		return nil, err
	}
	return k, nil
}

// startDaemon writes the config, starts the daemon and opens the event stream.
func (k *Kit) startDaemon(ctx context.Context) error {
	port, err := freePort(ctx)
	if err != nil {
		return err
	}
	text := fmt.Sprintf("api_port = %d\nshutdown_timeout = \"5s\"\n\n%s\n", port, k.opts.Config)
	if k.bundleDir != "" {
		// A table at the end, so it cannot swallow top-level keys of Options.Config.
		text += "\n[bundle]\npath = '" + k.bundleDir + "'\n"
	}
	if err := os.WriteFile(k.configPath, []byte(text), 0o600); err != nil {
		return fmt.Errorf("write config: %w", err)
	}
	emb, err := app.StartEmbedded(context.WithoutCancel(ctx), app.EmbeddedOptions{
		ConfigPath: k.configPath, DataDir: k.dataDir, Modules: k.modules, Clock: k.clock.c,
	})
	if err != nil {
		return err
	}
	k.mu.Lock()
	k.emb = emb
	k.env = emb.Env()
	k.mu.Unlock()
	return k.openEvents(ctx)
}

// freePort returns a loopback port that is free now. The daemon listens on it next.
func freePort(ctx context.Context) (int, error) {
	ln, err := (&net.ListenConfig{}).Listen(ctx, "tcp", "127.0.0.1:0")
	if err != nil {
		return 0, fmt.Errorf("find a free port: %w", err)
	}
	defer func() { _ = ln.Close() }()
	addr, ok := ln.Addr().(*net.TCPAddr)
	if !ok {
		return 0, fmt.Errorf("listener address is %T", ln.Addr())
	}
	return addr.Port, nil
}

// openEvents opens the event stream of the running daemon and forwards it to k.events.
func (k *Kit) openEvents(ctx context.Context) error {
	client, err := k.client()
	if err != nil {
		return err
	}
	sctx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	stream, err := client.Events(sctx)
	if err != nil {
		cancel()
		return fmt.Errorf("open event stream: %w", err)
	}
	k.mu.Lock()
	k.stopEvent = cancel
	k.mu.Unlock()
	go func() {
		for ev := range stream.C() {
			select {
			case k.events <- ev:
			case <-sctx.Done():
				return
			}
		}
	}()
	return nil
}

// client builds an API client for the running daemon.
func (k *Kit) client() (*apiclient.Client, error) {
	k.mu.Lock()
	emb := k.emb
	k.mu.Unlock()
	if emb == nil {
		return nil, errors.New("daemon is not running")
	}
	ep, err := apiclient.Discover(apiclient.DiscoverOptions{ConfigPath: k.configPath, DataDir: k.dataDir, Getenv: emb.Env()})
	if err != nil {
		return nil, fmt.Errorf("find the daemon API: %w", err)
	}
	return apiclient.New(ep), nil
}

// stop ends the event stream and the daemon.
func (k *Kit) stop() {
	k.mu.Lock()
	emb, cancel := k.emb, k.stopEvent
	k.emb, k.stopEvent = nil, nil
	if emb != nil {
		k.stopped = emb
	}
	k.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if emb != nil {
		emb.Stop()
	}
}

// running returns the running daemon or fails the test.
func (k *Kit) running() *app.Embedded {
	k.t.Helper()
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.emb == nil {
		k.t.Fatalf("exttest: daemon is not running")
	}
	return k.emb
}

// toolHost returns the daemon that the tool calls use: the running daemon, or the last daemon
// after Stop. The MCP server of a call opens the database read-only and finds no daemon after
// the stop, so a tool that needs the daemon answers with the no-daemon text, as on a machine
// where the daemon is off.
func (k *Kit) toolHost() *app.Embedded {
	k.t.Helper()
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.emb != nil {
		return k.emb
	}
	if k.stopped == nil {
		k.t.Fatalf("exttest: daemon is not running")
	}
	return k.stopped
}

// CLI runs the memortex command line in this process, against the config and the data folder
// of the kit, with the modules of the kit. It also works after Stop: a command then finds no
// daemon, as on a machine where the daemon is off.
//
// @created-by T017
// @modified-by T022
func (k *Kit) CLI(args ...string) CLIResult {
	k.t.Helper()
	k.mu.Lock()
	modules, env := k.modules, k.env
	k.mu.Unlock()
	var stdout, stderr bytes.Buffer
	full := append([]string{"--config", k.configPath, "--data-dir", k.dataDir}, args...)
	code := app.MainWith(full, &stdout, &stderr, env, modules)
	return CLIResult{Code: code, Stdout: stdout.String(), Stderr: stderr.String()}
}

// API returns a client of the local API of the daemon.
//
// @created-by T017
func (k *Kit) API() *apiclient.Client {
	k.t.Helper()
	c, err := k.client()
	if err != nil {
		k.t.Fatalf("exttest: %v", err)
	}
	return c
}

// URL returns the base URL of the local API of the daemon, for example http://127.0.0.1:48001.
// It holds no token. Use it to send a raw request that the API client cannot build, such as a
// call without the token.
//
// @created-by T021
func (k *Kit) URL() string {
	k.t.Helper()
	k.mu.Lock()
	emb := k.emb
	k.mu.Unlock()
	if emb == nil {
		k.t.Fatalf("exttest: daemon is not running")
	}
	ep, err := apiclient.Discover(apiclient.DiscoverOptions{ConfigPath: k.configPath, DataDir: k.dataDir, Getenv: emb.Env()})
	if err != nil {
		k.t.Fatalf("exttest: find the daemon API: %v", err)
	}
	return "http://" + ep.Addr
}

// Events returns the channel of the daemon events. The channel is the same after Restart. It
// has a buffer; the kit blocks the stream when the test does not read.
//
// @created-by T017
func (k *Kit) Events() <-chan apiproto.Event { return k.events }

// Clock returns the fake clock of the daemon. The clock is the same after Restart.
//
// @created-by T017
func (k *Kit) Clock() *Clock { return k.clock }

// Query runs a read query on the store of the daemon and returns the rows. A text value is a
// string. Use it to check the tables of a module.
//
// @created-by T017
func (k *Kit) Query(query string, args ...any) [][]any {
	k.t.Helper()
	rows, err := k.running().Query(k.t.Context(), query, args...)
	if err != nil {
		k.t.Fatalf("exttest: query: %v", err)
	}
	return rows
}

// SeedCards stores the cards through the store of the daemon and returns their ids.
//
// @created-by T017
func (k *Kit) SeedCards(cards ...SeedCard) []int64 {
	k.t.Helper()
	in := make([]app.EmbeddedCard, 0, len(cards))
	for _, c := range cards {
		in = append(in, app.EmbeddedCard(c))
	}
	ids, err := k.running().SeedCards(k.t.Context(), in)
	if err != nil {
		k.t.Fatalf("exttest: seed cards: %v", err)
	}
	return ids
}

// UpdateCard changes a seeded card in place, as the card writer does when a collected file
// changes: the card keeps its id and gets a new update time, and its segment gets the new text.
// A module that follows the update time of cards (a router) then reads the card again. The
// update time is the real time, so a test that needs a later time than the seed waits a few
// milliseconds first.
//
// @created-by T057
func (k *Kit) UpdateCard(id int64, u CardUpdate) {
	k.t.Helper()
	if err := k.running().UpdateSeedCard(k.t.Context(), id, app.EmbeddedCardUpdate(u)); err != nil {
		k.t.Fatalf("exttest: update card: %v", err)
	}
}

// RecordNote stores a note through POST /notes and returns the card id.
//
// @created-by T017
func (k *Kit) RecordNote(n Note) int64 {
	k.t.Helper()
	ans, err := k.API().RecordNote(k.t.Context(), apiproto.NoteRequest{
		Text: n.Text, Type: n.Type, Reason: n.Reason, Project: n.Project, Tags: n.Tags,
	})
	if err != nil {
		k.t.Fatalf("exttest: record note: %v", err)
	}
	return ans.CardID
}

// ToolAnswer is the answer of one tool call: the text and the failure flag of the MCP result.
//
// @created-by T020
type ToolAnswer struct {
	// Text is the text content of the answer.
	Text string
	// IsError is true when the tool reported a failure.
	IsError bool
}

// CallOption changes the MCP server of CallTool and ToolNames. Make one with WithProfile or
// WithModules. It is a struct so that no internal type is in the exported signature (FR-019).
//
// @created-by T020
// @modified-by T034
type CallOption struct {
	apply func(*app.EmbeddedToolOptions)
}

// WithProfile selects the client profile of the call by its name in [mcp.profiles.<name>] of
// the config, like `memortex mcp --profile <name>`. Without it the default profile applies.
//
// @created-by T020
func WithProfile(name string) CallOption {
	return CallOption{apply: func(o *app.EmbeddedToolOptions) { o.Profile = name }}
}

// WithModules replaces the modules of the MCP server. The daemon keeps its modules. Use it to
// model an mcp process that is newer than the daemon: a tool of a module whose migration track
// is behind the database answers with the fixed error to start the daemon first.
//
// @created-by T020
func WithModules(modules ...ext.Module) CallOption {
	return CallOption{apply: func(o *app.EmbeddedToolOptions) {
		if o.Modules = modules; o.Modules == nil {
			o.Modules = []ext.Module{}
		}
	}}
}

func toolOptions(opts []CallOption) app.EmbeddedToolOptions {
	var o app.EmbeddedToolOptions
	for _, f := range opts {
		f.apply(&o)
	}
	return o
}

// CallTool calls one tool through the real MCP server, which runs in this process over an
// in-memory transport. The server opens the database read-only, as `memortex mcp` does. A
// tool that writes reaches the daemon through its module route. args is the tool arguments
// (a map or a struct). A protocol failure fails the test; a failed tool call gives IsError.
//
// After Stop the call still works: a tool that only reads gives its answer from the database, and
// a tool that writes gives the no-daemon error.
//
// @created-by T020
// @modified-by T056
// @spec FR-006
func (k *Kit) CallTool(name string, args any, opts ...CallOption) ToolAnswer {
	k.t.Helper()
	emb := k.toolHost()
	k.mu.Lock()
	modules := k.modules
	k.mu.Unlock()
	ans, err := emb.CallTool(k.t.Context(), modules, toolOptions(opts), name, args)
	if err != nil {
		k.t.Fatalf("exttest: call tool %s: %v", name, err)
	}
	return ToolAnswer{Text: ans.Text, IsError: ans.IsError}
}

// ToolNames returns the names of the tools in the tool list of the MCP server, core tools and
// module tools together.
//
// @created-by T020
// @modified-by T056
func (k *Kit) ToolNames(opts ...CallOption) []string {
	k.t.Helper()
	emb := k.toolHost()
	k.mu.Lock()
	modules := k.modules
	k.mu.Unlock()
	names, err := emb.ToolNames(k.t.Context(), modules, toolOptions(opts))
	if err != nil {
		k.t.Fatalf("exttest: list tools: %v", err)
	}
	return names
}

// Stop stops the daemon. The database and the config stay, so a CLI command that reads the
// database still works and a command that needs the daemon finds none. Restart starts the
// daemon again. Stop on a stopped daemon does nothing.
//
// @created-by T022
func (k *Kit) Stop() { k.stop() }

// ExecOffline runs one write statement on the database file of the kit and returns the number
// of rows that it changed. The daemon must be stopped (Stop), because a second writer would race
// with it: the call fails the test when the daemon runs. Use it to damage data on purpose, for
// example to clear the cache columns of a table, and then call Restart.
//
// @created-by T055
func (k *Kit) ExecOffline(query string, args ...any) int64 {
	k.t.Helper()
	k.mu.Lock()
	running := k.emb != nil
	k.mu.Unlock()
	if running {
		k.t.Fatalf("exttest: ExecOffline needs a stopped daemon; call Stop first")
	}
	n, err := app.ExecEmbeddedDatabase(k.t.Context(), k.dataDir, query, args...)
	if err != nil {
		k.t.Fatalf("exttest: %v", err)
	}
	return n
}

// RemoveStore deletes the database files of the kit (the store and its journal files). The
// daemon must be stopped (Stop). Use it to test a command on a machine that has no database yet.
// A CLI call after it finds no store.
//
// @created-by T056
func (k *Kit) RemoveStore() {
	k.t.Helper()
	k.mu.Lock()
	running := k.emb != nil
	k.mu.Unlock()
	if running {
		k.t.Fatalf("exttest: RemoveStore needs a stopped daemon; call Stop first")
	}
	path := config.StorePath(k.dataDir)
	for _, name := range []string{path, path + "-wal", path + "-shm", path + "-journal"} {
		if err := os.Remove(name); err != nil && !errors.Is(err, os.ErrNotExist) {
			k.t.Fatalf("exttest: remove %s: %v", filepath.Base(name), err)
		}
	}
}

// Restart stops the daemon and starts it again on the same data folder with the given modules.
// With no module, the daemon restarts with the core only. The clock and the event channel stay.
//
// @created-by T017
func (k *Kit) Restart(modules ...ext.Module) {
	k.t.Helper()
	k.stop()
	k.mu.Lock()
	k.modules = modules
	k.mu.Unlock()
	if err := k.startDaemon(k.t.Context()); err != nil {
		k.t.Fatalf("exttest: restart: %v", err)
	}
}

// NewHost returns the ext.Daemon of the first module, on a new migrated database with the
// module tracks applied. It has no daemon loop, no runner and no API. The database lives in a
// short temp folder; cleanup closes it.
//
// @created-by T017
// @spec FR-026b
func NewHost(t testing.TB, modules ...ext.Module) ext.Daemon {
	t.Helper()
	return newHost(t, "", modules)
}

// NewHostFromSQL is NewHost on a database that the kit first fills from the SQL dump at
// sqlPath. The core migrates the dump, then the module tracks apply or adopt.
//
// @created-by T042
func NewHostFromSQL(t testing.TB, sqlPath string, modules ...ext.Module) ext.Daemon {
	t.Helper()
	return newHost(t, sqlPath, modules)
}

// newHost is the body of NewHost and NewHostFromSQL.
func newHost(t testing.TB, sqlPath string, modules []ext.Module) ext.Daemon {
	t.Helper()
	root, err := os.MkdirTemp("", "kb")
	if err != nil {
		t.Fatalf("exttest: temp folder: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(root) })
	if sqlPath != "" {
		if err := app.SeedEmbeddedDatabase(t.Context(), filepath.Join(root, "data"), sqlPath); err != nil {
			t.Fatalf("exttest: %v", err)
		}
	}
	d, closeStore, err := app.NewEmbeddedHost(context.WithoutCancel(t.Context()), app.EmbeddedHostOptions{
		ConfigPath: filepath.Join(root, "config.toml"), DataDir: filepath.Join(root, "data"), Modules: modules,
	})
	if err != nil {
		t.Fatalf("exttest: host: %v", err)
	}
	t.Cleanup(func() { _ = closeStore() })
	return d
}

// jobWait is the longest wait of RunJob. The wait scales with MEMORTEX_PERF_SLACK.
const jobWait = 10 * time.Second

// RunJob starts one pass of the job of a module and waits for the pass to end. It fails the
// test when the job does not exist or the pass does not end in time. The pause policy of the
// job applies: a PauseSkip job does no work while the daemon is paused, but the pass still
// ends. It never moves the fake clock.
//
// @created-by T023
// @spec FR-026b
func (k *Kit) RunJob(module, job string) {
	k.t.Helper()
	if err := k.TryRunJob(module, job); err != nil {
		k.t.Fatalf("exttest: run job %s/%s: %v", module, job, err)
	}
}

// TryRunJob is RunJob that returns the error and does not fail the test. Use it to check that a
// job does not exist, for example the job of a module that is switched off.
//
// @created-by T030
// @spec FR-018
func (k *Kit) TryRunJob(module, job string) error {
	k.t.Helper()
	ctx, cancel := context.WithTimeout(k.t.Context(), perfslack.Scale(jobWait))
	defer cancel()
	return k.running().RunJob(ctx, module, job)
}

// Log returns the text of the daemon log file (JSON lines). Use it to check the fixed log lines
// of a module. It also works after Stop. It reads the current file only, not rotated ones.
//
// @created-by T023
func (k *Kit) Log() string {
	k.t.Helper()
	data, err := os.ReadFile(config.LogPath(k.dataDir))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return ""
		}
		k.t.Fatalf("exttest: read the log: %v", err)
	}
	return string(data)
}

// bundlePollInterval is the poll interval of the bundle section runners. WriteBundle moves the
// fake clock by it, so the poll sees the new files without a real wait.
const bundlePollInterval = 2 * time.Minute

// writeBundleFiles writes the files of a bundle map under dir. A path must stay inside dir.
func writeBundleFiles(dir string, files map[string]string) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return fmt.Errorf("open the bundle folder: %w", err)
	}
	defer func() { _ = root.Close() }()
	for name, text := range files {
		name = filepath.FromSlash(name)
		if parent := filepath.Dir(name); parent != "." {
			if err := root.MkdirAll(parent, 0o700); err != nil {
				return fmt.Errorf("make the folder of bundle file %q: %w", name, err)
			}
		}
		f, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
		if err != nil {
			return fmt.Errorf("write bundle file %q: %w", name, err)
		}
		_, werr := f.WriteString(text)
		if cerr := f.Close(); werr == nil {
			werr = cerr
		}
		if werr != nil {
			return fmt.Errorf("write bundle file %q: %w", name, werr)
		}
	}
	return nil
}

// RemoveBundle removes files or folders of the bundle (paths inside the bundle folder, with
// slashes) and moves the fake clock by the poll interval, like WriteBundle. A path that does not
// exist is ignored. A path must stay inside the bundle folder. It fails the test when the kit has
// no bundle (Options.Bundle is nil).
//
// @created-by T054
// @spec FR-019
func (k *Kit) RemoveBundle(paths ...string) {
	k.t.Helper()
	if k.bundleDir == "" {
		k.t.Fatalf("exttest: RemoveBundle needs Options.Bundle (a non-nil map)")
	}
	root, err := os.OpenRoot(k.bundleDir)
	if err != nil {
		k.t.Fatalf("exttest: open the bundle folder: %v", err)
	}
	defer func() { _ = root.Close() }()
	for _, p := range paths {
		if err := root.RemoveAll(filepath.FromSlash(p)); err != nil {
			k.t.Fatalf("exttest: remove bundle path %q: %v", p, err)
		}
	}
	k.clock.Advance(bundlePollInterval)
}

// WriteBundle writes the files (path inside the bundle folder, file text) and moves the fake
// clock by the poll interval, so the bundle runners of the daemon load the change. It does not
// wait for the load: the test waits for the effect with its own bounded wait. It fails the test
// when the kit has no bundle (Options.Bundle is nil).
//
// @created-by T031
// @spec FR-019
func (k *Kit) WriteBundle(files map[string]string) {
	k.t.Helper()
	if k.bundleDir == "" {
		k.t.Fatalf("exttest: WriteBundle needs Options.Bundle (a non-nil map)")
	}
	if err := writeBundleFiles(k.bundleDir, files); err != nil {
		k.t.Fatalf("exttest: %v", err)
	}
	k.clock.Advance(bundlePollInterval)
}
