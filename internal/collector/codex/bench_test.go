package codex

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/shod/memortex/internal/collector/claudecode"
	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/internal/store/storetest"
)

// @created-by T038
// @spec SC-009

const (
	// benchLines is the number of lines in the parse benchmark.
	benchLines = 1000
	// benchSessions is the number of generated sessions in the first-sync benchmark.
	benchSessions = 1000
	// benchBaseInstructionsBytes is the size of the base_instructions field of a real session_meta line.
	benchBaseInstructionsBytes = 18 << 10
)

// realShapeEntries returns the lines of one turn as a real file has them: a
// full world_state snapshot, the dialog items, and a response_item duplicate
// of every message (the model view, always ignored).
func realShapeEntries(cwd string, turn int) []entry {
	user := fmt.Sprintf("Turn %d: please read the config loader and explain how the defaults are merged.", turn)
	answer := fmt.Sprintf("Turn %d: the loader reads the file first and then fills the missing keys from the defaults.", turn)
	return []entry{
		worldState(true),
		taskStarted(uuid(turn)),
		turnContext(cwd),
		responseMsg("user", "", user),
		userItem(user),
		commandItem(shell("Get-Content config.go"), cwdURI(cwd), 0, strings.Repeat("func load() error { return nil }\n", 10)),
		responseMsg("assistant", "commentary", "Reading the file."),
		agentItem("commentary", "Reading the file."),
		tokenCount(),
		responseMsg("assistant", "final_answer", answer),
		agentItem("final_answer", answer),
		taskComplete(uuid(turn), 4200, answer),
	}
}

// realShapeRollout builds a session of at least lines lines whose first line is
// a session_meta with an 18 KB base_instructions field.
func realShapeRollout(id, cwd string, lines int) *rollout {
	r := newRollout(fixtureStart)
	meta := sessionMeta(id, cwd, fixtureOrig, fixtureSource, fixtureVersion, []string{cwd})
	meta.payload["base_instructions"] = strings.Repeat("You are a coding agent. ", benchBaseInstructionsBytes/24+1)[:benchBaseInstructionsBytes]
	r.add(meta)
	for turn := 1; r.count() < lines; turn++ {
		r.add(realShapeEntries(cwd, turn)...)
	}
	r.lines = r.lines[:lines]
	return r
}

// BenchmarkParse1000Lines measures the line parser alone over 1 000 lines of the real shape.
func BenchmarkParse1000Lines(b *testing.B) {
	r := realShapeRollout(uuid(1), fixtureCwd, benchLines)
	total := 0
	for _, l := range r.lines {
		total += len(l) + 1
	}
	b.SetBytes(int64(total))
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		p := newParser(claudecode.ParserSeed{})
		var off int64
		for _, l := range r.lines {
			p.Parse(l, off)
			off += int64(len(l)) + 1
		}
	}
}

// benchFirstSyncEnv writes benchSessions generated sessions into a short temp
// home and returns a collector over a fresh store, ready for the first sync,
// and a cleanup function. The caller runs cleanup at the end of each iteration,
// so an earlier iteration does not raise the heap of a later one.
func benchFirstSyncEnv(b *testing.B) (c *claudecode.Collector, cleanup func()) {
	b.Helper()
	home, err := os.MkdirTemp("", "kb")
	if err != nil {
		b.Fatal(err)
	}
	root := filepath.Join(home, "sessions")
	days := []string{"2026/11/25", "2026/11/26", "2026/11/27"}
	for i := 1; i <= benchSessions; i++ {
		dir := filepath.Join(root, filepath.FromSlash(days[i%len(days)]))
		if err := os.MkdirAll(dir, 0o750); err != nil {
			b.Fatal(err)
		}
		id := uuid(i)
		data := realShapeRollout(id, fixtureCwd, 60).all()
		if err := os.WriteFile(filepath.Join(dir, "rollout-2026-11-27T09-00-00-"+id+".jsonl"), data, 0o600); err != nil {
			b.Fatal(err)
		}
	}
	ctx := b.Context()
	st, err := store.Open(ctx, filepath.Join(home, "brain.sqlite"), store.ReadWrite, storetest.WithInstance())
	if err != nil {
		b.Fatalf("open store: %v", err)
	}
	cleanup = func() {
		_ = st.Close()
		_ = os.RemoveAll(home)
	}
	for k, v := range map[string]string{"cc.min_user_turns": "1", "cc.min_chars": "1"} {
		if err := st.SetSetting(ctx, k, v); err != nil {
			b.Fatal(err)
		}
	}
	srcID, err := st.UpsertSource(ctx, store.Source{Kind: "codex", Name: "codex", Enabled: true})
	if err != nil {
		b.Fatal(err)
	}
	env := map[string]string{"CODEX_HOME": home, "USERPROFILE": home, "HOME": home}
	c, err = New(claudecode.Options{
		SourceID: srcID,
		Store:    st,
		Now:      func() time.Time { return fixtureStart.Add(24 * time.Hour) },
		Getenv:   func(k string) string { return env[k] },
	}, DefaultConfigJSON)
	if err != nil {
		b.Fatalf("New: %v", err)
	}
	return c, cleanup
}

// BenchmarkFirstSync1000Sessions measures the first full sync over 1 000
// generated sessions of 60 lines each. Besides the usual metrics it reports
// the heap growth during the sync: the peak heap in use (sampled every 5 ms)
// minus the heap in use before the sync starts, so the memory bound is visible.
func BenchmarkFirstSync1000Sessions(b *testing.B) {
	b.ReportAllocs()
	var growth uint64
	for i := 0; i < b.N; i++ {
		b.StopTimer()
		c, cleanup := benchFirstSyncEnv(b)
		runtime.GC()
		var base runtime.MemStats
		runtime.ReadMemStats(&base)
		var maxHeap atomic.Uint64
		stop := make(chan struct{})
		done := make(chan struct{})
		go func() {
			defer close(done)
			t := time.NewTicker(5 * time.Millisecond)
			defer t.Stop()
			var m runtime.MemStats
			for {
				select {
				case <-stop:
					return
				case <-t.C:
					runtime.ReadMemStats(&m)
					if m.HeapInuse > maxHeap.Load() {
						maxHeap.Store(m.HeapInuse)
					}
				}
			}
		}()
		b.StartTimer()
		res, err := c.Sync(b.Context(), claudecode.SyncFull)
		b.StopTimer()
		close(stop)
		<-done
		cleanup()
		if err != nil {
			b.Fatalf("Sync: %v", err)
		}
		if res.Partial || res.ItemsNew != benchSessions {
			b.Fatalf("first sync = %+v, want %d new items and no partial", res, benchSessions)
		}
		if h := maxHeap.Load(); h > base.HeapInuse && h-base.HeapInuse > growth {
			growth = h - base.HeapInuse
		}
	}
	b.ReportMetric(float64(growth)/(1<<20), "heap-growth-MB")
	b.ReportMetric(float64(growth)/benchSessions, "heap-growth-B/session")
}
