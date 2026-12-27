package api

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/shod/memortex/pkg/apiproto"
)

const hubWait = 2 * time.Second

func hubEvent(name string) apiproto.Event {
	return apiproto.Event{Name: name, Data: json.RawMessage(`{}`)}
}

// hubNext reads one frame or fails the test after hubWait.
func hubNext(t *testing.T, s *Sub) apiproto.Event {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), hubWait)
	defer cancel()
	ev, err := s.Next(ctx)
	if err != nil {
		t.Fatalf("Next: %v", err)
	}
	return ev
}

func hubSubscribe(t *testing.T, h *Hub) *Sub {
	t.Helper()
	s, err := h.Subscribe()
	if err != nil {
		t.Fatalf("Subscribe: %v", err)
	}
	if s == nil {
		t.Fatal("Subscribe returned a nil stream")
	}
	return s
}

func TestHubPublishNeverBlocks(t *testing.T) {
	h := NewHub()
	stuck := hubSubscribe(t, h) // never reads
	_ = stuck

	done := make(chan struct{})
	go func() {
		defer close(done)
		for range 10000 {
			h.Publish(hubEvent(apiproto.EventSyncStarted))
		}
	}()
	select {
	case <-done:
	case <-time.After(hubWait * 3):
		t.Fatal("Publish blocked on a subscriber that never reads")
	}
}

func TestHubIDsIncreaseByOneFromOne(t *testing.T) {
	h := NewHub()
	s := hubSubscribe(t, h)
	for range 5 {
		h.Publish(hubEvent(apiproto.EventSyncStarted))
	}
	for want := uint64(1); want <= 5; want++ {
		if got := hubNext(t, s).ID; got != want {
			t.Fatalf("id = %d, want %d", got, want)
		}
	}
}

func TestHubEverySubscriberGetsEveryEventInOrder(t *testing.T) {
	h := NewHub()
	subs := []*Sub{hubSubscribe(t, h), hubSubscribe(t, h), hubSubscribe(t, h)}
	names := []string{
		apiproto.EventSyncStarted,
		apiproto.EventSegmentQueued,
		apiproto.EventCardCreated,
		apiproto.EventSyncFinished,
	}
	for _, n := range names {
		h.Publish(hubEvent(n))
	}
	for i, s := range subs {
		for j, n := range names {
			ev := hubNext(t, s)
			if ev.Name != n || ev.ID != uint64(j+1) {
				t.Fatalf("sub %d frame %d = %s/%d, want %s/%d", i, j, ev.Name, ev.ID, n, j+1)
			}
		}
	}
}

func TestHubBufferHolds256Events(t *testing.T) {
	h := NewHub()
	s := hubSubscribe(t, h)
	for range StreamBuffer {
		h.Publish(hubEvent(apiproto.EventSyncStarted))
	}
	for want := uint64(1); want <= StreamBuffer; want++ {
		ev := hubNext(t, s)
		if ev.Name == apiproto.EventDropped {
			t.Fatalf("unexpected dropped frame before event %d", want)
		}
		if ev.ID != want {
			t.Fatalf("id = %d, want %d", ev.ID, want)
		}
	}
}

func TestHubFullBufferDropsAndReportsCount(t *testing.T) {
	const extra = 5
	h := NewHub()
	s := hubSubscribe(t, h)
	for range StreamBuffer + extra {
		h.Publish(hubEvent(apiproto.EventSyncStarted))
	}

	// Drain the buffered events. The stream may place the dropped frame
	// anywhere before the next event published after the loss.
	var buffered int
	for buffered < StreamBuffer {
		ev := hubNext(t, s)
		if ev.Name == apiproto.EventDropped {
			t.Fatalf("dropped frame while buffered events remain (%d read)", buffered)
		}
		buffered++
	}

	h.Publish(hubEvent(apiproto.EventCardCreated))
	first := hubNext(t, s)
	if first.Name != apiproto.EventDropped {
		t.Fatalf("frame after loss = %q, want %q", first.Name, apiproto.EventDropped)
	}
	var data struct {
		Count int `json:"count"`
	}
	if err := json.Unmarshal(first.Data, &data); err != nil {
		t.Fatalf("dropped data: %v", err)
	}
	if data.Count != extra {
		t.Fatalf("dropped count = %d, want %d", data.Count, extra)
	}
	if next := hubNext(t, s); next.Name != apiproto.EventCardCreated {
		t.Fatalf("frame after dropped = %q, want %q", next.Name, apiproto.EventCardCreated)
	}

	// The counter reset: the next event has no dropped frame before it.
	h.Publish(hubEvent(apiproto.EventSyncFinished))
	if again := hubNext(t, s); again.Name != apiproto.EventSyncFinished {
		t.Fatalf("frame = %q, want %q (counter must reset)", again.Name, apiproto.EventSyncFinished)
	}
}

func TestHubSeventeenthSubscribeFails(t *testing.T) {
	h := NewHub()
	for range MaxStreams {
		hubSubscribe(t, h)
	}
	_, err := h.Subscribe()
	if !errors.Is(err, ErrTooManyStreams) {
		t.Fatalf("Subscribe #%d error = %v, want ErrTooManyStreams", MaxStreams+1, err)
	}
}

func TestHubUnsubscribeFreesSlot(t *testing.T) {
	h := NewHub()
	subs := make([]*Sub, 0, MaxStreams)
	for range MaxStreams {
		subs = append(subs, hubSubscribe(t, h))
	}
	h.Unsubscribe(subs[0])
	if _, err := h.Subscribe(); err != nil {
		t.Fatalf("Subscribe after Unsubscribe: %v", err)
	}
}
