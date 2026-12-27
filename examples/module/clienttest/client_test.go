package clienttest_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/shod/memortex-example-module/example"
	"github.com/shod/memortex/ext"
	"github.com/shod/memortex/ext/exttest"
	"github.com/shod/memortex/pkg/apiclient"
	"github.com/shod/memortex/pkg/apiproto"
)

// eventWait is how long the test waits for a stream event.
const eventWait = 10 * time.Second

// startKit starts a test daemon with the example module and one seeded card.
func startKit(t *testing.T) (*exttest.Kit, int64) {
	t.Helper()
	kit := exttest.Start(t, exttest.Options{Modules: []ext.Module{example.New()}})
	ids := kit.SeedCards(exttest.SeedCard{Project: "demo", Title: "Seeded card", Summary: "Seeded summary", Keywords: "seeded"})
	return kit, ids[0]
}

// noToken returns a client for the daemon of kit that has no API token.
func noToken(kit *exttest.Kit) *apiclient.Client {
	return apiclient.New(apiclient.Endpoint{Addr: strings.TrimPrefix(kit.URL(), "http://")})
}

// TestTypedReadMethodsAnswer calls each read method of the client against the test daemon
// (FR-001, US4 scenario 1).
//
// @created-by T038
// @spec FR-001
func TestTypedReadMethodsAnswer(t *testing.T) {
	kit, cardID := startKit(t)
	c := kit.API()
	ctx := t.Context()

	if st, err := c.Status(ctx); err != nil {
		t.Errorf("Status: %v", err)
	} else if st.CardsTotal != 1 {
		t.Errorf("Status: cards_total %d, want 1", st.CardsTotal)
	}
	if _, err := c.Sources(ctx); err != nil {
		t.Errorf("Sources: %v", err)
	}
	if p, err := c.Projects(ctx); err != nil {
		t.Errorf("Projects: %v", err)
	} else if len(p.Projects) == 0 {
		t.Errorf("Projects: no project, want the seeded one")
	}
	if _, err := c.Queue(ctx); err != nil {
		t.Errorf("Queue: %v", err)
	}
	if _, err := c.Costs(ctx); err != nil {
		t.Errorf("Costs: %v", err)
	}
	if ans, err := c.Search(ctx, apiproto.SearchParams{Query: "seeded"}); err != nil {
		t.Errorf("Search: %v", err)
	} else if len(ans.Hits) != 1 || ans.Hits[0].ID != cardID {
		t.Errorf("Search: hits %+v, want the seeded card %d", ans.Hits, cardID)
	}
	if page, err := c.Cards(ctx, apiproto.CardParams{Project: "demo"}); err != nil {
		t.Errorf("Cards: %v", err)
	} else if len(page.Cards) != 1 {
		t.Errorf("Cards: %d cards, want 1", len(page.Cards))
	}
	if card, err := c.Card(ctx, cardID); err != nil {
		t.Errorf("Card: %v", err)
	} else if card.ID != cardID {
		t.Errorf("Card: id %d, want %d", card.ID, cardID)
	}
	if g, err := c.Graph(ctx, cardID); err != nil {
		t.Errorf("Graph: %v", err)
	} else if want := "card:" + strconv.FormatInt(cardID, 10); !slices.ContainsFunc(g.Nodes, func(n apiproto.GraphNode) bool { return n.ID == want }) {
		t.Errorf("Graph: nodes %+v have no center %s", g.Nodes, want)
	}
	if s, err := c.Settings(ctx); err != nil {
		t.Errorf("Settings: %v", err)
	} else if len(s) == 0 {
		t.Errorf("Settings: empty list")
	}
	if _, err := c.Quality(ctx, apiproto.QualityFilter{}); err != nil {
		t.Errorf("Quality: %v", err)
	}
}

// TestDoReadsModuleRoute calls GET /example/notes through Do and checks the typed answer
// (FR-002, US4 scenario 1).
//
// @created-by T038
// @spec FR-002
func TestDoReadsModuleRoute(t *testing.T) {
	kit, cardID := startKit(t)
	ctx := t.Context()
	var added struct {
		ID int64 `json:"id"`
	}
	body := map[string]any{"card_id": cardID, "text": "hello"}
	if err := kit.API().Do(ctx, http.MethodPost, "/example/notes", nil, body, &added); err != nil {
		t.Fatalf("POST /example/notes: %v", err)
	}

	var out struct {
		Notes []struct {
			ID     int64  `json:"id"`
			CardID int64  `json:"card_id"`
			Text   string `json:"text"`
		} `json:"notes"`
	}
	if err := kit.API().Do(ctx, http.MethodGet, "/example/notes", nil, nil, &out); err != nil {
		t.Fatalf("GET /example/notes: %v", err)
	}
	if len(out.Notes) != 1 || out.Notes[0].ID != added.ID || out.Notes[0].CardID != cardID || out.Notes[0].Text != "hello" {
		t.Fatalf("notes = %+v, want one note \"hello\" with id %d", out.Notes, added.ID)
	}
}

// TestDoMapsErrorsLikeCoreMethods checks that Do gives the same error types as a core method
// for a call without a token and for a bad body (FR-002).
//
// @created-by T038
// @spec FR-002
func TestDoMapsErrorsLikeCoreMethods(t *testing.T) {
	kit, cardID := startKit(t)
	ctx := t.Context()
	anon := noToken(kit)

	_, coreErr := anon.Status(ctx)
	doErr := anon.Do(ctx, http.MethodGet, "/example/notes", nil, nil, nil)
	if !errors.Is(coreErr, apiclient.ErrUnauthorized) {
		t.Fatalf("Status without a token = %v, want ErrUnauthorized", coreErr)
	}
	if !errors.Is(doErr, apiclient.ErrUnauthorized) {
		t.Fatalf("Do without a token = %v, want ErrUnauthorized", doErr)
	}

	// A bad body: the text is missing. The core note route and the module route both answer
	// with an error envelope.
	_, coreErr = kit.API().RecordNote(ctx, apiproto.NoteRequest{})
	doErr = kit.API().Do(ctx, http.MethodPost, "/example/notes", nil, map[string]any{"card_id": cardID}, nil)
	var coreAPI, doAPI *apiproto.APIError
	if !errors.As(coreErr, &coreAPI) {
		t.Fatalf("RecordNote with a bad body = %T %v, want *apiproto.APIError", coreErr, coreErr)
	}
	if !errors.As(doErr, &doAPI) {
		t.Fatalf("Do with a bad body = %T %v, want *apiproto.APIError", doErr, doErr)
	}
	if doAPI.Code != apiproto.CodeBadRequest || doAPI.HTTPStatus() != http.StatusBadRequest {
		t.Fatalf("Do with a bad body = %q (HTTP %d), want %q (HTTP 400)", doAPI.Code, doAPI.HTTPStatus(), apiproto.CodeBadRequest)
	}
	if errors.Is(doErr, apiclient.ErrUnauthorized) {
		t.Fatal("a bad body must not map to ErrUnauthorized")
	}
}

// TestStreamDeliversModuleEventBetweenCoreEvents reads the event stream of the client and
// checks that example.added arrives as a raw event between two core events and that the stream
// stays open (FR-003, US4 scenario 1).
//
// @created-by T038
// @spec FR-003
func TestStreamDeliversModuleEventBetweenCoreEvents(t *testing.T) {
	kit, cardID := startKit(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	c := kit.API()

	stream, err := c.Events(ctx)
	if err != nil {
		t.Fatalf("Events: %v", err)
	}
	if _, err := c.RecordOutcome(ctx, apiproto.OutcomeRequest{Project: "demo", Summary: "First outcome"}); err != nil {
		t.Fatalf("first outcome: %v", err)
	}
	var added struct {
		ID int64 `json:"id"`
	}
	if err := c.Do(ctx, http.MethodPost, "/example/notes", nil, map[string]any{"card_id": cardID, "text": "hello"}, &added); err != nil {
		t.Fatalf("POST /example/notes: %v", err)
	}
	if _, err := c.RecordOutcome(ctx, apiproto.OutcomeRequest{Project: "demo", Summary: "Second outcome"}); err != nil {
		t.Fatalf("second outcome: %v", err)
	}

	var order []string
	var raw apiproto.Event
	timeout := time.After(eventWait)
	for len(order) < 3 {
		select {
		case ev, ok := <-stream.C():
			if !ok {
				t.Fatalf("the stream closed early (%v); events so far: %v", stream.Err(), order)
			}
			if ev.Name == apiproto.EventCardCreated || ev.Name == "example.added" {
				order = append(order, ev.Name)
			}
			if ev.Name == "example.added" {
				raw = ev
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
	if err := json.Unmarshal(raw.Data, &data); err != nil {
		t.Fatalf("raw event data: %v", err)
	}
	if data.ID != added.ID || data.CardID != cardID {
		t.Fatalf("raw event data = %+v, want id %d and card_id %d", data, added.ID, cardID)
	}
	if err := stream.Err(); err != nil {
		t.Fatalf("the stream failed: %v", err)
	}
}
