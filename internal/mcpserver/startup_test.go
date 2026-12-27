package mcpserver

import (
	"context"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/shod/memortex/internal/perfslack"
	"github.com/shod/memortex/internal/store"
)

// TestStartupFirstToolsListWithinOneSecond checks that the server answers the
// first tools/list within 1 s after it starts (SC-003). The clock starts before
// the server is built and stops when the answer arrives.
//
// @created-by T035
// @spec SC-003
func TestStartupFirstToolsListWithinOneSecond(t *testing.T) {
	ctx := t.Context()
	st := newStore(t)
	open := func(context.Context) (*store.Store, error) { return st, nil }

	start := time.Now()
	srv := New(open, "brain.sqlite", "test")
	serverT, clientT := mcp.NewInMemoryTransports()
	go func() { _ = srv.Run(ctx, serverT) }()
	client := mcp.NewClient(&mcp.Implementation{Name: "startup-client", Version: "1"}, nil)
	cs, err := client.Connect(ctx, clientT, nil)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	res, err := cs.ListTools(ctx, nil)
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}
	elapsed := time.Since(start)
	t.Logf("first tools/list answered in %v with %d tools", elapsed, len(res.Tools))
	if len(res.Tools) == 0 {
		t.Errorf("tools/list returned no tools")
	}
	if limit := perfslack.Scale(time.Second); elapsed > limit {
		t.Errorf("first tools/list took %v, want <= %v", elapsed, limit)
	}
}
