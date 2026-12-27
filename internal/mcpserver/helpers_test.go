package mcpserver

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/internal/store/storetest"
)

// seedCounter makes item external ids unique across seedCards calls in one test.
var seedCounter atomic.Int64

// connectStore starts a server over in-memory transports on an already opened
// store and returns a client session.
//
// @created-by T013
func connectStore(t *testing.T, st *store.Store) *mcp.ClientSession {
	t.Helper()
	return connect(t, func(context.Context) (*store.Store, error) { return st, nil }, "brain.sqlite")
}

// connectWith starts a server with options over an already opened store and
// returns a client session.
//
// @created-by T017
func connectWith(t *testing.T, st *store.Store, opts ...Option) *mcp.ClientSession {
	t.Helper()
	ctx := t.Context()
	open := func(context.Context) (*store.Store, error) { return st, nil }
	srv := New(open, "brain.sqlite", "test", opts...)
	serverT, clientT := mcp.NewInMemoryTransports()
	go func() { _ = srv.Run(ctx, serverT) }()
	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "1"}, nil)
	cs, err := client.Connect(ctx, clientT, nil)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	return cs
}

// callTool calls a tool and returns the whole result.
//
// @created-by T013
func callTool(t *testing.T, cs *mcp.ClientSession, name string, args map[string]any) *mcp.CallToolResult {
	t.Helper()
	res, err := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("CallTool %s: %v", name, err)
	}
	return res
}

// resultText returns the text of the first content block of a result.
//
// @created-by T013
func resultText(t *testing.T, res *mcp.CallToolResult) string {
	t.Helper()
	if len(res.Content) == 0 {
		t.Fatalf("result has no content")
	}
	tc, ok := res.Content[0].(*mcp.TextContent)
	if !ok {
		t.Fatalf("first block is %T; want text", res.Content[0])
	}
	return tc.Text
}

// decodeStructured converts the structured content of a result into out.
//
// @created-by T013
func decodeStructured(t *testing.T, res *mcp.CallToolResult, out any) {
	t.Helper()
	if res.StructuredContent == nil {
		t.Fatalf("result has no structured content")
	}
	raw, err := json.Marshal(res.StructuredContent)
	if err != nil {
		t.Fatalf("marshal structured content: %v", err)
	}
	if err := json.Unmarshal(raw, out); err != nil {
		t.Fatalf("decode structured content: %v", err)
	}
}

// newStore opens a fresh ReadWrite store in a temp directory.
//
// The arch rules do not let mcpserver import internal/store/storetest, so the
// tests seed cards through the public store API.
//
// @created-by T013
func newStore(t testing.TB) *store.Store {
	t.Helper()
	s, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "brain.sqlite"), store.ReadWrite, storetest.WithInstance())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

// seedCards creates one item per card (and the projects named in slugs) and
// returns the cards as the store reads them back. slugs[i] is the project of cards[i].
//
// @created-by T013
func seedCards(t testing.TB, s *store.Store, cards []store.Card, slugs ...string) []store.Card {
	t.Helper()
	ctx := t.Context()
	sourceID, err := s.UpsertSource(ctx, store.Source{Kind: "manual", Name: "mcpserver-seed", Enabled: true})
	if err != nil {
		t.Fatalf("UpsertSource: %v", err)
	}
	out := make([]store.Card, 0, len(cards))
	for i, c := range cards {
		if i < len(slugs) && slugs[i] != "" {
			pid, err := s.UpsertProject(ctx, store.Project{Slug: slugs[i], Name: slugs[i]})
			if err != nil {
				t.Fatalf("UpsertProject: %v", err)
			}
			c.ProjectID = &pid
		}
		itemID, err := s.CreateItem(ctx, store.Item{
			SourceID: sourceID, ExternalID: fmt.Sprintf("seed-%s-%d", t.Name(), seedCounter.Add(1)), Kind: "note",
			ProjectID: c.ProjectID, OccurredAt: c.OccurredAt,
		})
		if err != nil {
			t.Fatalf("CreateItem: %v", err)
		}
		c.ItemID, c.Seq = itemID, 1
		id, err := s.CreateCard(ctx, c)
		if err != nil {
			t.Fatalf("CreateCard: %v", err)
		}
		got, err := s.GetCard(ctx, id)
		if err != nil {
			t.Fatalf("GetCard: %v", err)
		}
		out = append(out, got)
	}
	return out
}

// seedCardFrom creates a card on its own item in a named source and returns the
// card as the store reads it back. Unlike seedCards, the caller picks the
// source kind and name and the item fields, so a test can check the source line.
//
// @created-by T023
func seedCardFrom(t testing.TB, s *store.Store, src store.Source, item store.Item, c store.Card, slug string) store.Card {
	t.Helper()
	ctx := t.Context()
	sourceID, err := s.UpsertSource(ctx, src)
	if err != nil {
		t.Fatalf("UpsertSource: %v", err)
	}
	if slug != "" {
		pid, err := s.UpsertProject(ctx, store.Project{Slug: slug, Name: slug})
		if err != nil {
			t.Fatalf("UpsertProject: %v", err)
		}
		c.ProjectID, item.ProjectID = &pid, &pid
	}
	item.SourceID, item.OccurredAt = sourceID, c.OccurredAt
	itemID, err := s.CreateItem(ctx, item)
	if err != nil {
		t.Fatalf("CreateItem: %v", err)
	}
	c.ItemID, c.Seq = itemID, 1
	id, err := s.CreateCard(ctx, c)
	if err != nil {
		t.Fatalf("CreateCard: %v", err)
	}
	got, err := s.GetCard(ctx, id)
	if err != nil {
		t.Fatalf("GetCard: %v", err)
	}
	return got
}
