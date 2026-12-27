package mcpserver

import (
	"context"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/shod/memortex/internal/store"
)

// TestRunClosesStore checks that Run closes the cached store when the transport
// ends, so the database file is released.
//
// @created-by T033
func TestRunClosesStore(t *testing.T) {
	st := newStore(t)
	opens := 0
	open := func(context.Context) (*store.Store, error) { opens++; return st, nil }
	srv := New(open, "brain.sqlite", "test")

	ctx, stop := context.WithCancel(t.Context())
	serverT, clientT := mcp.NewInMemoryTransports()
	done := make(chan error, 1)
	go func() { done <- srv.Run(ctx, serverT) }()
	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "1"}, nil)
	cs, err := client.Connect(ctx, clientT, nil)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	if isErr, text := callText(t, cs, "about_me", nil); isErr {
		t.Fatalf("about_me failed: %s", text)
	}
	if opens != 1 {
		t.Fatalf("opens = %d; want 1", opens)
	}
	if _, err := st.Version(t.Context()); err != nil {
		t.Fatalf("store must be open while Run serves: %v", err)
	}

	_ = cs.Close()
	stop()
	if err := <-done; err != nil {
		t.Logf("Run ended with: %v", err) // a closed connection or a canceled context is expected here
	}

	if _, err := st.Version(t.Context()); err == nil {
		t.Fatal("store still usable after Run returned; want it closed")
	}
}

// TestRunWithoutOpenDoesNotClose checks that Run returns cleanly when no tool
// call ever opened the store.
//
// @created-by T033
func TestRunWithoutOpenDoesNotClose(t *testing.T) {
	open := func(context.Context) (*store.Store, error) {
		t.Error("opener called without a tool call")
		return nil, context.Canceled
	}
	srv := New(open, "brain.sqlite", "test")
	ctx, stop := context.WithCancel(t.Context())
	serverT, clientT := mcp.NewInMemoryTransports()
	done := make(chan error, 1)
	go func() { done <- srv.Run(ctx, serverT) }()
	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "1"}, nil)
	cs, err := client.Connect(ctx, clientT, nil)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	_ = cs.Close()
	stop()
	if err := <-done; err != nil {
		t.Logf("Run ended with: %v", err) // a closed connection or a canceled context is expected here
	}
}
