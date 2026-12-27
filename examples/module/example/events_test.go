package example_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/shod/memortex-example-module/example"
	"github.com/shod/memortex/ext"
	"github.com/shod/memortex/ext/exttest"
	"github.com/shod/memortex/pkg/apiproto"
)

// publishProbe is a test module that declares one event and publishes a name that it did not
// declare from a job pass.
type publishProbe struct{}

func (publishProbe) Name() string { return "probe" }

func (publishProbe) Register(r *ext.Registry) error {
	r.EventType("probe.declared")
	r.Job(ext.Job{Name: "emit", Interval: time.Hour, Run: func(_ context.Context, d ext.Daemon) error {
		d.Publish("probe.undeclared", map[string]string{"k": "v"})
		d.Publish("probe.declared", map[string]string{"k": "v"})
		return nil
	}})
	return nil
}

// cardEventModule is a module named "example" that declares a core event name.
type cardEventModule struct{}

func (cardEventModule) Name() string { return "example" }

func (cardEventModule) Register(r *ext.Registry) error {
	r.EventType(apiproto.EventCardCreated)
	return nil
}

// TestAddedEventArrivesBetweenCoreEvents checks that the write route publishes example.added
// with its data, and that the event stream keeps the order: a core event, then the module
// event, then a core event.
//
// @created-by T025
// @spec FR-026b
func TestAddedEventArrivesBetweenCoreEvents(t *testing.T) {
	kit := exttest.Start(t, exttest.Options{Modules: []ext.Module{example.New()}})
	ids := kit.SeedCards(exttest.SeedCard{Title: "card"})
	ctx := t.Context()
	if _, err := kit.API().RecordOutcome(ctx, apiproto.OutcomeRequest{Project: "demo", Summary: "First outcome"}); err != nil {
		t.Fatalf("first outcome: %v", err)
	}
	body := map[string]any{"card_id": ids[0], "text": "hello"}
	var ans struct {
		ID int64 `json:"id"`
	}
	if err := kit.API().Do(ctx, http.MethodPost, "/example/notes", nil, body, &ans); err != nil {
		t.Fatalf("POST /example/notes: %v", err)
	}
	if _, err := kit.API().RecordOutcome(ctx, apiproto.OutcomeRequest{Project: "demo", Summary: "Second outcome"}); err != nil {
		t.Fatalf("second outcome: %v", err)
	}

	var order []string
	var added apiproto.Event
	timeout := time.After(jobWait)
	for len(order) < 3 {
		select {
		case ev := <-kit.Events():
			if ev.Name == apiproto.EventCardCreated || ev.Name == "example.added" {
				order = append(order, ev.Name)
			}
			if ev.Name == "example.added" {
				added = ev
			}
		case <-timeout:
			t.Fatalf("events so far: %v", order)
		}
	}
	want := []string{apiproto.EventCardCreated, "example.added", apiproto.EventCardCreated}
	if strings.Join(order, ",") != strings.Join(want, ",") {
		t.Fatalf("event order = %v, want %v", order, want)
	}
	var data struct {
		ID     int64 `json:"id"`
		CardID int64 `json:"card_id"`
	}
	if err := json.Unmarshal(added.Data, &data); err != nil {
		t.Fatalf("event data: %v", err)
	}
	if data.ID != ans.ID || data.CardID != ids[0] {
		t.Fatalf("event data = %+v, want id %d and card_id %d", data, ans.ID, ids[0])
	}
}

// TestPublishRefusesUndeclaredName checks that Publish with a name that the module did not
// declare sends no event and writes one fixed log line without the event name.
//
// @created-by T025
// @spec FR-026b
func TestPublishRefusesUndeclaredName(t *testing.T) {
	kit := exttest.Start(t, exttest.Options{Modules: []ext.Module{publishProbe{}}})

	kit.RunJob("probe", "emit")

	// The declared event follows the undeclared one in the job, so when it arrives the
	// refused event would have arrived before it.
	for {
		select {
		case ev := <-kit.Events():
			if ev.Name == "probe.undeclared" {
				t.Fatal("the undeclared event reached the stream")
			}
			if ev.Name == "probe.declared" {
				goto seen
			}
		case <-time.After(jobWait):
			t.Fatal("the declared event did not arrive")
		}
	}
seen:
	log := kit.Log()
	if n := strings.Count(log, "module event refused: name not declared"); n != 1 {
		t.Fatalf("refusal log lines = %d, want 1\n%s", n, log)
	}
	if strings.Contains(log, "probe.undeclared") {
		t.Fatal("the log holds the refused event name")
	}
}

// TestDeclaringCoreEventStopsStart checks that a module that declares a core event name stops
// the start with an error that names core and the module.
//
// @created-by T025
// @spec FR-018
func TestDeclaringCoreEventStopsStart(t *testing.T) {
	_, err := exttest.TryStart(t, exttest.Options{Modules: []ext.Module{cardEventModule{}}})
	if err == nil {
		t.Fatal("start succeeded, want an error for card.created")
	}
	for _, want := range []string{"core", "example", apiproto.EventCardCreated} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not name %q", err, want)
		}
	}
}
