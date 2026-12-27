package app

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/internal/store/storetest"
)

// TestMCPReadsWhileDaemonWrites runs a ReadWrite store that inserts 1 000 cards,
// one transaction per card, while an MCP client reads through the MCP server
// on a ReadOnly store with 1 000 mixed tool
// calls. No write and no call may fail, and the MCP side must write nothing.
//
// A failed call is a transport error or a result with isError set. get_card
// only asks for ids from the seed set, which exists before the first call, so
// "not found" is never expected and counts as a failure.
//
// @created-by T031
// @spec SC-005
func TestMCPReadsWhileDaemonWrites(t *testing.T) {
	const (
		seedCount = 20
		writes    = 1000
		calls     = 1000
	)
	ctx := t.Context()
	dir := t.TempDir()
	cfg := config.Config{DataDir: dir, ConfigPath: dir + "/config.toml"}

	rw, err := store.Open(ctx, config.StorePath(dir), store.ReadWrite, storetest.WithInstance())
	if err != nil {
		t.Fatalf("open ReadWrite store: %v", err)
	}
	t.Cleanup(func() { _ = rw.Close() })

	sourceID, err := rw.UpsertSource(ctx, store.Source{Kind: "manual", Name: "mcp-concurrency", Enabled: true})
	if err != nil {
		t.Fatalf("UpsertSource: %v", err)
	}
	itemID, err := rw.CreateItem(ctx, store.Item{
		SourceID: sourceID, ExternalID: "item-1", Kind: "note", OccurredAt: time.Now().UTC(),
	})
	if err != nil {
		t.Fatalf("CreateItem: %v", err)
	}
	insert := func(ctx context.Context, seq int) (int64, error) {
		return rw.CreateCard(ctx, store.Card{
			ItemID: itemID, Seq: seq, Namespace: "personal", Type: "note",
			Title:      fmt.Sprintf("Alpha title %d", seq),
			Summary:    "Alpha summary text",
			Keywords:   "alpha, beta",
			AtomsJSON:  "[]",
			Importance: 2,
			OccurredAt: time.Now().UTC(),
		})
	}
	seedIDs := make([]int64, 0, seedCount)
	for seq := 1; seq <= seedCount; seq++ {
		id, err := insert(ctx, seq)
		if err != nil {
			t.Fatalf("seed card %d: %v", seq, err)
		}
		seedIDs = append(seedIDs, id)
	}

	// The MCP server opens its own ReadOnly store on the first call and closes
	// it when Run returns (T033), so the temp dir can be removed on Windows.
	srv := newMCPServer(cfg)
	serverT, clientT := mcp.NewInMemoryTransports()
	srvDone := make(chan struct{})
	srvCtx, stopSrv := context.WithCancel(ctx)
	go func() {
		defer close(srvDone)
		_ = srv.Run(srvCtx, serverT)
	}()
	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "1"}, nil)
	cs, err := client.Connect(ctx, clientT, nil)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	// Close the session and stop the server (it closes its store) before the temp
	// dir is removed. Cleanups run last in, first out.
	t.Cleanup(func() {
		_ = cs.Close()
		stopSrv()
		<-srvDone
	})

	var (
		wg          sync.WaitGroup
		mu          sync.Mutex
		failures    []string
		writeErrs   int
		written     int
		callErrs    int
		started     = time.Now()
		writerStart = make(chan struct{})
	)
	record := func(counter *int, msg string) {
		mu.Lock()
		defer mu.Unlock()
		*counter++
		if len(failures) < 10 {
			failures = append(failures, msg)
		}
	}

	wg.Add(1)
	go func() {
		defer wg.Done()
		close(writerStart)
		for seq := seedCount + 1; seq <= seedCount+writes; seq++ {
			if _, err := insert(ctx, seq); err != nil {
				record(&writeErrs, fmt.Sprintf("write seq %d: %v", seq, err))
				return
			}
			mu.Lock()
			written++
			mu.Unlock()
		}
	}()

	<-writerStart
	for i := range calls {
		var (
			name string
			args map[string]any
		)
		switch i % 4 {
		case 0:
			name, args = "search", map[string]any{"query": "alpha", "limit": 10}
		case 1:
			name, args = "recent", map[string]any{"days": 30, "limit": 10}
		case 2:
			name, args = "get_card", map[string]any{"id": seedIDs[i%len(seedIDs)]}
		default:
			name = "about_me"
		}
		res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
		switch {
		case err != nil:
			record(&callErrs, fmt.Sprintf("call %d %s: transport error: %v", i, name, err))
		case res.IsError:
			text := ""
			if len(res.Content) > 0 {
				if tc, ok := res.Content[0].(*mcp.TextContent); ok {
					text = tc.Text
				}
			}
			record(&callErrs, fmt.Sprintf("call %d %s: isError: %s", i, name, text))
		}
	}
	wg.Wait()

	for _, f := range failures {
		t.Error(f)
	}
	if writeErrs != 0 || callErrs != 0 {
		t.Errorf("failed writes = %d, failed calls = %d; want 0 and 0", writeErrs, callErrs)
	}
	if written != writes {
		t.Errorf("writer inserted %d cards; want %d", written, writes)
	}

	// The MCP side wrote nothing: the table holds exactly the cards the writer inserted.
	all, err := rw.ListCards(ctx, store.CardFilter{})
	if err != nil {
		t.Fatalf("ListCards: %v", err)
	}
	if want := seedCount + written; len(all) != want {
		t.Errorf("card count = %d; want %d (seed %d + written %d)", len(all), want, seedCount, written)
	}
	t.Logf("%d writes and %d calls done in %s", written, calls, time.Since(started))
}
