package app

import (
	"context"
	"fmt"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/shod/memortex/internal/app/scheduler"
	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/internal/store/storetest"
	"github.com/shod/memortex/pkg/apiclient"
	"github.com/shod/memortex/pkg/apiproto"
)

// @created-by T060
// @spec FR-001, SC-006

const (
	// concurrencyCards is the number of cards the daemon writes (SC-006).
	concurrencyCards = 1000
	// concurrencyCalls is the total number of API calls of all clients (SC-006).
	concurrencyCalls = 1000
	// concurrencyClients is the number of clients that call the API at once.
	concurrencyClients = 4
	// concurrencyLimit stops the test if it hangs.
	concurrencyLimit = 60 * time.Second
)

// TestAPIConcurrentReadsAndWrites checks SC-006: the daemon writes 1000 cards
// through its read-write store while 4 clients make 1000 read calls through the
// API (which uses a read-only handle). No call and no write may fail, for
// example with a "database is locked" error.
//
// The writes use the store API of the daemon store (CreateItem and CreateCard,
// the same calls the carder makes for each card) in a goroutine, without the
// carder pipeline, so the test stays fast.
//
// @created-by T060
// @spec FR-001, SC-006
func TestAPIConcurrentReadsAndWrites(t *testing.T) {
	ctx, cancelAll := context.WithTimeout(context.Background(), concurrencyLimit)
	defer cancelAll()

	cfg := apiTestConfig(t, loopbackPort(t))
	if err := os.MkdirAll(cfg.DataDir, 0o700); err != nil {
		t.Fatalf("create data folder: %v", err)
	}

	// Seed one card and one source before the daemon starts, so every endpoint
	// has an answer from the first call.
	seed, err := store.Open(ctx, config.StorePath(cfg.DataDir), store.ReadWrite, storetest.WithInstance())
	if err != nil {
		t.Fatalf("open store to seed: %v", err)
	}
	seeded := storetest.SeedCards(t, seed, []store.Card{
		{Type: "note", Title: "Seed card", Summary: "concurrencyseed first card", Importance: 1},
	})
	srcID, err := seed.UpsertSource(ctx, store.Source{Kind: "github", Name: "concurrency-src", Enabled: true})
	if err != nil {
		t.Fatalf("upsert source: %v", err)
	}
	if err := seed.Close(); err != nil {
		t.Fatalf("close seed store: %v", err)
	}

	reg := scheduler.NewRegistry()
	gate := make(chan struct{})
	close(gate)
	reg.Register("github", func(store.Source) (scheduler.Job, error) { return &quietJob{gate: gate}, nil })
	d := startEventsDaemon(t, cfg, &runHooks{tick: 20 * time.Millisecond, registry: reg})

	ep, err := apiclient.Discover(apiclient.DiscoverOptions{ConfigPath: cfg.ConfigPath, DataDir: cfg.DataDir, Getenv: func(string) string { return "" }})
	if err != nil {
		t.Fatalf("Discover: %v", err)
	}
	c := apiclient.New(ep)

	var (
		lastCard     atomic.Int64 // newest written card ID, for /cards/{id}
		failedWrites atomic.Int64
		failedCalls  atomic.Int64
		madeCalls    atomic.Int64
		writesDone   atomic.Bool
		errMu        sync.Mutex
		firstErrs    []string
	)
	lastCard.Store(seeded[0].ID)
	note := func(msg string) {
		errMu.Lock()
		defer errMu.Unlock()
		if len(firstErrs) < 10 {
			firstErrs = append(firstErrs, msg)
		}
	}

	// The writer: the daemon store, one item and one card at a time.
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		defer writesDone.Store(true)
		for i := range concurrencyCards {
			itemID, err := d.st.CreateItem(ctx, store.Item{
				SourceID: srcID, ExternalID: fmt.Sprintf("conc-%d", i), Kind: "note",
				OccurredAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
			})
			if err != nil {
				failedWrites.Add(1)
				note(fmt.Sprintf("write %d CreateItem: %v", i, err))
				continue
			}
			id, err := d.st.CreateCard(ctx, store.Card{
				ItemID: itemID, Seq: 1, Type: "note", Importance: 1,
				Title:      fmt.Sprintf("Concurrency card %d", i),
				Summary:    "concurrencyseed written while the clients read",
				OccurredAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
			})
			if err != nil {
				failedWrites.Add(1)
				note(fmt.Sprintf("write %d CreateCard: %v", i, err))
				continue
			}
			lastCard.Store(id)
		}
	}()

	// The clients: share the call budget, each call picks an endpoint by its number.
	call := func(n int64) error {
		id := lastCard.Load()
		switch n % 9 {
		case 0:
			_, err := c.Status(ctx)
			return err
		case 1:
			_, err := c.Search(ctx, apiproto.SearchParams{Query: "concurrencyseed"})
			return err
		case 2:
			_, err := c.Cards(ctx, apiproto.CardParams{Limit: 20})
			return err
		case 3:
			_, err := c.Card(ctx, id)
			return err
		case 4:
			_, err := c.Graph(ctx, id)
			return err
		case 5:
			_, err := c.Sources(ctx)
			return err
		case 6:
			_, err := c.Queue(ctx)
			return err
		case 7:
			_, err := c.Costs(ctx)
			return err
		default:
			_, err := c.Settings(ctx)
			return err
		}
	}
	for range concurrencyClients {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				n := madeCalls.Add(1)
				if n > concurrencyCalls {
					return
				}
				if err := call(n); err != nil {
					failedCalls.Add(1)
					note(fmt.Sprintf("call %d (endpoint %d): %v", n, n%9, err))
				}
			}
		}()
	}

	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-ctx.Done():
		t.Fatalf("the test did not finish within %s (calls made %d, writes done %v)", concurrencyLimit, madeCalls.Load(), writesDone.Load())
	}

	if got := failedCalls.Load(); got != 0 {
		t.Errorf("failed API calls = %d, want 0; first errors: %v", got, firstErrs)
	}
	if got := failedWrites.Load(); got != 0 {
		t.Errorf("failed writes = %d, want 0; first errors: %v", got, firstErrs)
	}

	// Every card must be in the store: the seed plus the written ones.
	counts, err := d.st.Status(ctx)
	if err != nil {
		t.Fatalf("Status of the store: %v", err)
	}
	if want := concurrencyCards + 1; counts.CardsTotal != want {
		t.Errorf("cards in the store = %d, want %d", counts.CardsTotal, want)
	}
}
