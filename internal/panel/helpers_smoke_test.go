package panel

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/shod/memortex/pkg/apiproto"
)

// Smoke tests of the shared helpers, so they stay used and correct.
//
// @created-by T008

func TestFakeBackendScriptAndLog(t *testing.T) {
	var b Backend
	fb := newFakeBackend()
	b = fb
	boom := errors.New("boom")
	fb.OnQueue.Err = boom
	if _, err := b.Queue(context.Background()); !errors.Is(err, boom) {
		t.Fatalf("Queue error = %v, want boom", err)
	}
	_, _ = b.Search(context.Background(), apiproto.SearchParams{})
	if got := fb.Calls(); len(got) != 2 || got[0] != "Queue" || got[1] != "Search" {
		t.Fatalf("calls = %v", got)
	}
	if fb.Count("Search") != 1 || len(fb.Token) != 43 {
		t.Fatalf("count/token wrong: %d %d", fb.Count("Search"), len(fb.Token))
	}
}

func TestFakeBackendEventStream(t *testing.T) {
	fb := newFakeBackend()
	s, err := fb.Events(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	fb.Emit(apiproto.Event{ID: 1, Name: "tick"})
	if ev := <-s.C(); ev.ID != 1 {
		t.Fatalf("event id = %d", ev.ID)
	}
	boom := errors.New("lost")
	fb.EndStream(boom)
	if _, ok := <-s.C(); ok {
		t.Fatal("channel still open")
	}
	if !errors.Is(s.Err(), boom) {
		t.Fatalf("Err = %v", s.Err())
	}
}

func TestGoldenRoundTrip(t *testing.T) {
	old, oldUpdate := goldenDir, *update
	goldenDir = t.TempDir()
	t.Cleanup(func() { goldenDir, *update = old, oldUpdate })
	*update = true
	golden(t, "smoke", "<p>ok</p>\n")
	*update = false
	golden(t, "smoke", "<p>ok</p>\n")
}

func TestNewTestPanelClockAndZone(t *testing.T) {
	srv, client := newTestPanel(t, newFakeBackend())
	if srv.URL == "" {
		t.Fatal("no server URL")
	}
	clk := clockOf(t, client)
	clk.Advance(time.Minute)
	if got := clk.Now().Sub(fixedNow); got != time.Minute {
		t.Fatalf("clock moved %v", got)
	}
	_, off := fixedNow.In(time.Local).Zone()
	if off != 3600 {
		t.Fatalf("time.Local offset = %d, want CET 3600", off)
	}
}

// login stays referenced here until T011 adds the first test that calls it:
// the real /login handler and auth store do not exist yet.
var _ = login
