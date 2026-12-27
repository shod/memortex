package app

import (
	"bytes"
	"context"
	"flag"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/perfslack"
	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/internal/store/storetest"
)

// Benchmark and time check of the decisions, recent and card commands over a
// store with 10 000 cards (SC-003: each read command ends in under 1 second).
// The seed follows internal/search/perf_test.go (that file is a test file of
// another package, so the minimal seeding is repeated here).
//
// @created-by T023
// @spec SC-003

const (
	memoryBenchCards = 10_000
	memoryBenchLimit = time.Second // SC-003
	memoryBenchSlug  = "bench"
	memoryBenchCard  = "5000" // id of a card in the middle of the store

	// memoryBenchForceEnv makes the time check run in CI too.
	memoryBenchForceEnv = "MEMORTEX_PERF"
)

var memoryBenchWords = []string{
	"search", "index", "storage", "session", "daemon", "backup", "migration", "schema",
	"ranking", "filter", "project", "settings", "reader", "writer", "pool", "snapshot",
}

var memoryBenchTypes = []string{"note", "decision", "task", "error_fix", "howto", "idea"}

var (
	memoryBenchOnce sync.Once
	memoryBenchPath string
	memoryBenchErr  error
)

// memoryBenchPick joins n random words.
func memoryBenchPick(rng *rand.Rand, n int) string {
	parts := make([]string, n)
	for i := range parts {
		parts[i] = memoryBenchWords[rng.IntN(len(memoryBenchWords))]
	}
	return strings.Join(parts, " ")
}

// seedMemoryBench writes the template store file with memoryBenchCards cards of
// one project. About a third of the cards are decisions, and many are recent.
func seedMemoryBench(path string) error {
	ctx := context.Background()
	rw, err := store.Open(ctx, path, store.ReadWrite, storetest.WithInstance())
	if err != nil {
		return err
	}
	defer func() { _ = rw.Close() }()

	projectID, err := rw.UpsertProject(ctx, store.Project{Slug: memoryBenchSlug, Name: "Bench", LocalPath: memoryBenchSlug})
	if err != nil {
		return err
	}
	sourceID, err := rw.UpsertSource(ctx, store.Source{Kind: "manual", Name: "memory-bench", Enabled: true})
	if err != nil {
		return err
	}
	rng := rand.New(rand.NewPCG(1, 2))
	now := time.Now()
	for i := range memoryBenchCards {
		typ := memoryBenchTypes[rng.IntN(len(memoryBenchTypes))]
		if i%3 == 0 {
			typ = "decision"
		}
		occurred := now.Add(-time.Duration(rng.IntN(60*24)) * time.Hour)
		itemID, err := rw.CreateItem(ctx, store.Item{
			SourceID: sourceID, ExternalID: fmt.Sprintf("bench-%d", i), Kind: "note", OccurredAt: occurred,
		})
		if err != nil {
			return fmt.Errorf("create item %d: %w", i, err)
		}
		if _, err := rw.CreateCard(ctx, store.Card{
			ItemID: itemID, Seq: 1, ProjectID: &projectID, Type: typ,
			Title:      fmt.Sprintf("%s %d", memoryBenchPick(rng, 3), i),
			Summary:    memoryBenchPick(rng, 25),
			Keywords:   memoryBenchPick(rng, 5),
			Questions:  memoryBenchPick(rng, 8),
			AtomsJSON:  "[]",
			AtomsText:  memoryBenchPick(rng, 12),
			Importance: 1 + rng.IntN(3),
			Pinned:     rng.IntN(50) == 0,
			OccurredAt: occurred,
			Model:      "bench-model", PromptVersion: 1,
		}); err != nil {
			return fmt.Errorf("create card %d: %w", i, err)
		}
	}
	return nil
}

// memoryBenchConfig copies the seeded template into a fresh data folder of tb
// and returns the config for it. Seeding is slow, so it runs once per test binary.
func memoryBenchConfig(tb testing.TB) config.Config {
	tb.Helper()
	memoryBenchOnce.Do(func() {
		dir, err := os.MkdirTemp("", "brain-memory-bench-*")
		if err != nil {
			memoryBenchErr = err
			return
		}
		memoryBenchPath = filepath.Join(dir, "memortex.db")
		memoryBenchErr = seedMemoryBench(memoryBenchPath)
	})
	if memoryBenchErr != nil {
		tb.Fatalf("seed template: %v", memoryBenchErr)
	}
	data, err := os.ReadFile(memoryBenchPath)
	if err != nil {
		tb.Fatalf("read template: %v", err)
	}
	dataDir := tb.TempDir()
	if err := os.WriteFile(config.StorePath(dataDir), data, 0o600); err != nil {
		tb.Fatalf("copy template: %v", err)
	}
	return memoryCfg(dataDir)
}

// memoryBenchCommands lists the read commands with their arguments.
var memoryBenchCommands = []struct {
	name string
	args []string
}{
	{"decisions", []string{"--project", memoryBenchSlug}},
	{"recent", []string{"--days", "30", "--limit", "50"}},
	{"card", []string{memoryBenchCard}},
}

// TestMemoryCLIUnderOneSecond checks that each read command ends in under 1
// second on 10 000 cards (SC-003).
//
// @created-by T023
// @spec SC-003
func TestMemoryCLIUnderOneSecond(t *testing.T) {
	if testing.Short() {
		t.Skip("perf test skipped with -short")
	}
	if os.Getenv("CI") != "" && os.Getenv(memoryBenchForceEnv) != "1" {
		t.Skipf("perf test skipped in CI: shared runner timing is not stable; set %s=1 to run it", memoryBenchForceEnv)
	}
	cfg := memoryBenchConfig(t)
	for _, c := range memoryBenchCommands {
		t.Run(c.name, func(t *testing.T) {
			start := time.Now()
			code, stdout, stderr := runMemoryCLIBench(t, cfg, c.name, c.args...)
			elapsed := time.Since(start)
			t.Logf("%s: %v (budget %v)", c.name, elapsed, perfslack.Scale(memoryBenchLimit))
			if code != ExitOK {
				t.Fatalf("exit code = %d, want %d; stderr: %s", code, ExitOK, stderr)
			}
			if stdout == "" {
				t.Error("empty output")
			}
			if elapsed >= perfslack.Scale(memoryBenchLimit) {
				t.Errorf("%s took %v, want < %v", c.name, elapsed, perfslack.Scale(memoryBenchLimit))
			}
		})
	}
}

// BenchmarkMemoryCLI measures each read command on 10 000 cards. One run opens
// the store, answers and closes it, like one call of the command line.
//
// @created-by T023
// @spec SC-003
func BenchmarkMemoryCLI(b *testing.B) {
	cfg := memoryBenchConfig(b)
	for _, c := range memoryBenchCommands {
		b.Run(c.name, func(b *testing.B) {
			for b.Loop() {
				if code, _, stderr := runMemoryCLIBench(b, cfg, c.name, c.args...); code != ExitOK {
					b.Fatalf("exit code = %d; stderr: %s", code, stderr)
				}
			}
		})
	}
}

// runMemoryCLIBench runs one command with parsed flags, like runMemoryCLI, but
// accepts a testing.TB. The working folder is an empty folder, so the commands
// get no project from it.
func runMemoryCLIBench(tb testing.TB, cfg config.Config, name string, args ...string) (code int, stdout, stderr string) {
	tb.Helper()
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(&bytes.Buffer{})
	var run func(context.Context, cmdEnv, []string) int
	switch name {
	case "decisions":
		registerDecisionsFlags(fs)
		run = decisionsCommand
	case "recent":
		registerRecentFlags(fs)
		run = recentCommand
	case "card":
		registerCardFlags(fs)
		run = cardCommand
	default:
		tb.Fatalf("unknown command %q", name)
	}
	if err := fs.Parse(args); err != nil {
		tb.Fatalf("parse flags %v: %v", args, err)
	}
	var out, errOut bytes.Buffer
	env := cmdEnv{Stdout: &out, Stderr: &errOut, Getenv: func(string) string { return "" }, Config: cfg, Flags: fs}
	code = run(context.Background(), env, fs.Args())
	return code, out.String(), errOut.String()
}
