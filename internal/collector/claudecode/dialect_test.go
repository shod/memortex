package claudecode

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// @created-by T003
// @spec FR-026

// claudeDialectOf returns the dialect a collector without Options.Dialect uses.
func claudeDialectOf(t *testing.T, mutate func(*Config)) (*collectorEnv, Dialect) {
	t.Helper()
	env := newEnv(t, mutate)
	d := env.c.dialect()
	if d == nil {
		t.Fatal("dialect() returned nil for a nil Options.Dialect")
	}
	return env, d
}

func TestClaudeDialectNameAndDepth(t *testing.T) {
	_, d := claudeDialectOf(t, nil)
	if got := d.Name(); got != "Claude Code" {
		t.Errorf("Name() = %q, want %q", got, "Claude Code")
	}
	if got := d.MaxDepth(); got != 1 {
		t.Errorf("MaxDepth() = %d, want 1", got)
	}
}

func TestClaudeDialectIsSessionFileMatchesIsSessionPath(t *testing.T) {
	env, d := claudeDialectOf(t, func(c *Config) { c.ExcludeProjectsGlob = []string{"skip-*"} })
	cases := [][]string{
		{"proj", "a.jsonl"},
		{"proj", "A.JSONL"},
		{"proj", "a.txt"},
		{"proj", "a"},
		{"a.jsonl"},
		{"proj", "sub", "a.jsonl"},
		{"proj", "sub", "deeper", "a.jsonl"},
		{"skip-me", "a.jsonl"},
		{"skip-me", "sub", "a.jsonl"},
		{"keep-me", "a.jsonl"},
		{"..", "a.jsonl"},
	}
	for _, rel := range cases {
		path := filepath.Join(append([]string{env.root}, rel...)...)
		want := env.c.isSessionPath(path, []string{env.root})
		if got := d.IsSessionFile(rel, env.cfg); got != want {
			t.Errorf("IsSessionFile(%v) = %v, isSessionPath = %v", rel, got, want)
		}
	}
	// Anchor the expectations so the comparison cannot pass on two wrong answers.
	if !d.IsSessionFile([]string{"proj", "a.jsonl"}, env.cfg) {
		t.Error("<folder>/<file>.jsonl must be a session file")
	}
	if d.IsSessionFile([]string{"proj", "sub", "a.jsonl"}, env.cfg) {
		t.Error("a deeper file must not be a session file")
	}
	if d.IsSessionFile([]string{"skip-me", "a.jsonl"}, env.cfg) {
		t.Error("a folder matched by exclude_projects_glob must not give a session file")
	}
}

func TestClaudeDialectExternalIDMatchesExternalID(t *testing.T) {
	_, d := claudeDialectOf(t, nil)
	cases := []struct {
		events []Event
		path   string
	}{
		{[]Event{{SessionID: "s-1"}, {SessionID: "s-2"}}, filepath.Join("r", "p", "file.jsonl")},
		{[]Event{{}, {SessionID: "s-2"}}, filepath.Join("r", "p", "file.jsonl")},
		{[]Event{{}}, filepath.Join("r", "p", "file-name.jsonl")},
		{nil, filepath.Join("r", "p", "other.jsonl")},
	}
	for _, c := range cases {
		want := externalID(c.events, c.path)
		if got := d.ExternalID(c.events, c.path); got != want {
			t.Errorf("ExternalID(%v, %q) = %q, want %q", c.events, c.path, got, want)
		}
	}
	if got := d.ExternalID(nil, filepath.Join("r", "p", "other.jsonl")); got != "other" {
		t.Errorf("file-name fallback = %q, want %q", got, "other")
	}
}

func TestClaudeDialectRetentionMatchesRetentionProblem(t *testing.T) {
	_, d := claudeDialectOf(t, nil)
	root := filepath.Join(t.TempDir(), ".claude", "projects") // no settings.json next to it
	want := RetentionProblem(root)
	if want == "" {
		t.Fatal("RetentionProblem of a root without settings.json must report a problem")
	}
	if got := d.Retention(root); got != want {
		t.Errorf("Retention() = %q, want %q", got, want)
	}
	// A root that is not .claude/projects gets no check (T019: the rule moved here from the engine).
	if got := d.Retention(filepath.Join(t.TempDir(), "projects")); got != "" {
		t.Errorf("Retention() of a plain root = %q, want empty", got)
	}
}

// fixtureLines returns every line of the existing fixtures: the builders and the
// files in testdata/. Lines of one session stay in file order.
func fixtureLines(t *testing.T) [][][]byte {
	t.Helper()
	var sessions [][][]byte
	sessions = append(sessions,
		buildDialogShort().lines,
		buildDialogBugfix().lines,
		buildRunNight().lines,
		buildGarbage5().lines,
		buildGarbage25().lines,
		bytes.Split(buildPartial(), []byte("\n")),
	)
	before, after := buildResume()
	sessions = append(sessions, before.lines, after.lines)
	mixed := newSession("mix", fixtureCwd, fixtureStart())
	mixed.userText("hi").assistantText("yo").assistantThinking("hm").
		assistantToolUse("Bash", map[string]any{"command": "ls"}).
		userToolResult("toolu_1", "boom", true).
		metaLine("meta").sidechainLine("side").slashCommand("/x").compactSummary("sum").
		systemLine("sys").snapshotLine().rawLine("not json {").rawLine(`{"type":"mystery"}`)
	sessions = append(sessions, mixed.lines)

	files, err := filepath.Glob(filepath.Join("testdata", "*.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		sessions = append(sessions, bytes.Split(data, []byte("\n")))
	}
	return sessions
}

func TestClaudeDialectParserMatchesParseLine(t *testing.T) {
	_, d := claudeDialectOf(t, nil)
	total, ok := 0, 0
	for si, lines := range fixtureLines(t) {
		parser := d.NewParser(ParserSeed{})
		var off int64
		for li, line := range lines {
			wantEv, wantKind := parseLine(line)
			events, kind := parser.Parse(line, off)
			off += int64(len(line)) + 1
			total++
			if kind != wantKind {
				t.Fatalf("session %d line %d: kind = %v, parseLine = %v", si, li, kind, wantKind)
			}
			if wantKind != LineOK {
				if len(events) != 0 {
					t.Fatalf("session %d line %d: %d events for a line of kind %v", si, li, len(events), kind)
				}
				continue
			}
			ok++
			if len(events) != 1 || !reflect.DeepEqual(events[0], wantEv) {
				t.Fatalf("session %d line %d: events = %+v, want [%+v]", si, li, events, wantEv)
			}
		}
	}
	if total < 50 || ok < 20 {
		t.Fatalf("fixtures too small to prove the seam: %d lines, %d ok", total, ok)
	}
}

// fakeDialect is a test dialect: depth 3, one event per line, any *.jsonl file.
type fakeDialect struct{}

func (fakeDialect) Name() string                          { return "Fake" }
func (fakeDialect) NewParser(ParserSeed) LineParser       { return fakeParser{} }
func (fakeDialect) MaxDepth() int                         { return 3 }
func (fakeDialect) Retention(string) string               { return "" }
func (fakeDialect) ExternalID(_ []Event, p string) string { return filepath.Base(p) }
func (fakeDialect) IsSessionFile(rel []string, _ Config) bool {
	return len(rel) == 4 && strings.HasSuffix(rel[3], ".jsonl")
}

type fakeParser struct{}

func (fakeParser) Parse(line []byte, _ int64) ([]Event, LineKind) {
	if len(bytes.TrimSpace(line)) == 0 {
		return nil, LineIgnored
	}
	return []Event{{Type: "user", Role: "user", Blocks: []Block{{Kind: "text", Text: string(line)}}}}, LineOK
}

func TestDiscoverUsesDialectDepth(t *testing.T) {
	env := newEnv(t, nil)
	deep := filepath.Join(env.root, "2026", "11", "27", "x.jsonl")
	tooShallow := filepath.Join(env.root, "2026", "y.jsonl")
	tooDeep := filepath.Join(env.root, "2026", "11", "27", "28", "z.jsonl")
	for _, p := range []string{deep, tooShallow, tooDeep} {
		if err := writeFile(p, []byte("line\n")); err != nil {
			t.Fatal(err)
		}
	}
	c, err := New(Options{
		SourceID: env.srcID,
		Config:   env.cfg,
		Store:    env.store,
		Now:      fixtureStart,
		Getenv:   func(string) string { return "" },
		Dialect:  fakeDialect{},
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	files, err := c.Discover(t.Context())
	if err != nil {
		t.Fatalf("Discover: %v", err)
	}
	if !slices.Contains(files, deep) {
		t.Errorf("Discover = %v, want it to contain %s", files, deep)
	}
	if slices.Contains(files, tooShallow) || slices.Contains(files, tooDeep) {
		t.Errorf("Discover = %v, must hold only files the dialect accepts", files)
	}
	if got := c.dialect().Name(); got != "Fake" {
		t.Errorf("dialect().Name() = %q, want Fake", got)
	}
}

// seedDialect is a fake stateful dialect (research R5). A line "set <cwd>" gives
// state and no event. A line "user <text>" and a line "tool <name>" give one
// event each, with the cwd of the state. A line "item <name>" gives a tool event
// with the sticky ItemStream flag. A line "two <text>" gives two events.
//
// @created-by T005
type seedDialect struct {
	fakeDialect
	mu    *sync.Mutex
	seeds *[]ParserSeed
}

func (d seedDialect) MaxDepth() int { return 1 }
func (seedDialect) IsSessionFile(rel []string, _ Config) bool {
	return len(rel) == 2 && strings.HasSuffix(rel[1], ".jsonl")
}

func (seedDialect) ExternalID(_ []Event, p string) string {
	return strings.TrimSuffix(filepath.Base(p), ".jsonl")
}

func (d seedDialect) NewParser(seed ParserSeed) LineParser {
	d.mu.Lock()
	*d.seeds = append(*d.seeds, seed)
	d.mu.Unlock()
	return &seedParser{cwd: seed.Cwd, session: seed.SessionID}
}

type seedParser struct {
	cwd, session string
	n            int
}

func (p *seedParser) event(role, typ string, b Block) Event {
	p.n++
	return Event{
		Type: typ, Role: role, UUID: fmt.Sprintf("e%d-%d", p.n, len(p.cwd)),
		SessionID: p.session, Cwd: p.cwd, Version: "9.9",
		Timestamp: fixtureStart().Add(time.Duration(p.n) * time.Minute),
		Blocks:    []Block{b},
	}
}

func (p *seedParser) Parse(line []byte, _ int64) ([]Event, LineKind) {
	verb, rest, _ := strings.Cut(strings.TrimSpace(string(line)), " ")
	text := Block{Kind: "text", Text: rest}
	tool := Block{Kind: "tool_use", ToolName: "Read", ToolInput: map[string]any{"file_path": "/x/" + rest}}
	switch verb {
	case "set":
		p.cwd = rest
		return nil, LineIgnored
	case "user":
		return []Event{p.event("user", "user", text)}, LineOK
	case "tool":
		return []Event{p.event("assistant", "assistant", tool)}, LineOK
	case "item":
		ev := p.event("assistant", "assistant", tool)
		ev.ItemStream = true
		return []Event{ev}, LineOK
	case "two":
		return []Event{p.event("user", "user", text), p.event("assistant", "assistant", text)}, LineOK
	}
	return nil, LineUnrecognized
}

// The engine gives the parser the stored cwd, version, external id and
// item_stream flag in a pass that starts at open_offset and in the idle
// re-read; item_stream is stored once and stays (research R3, R5).
//
// @created-by T005
// @spec FR-015a, FR-026
func TestParserSeedReachesOpenOffsetPassAndIdleReread(t *testing.T) {
	env := newEnv(t, nil)
	env.lowFilter()
	env.setting(settingRunToolCalls, "2")
	var (
		mu    sync.Mutex
		seeds []ParserSeed
	)
	c, err := New(Options{
		SourceID: env.srcID, Config: env.cfg, Store: env.store, Now: fixtureStart,
		LLMWorkDir: filepath.Join(t.TempDir(), "llm-workdir"),
		Getenv:     func(string) string { return "" },
		Dialect:    seedDialect{mu: &mu, seeds: &seeds},
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	env.c = c
	path := env.put(demoFolder, "sess-seed.jsonl", []byte("set /work/proj\nuser hello\nitem a\n"))
	env.syncFull()
	item := env.item("sess-seed")
	var meta map[string]string
	if err := json.Unmarshal([]byte(item.MetaJSON), &meta); err != nil {
		t.Fatal(err)
	}
	if meta["cwd"] != "/work/proj" || meta[metaItemStream] != "true" {
		t.Fatalf("meta = %v, want cwd and item_stream=true", meta)
	}
	f := env.file(path)
	if f.OpenOffset == 0 || f.OpenOffset >= f.ByteOffset {
		t.Fatalf("open_offset = %d, byte_offset = %d: the next pass must start inside the file", f.OpenOffset, f.ByteOffset)
	}

	// A pass that starts at open_offset: the set line is not read again.
	if err := os.WriteFile(path, []byte("set /work/proj\nuser hello\nitem a\ntool b\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	before := len(seeds)
	mu.Unlock()
	env.syncFull()
	mu.Lock()
	pass := slices.Clone(seeds[before:])
	mu.Unlock()
	if len(pass) == 0 {
		t.Fatal("the second pass created no parser")
	}
	want := ParserSeed{SessionID: "sess-seed", Cwd: "/work/proj", Version: "9.9", ItemStream: true}
	if got := pass[len(pass)-1]; got != want {
		t.Errorf("seed of the pass at open_offset = %+v, want %+v", got, want)
	}
	var meta2 map[string]string
	if err := json.Unmarshal([]byte(env.item("sess-seed").MetaJSON), &meta2); err != nil {
		t.Fatal(err)
	}
	if meta2[metaItemStream] != "true" {
		t.Errorf("item_stream = %q after a pass without the flag in new lines, want it sticky", meta2[metaItemStream])
	}

	// The idle re-read of a run segment.
	last := env.file(path).LastLineAt
	if last == nil {
		t.Fatal("source file has no last_line_at")
	}
	mu.Lock()
	before = len(seeds)
	mu.Unlock()
	env.setNow(last.Add(31 * time.Minute))
	env.syncFull()
	mu.Lock()
	idle := slices.Clone(seeds[before:])
	mu.Unlock()
	if len(idle) == 0 {
		t.Fatal("the idle close created no parser")
	}
	if got := idle[len(idle)-1]; got != want {
		t.Errorf("seed of the idle re-read = %+v, want %+v", got, want)
	}
}

// A line with two events counts once in the line counters, and both events keep
// the start offset of the line (research R5).
//
// @created-by T005
// @spec FR-022, FR-023
func TestReadWithManyEventsPerLine(t *testing.T) {
	var mu sync.Mutex
	var seeds []ParserSeed
	parser := seedDialect{mu: &mu, seeds: &seeds}.NewParser(ParserSeed{Cwd: "/w"})
	path := filepath.Join(t.TempDir(), "s.jsonl")
	if err := os.WriteFile(path, []byte("user a\ntwo b\nbad\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var res FileResult
	fr, err := readWith(t.Context(), parser, path, 0, 0, &res)
	if err != nil {
		t.Fatal(err)
	}
	if len(fr.events) != 3 || !slices.Equal(fr.starts, []int64{0, 7, 7}) {
		t.Errorf("events = %d, starts = %v, want 3 events and starts [0 7 7]", len(fr.events), fr.starts)
	}
	if res.LinesTotal != 3 || res.Unrecognized != 1 {
		t.Errorf("LinesTotal = %d, Unrecognized = %d, want 3 and 1", res.LinesTotal, res.Unrecognized)
	}
}

// namedDialect is fakeDialect with its own name and retention result.
//
// @created-by T007
type namedDialect struct {
	fakeDialect
	name      string
	retention string
}

func (d namedDialect) Name() string            { return d.name }
func (d namedDialect) Retention(string) string { return d.retention }

// dialectCollector builds a collector for env with the dialect and options mutated.
func dialectCollector(t *testing.T, env *collectorEnv, d Dialect, mutate func(*Options)) *Collector {
	t.Helper()
	opts := Options{
		SourceID: env.srcID,
		Config:   env.cfg,
		Store:    env.store,
		Now:      fixtureStart,
		Getenv:   func(string) string { return "" },
		Dialect:  d,
	}
	if mutate != nil {
		mutate(&opts)
	}
	c, err := New(opts)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return c
}

// @created-by T007
// @spec FR-004, FR-026
func TestFormatWarningUsesDialectName(t *testing.T) {
	env := newEnv(t, nil)
	run := SyncResult{LinesTotal: 100, ParseErrors: 50}

	c := dialectCollector(t, env, namedDialect{name: "Codex"}, nil)
	if err := c.checkFormat(t.Context(), run); err != nil {
		t.Fatalf("checkFormat: %v", err)
	}
	env.wantWarning("format", []string{"the Codex format may have changed: 50 of 100 lines"}, "Claude Code")

	// The Claude Code text stays byte-equal.
	env2 := newEnv(t, nil)
	if err := env2.c.checkFormat(t.Context(), run); err != nil {
		t.Fatalf("checkFormat: %v", err)
	}
	w, ok := env2.warning("format")
	if !ok {
		t.Fatal("no format warning")
	}
	want := "the Claude Code format may have changed: 50 of 100 lines in the last run were not readable (50 parse errors, 0 unrecognized)"
	if w.Message != want {
		t.Errorf("message = %q, want %q", w.Message, want)
	}
}

// @created-by T007
// @spec FR-004, FR-020
func TestNoRetentionWarningWhenDialectReturnsEmpty(t *testing.T) {
	home := t.TempDir()
	root := filepath.Join(home, ".claude", "projects")
	if err := os.MkdirAll(root, 0o750); err != nil {
		t.Fatal(err)
	}
	env := newEnv(t, func(c *Config) { c.Roots = []string{root} })
	// No settings.json: the Claude Code dialect would report a problem.
	c := dialectCollector(t, env, namedDialect{name: "Codex"}, nil)
	if err := c.checkRetention(t.Context()); err != nil {
		t.Fatalf("checkRetention: %v", err)
	}
	env.wantNoWarning("retention", "dialect without a retention check")

	// A dialect that reports a problem raises the warning with its name.
	c = dialectCollector(t, env, namedDialect{name: "Codex", retention: "too short"}, nil)
	if err := c.checkRetention(t.Context()); err != nil {
		t.Fatalf("checkRetention: %v", err)
	}
	env.wantWarning("retention", []string{"Codex may delete session files", root, "too short"})
}

// @created-by T007
// @spec FR-021
func TestQuietMissingRoots(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "no-such", "sessions")
	env := newEnv(t, func(c *Config) { c.Roots = []string{missing} })

	loud := dialectCollector(t, env, namedDialect{name: "Codex"}, nil)
	if err := loud.checkRoots(t.Context()); err != nil {
		t.Fatalf("checkRoots: %v", err)
	}
	env.wantWarning("root_missing", []string{missing})

	// Quiet roots clear the old warning and raise none.
	quiet := dialectCollector(t, env, namedDialect{name: "Codex"}, func(o *Options) { o.QuietMissingRoots = true })
	if err := quiet.checkRoots(t.Context()); err != nil {
		t.Fatalf("checkRoots: %v", err)
	}
	env.wantNoWarning("root_missing", "QuietMissingRoots")
	if err := quiet.checkRoots(t.Context()); err != nil {
		t.Fatalf("checkRoots: %v", err)
	}
	env.wantNoWarning("root_missing", "QuietMissingRoots, second run")
}
