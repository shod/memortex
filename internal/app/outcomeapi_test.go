package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"os"
	"testing"
	"time"

	"github.com/shod/memortex/internal/api"
	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/logging"
	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/internal/store/storetest"
	"github.com/shod/memortex/pkg/apiproto"
)

// postOutcome sends POST /outcomes with the token and returns the status and
// the decoded answer.
//
// @created-by T045
// @spec FR-041
func postOutcome(t *testing.T, addr, token string, body []byte) (int, apiproto.OutcomeAnswer) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://"+addr+"/outcomes", bytes.NewReader(body))
	if err != nil {
		t.Fatalf("build request: %v", err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("POST /outcomes: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, _ := io.ReadAll(resp.Body)
	var ans apiproto.OutcomeAnswer
	if resp.StatusCode < 300 {
		if err := json.Unmarshal(raw, &ans); err != nil {
			t.Fatalf("decode answer %s: %v", raw, err)
		}
	}
	return resp.StatusCode, ans
}

// TestOutcomeWiringAndEvents posts an outcome through the real handler. A new
// outcome gives 201, stored cards and one card.created event per card; the same
// outcome again gives 200 and no event.
//
// @created-by T045
// @spec FR-041
// @spec FR-044
// @spec FR-031
func TestOutcomeWiringAndEvents(t *testing.T) {
	ctx := t.Context()
	cfg := apiTestConfig(t, loopbackPort(t))
	if err := os.MkdirAll(cfg.DataDir, 0o700); err != nil {
		t.Fatalf("create data folder: %v", err)
	}
	st, err := store.Open(ctx, config.StorePath(cfg.DataDir), store.ReadWrite, storetest.WithInstance())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	hub := api.NewHub()
	sub, err := hub.Subscribe()
	if err != nil {
		t.Fatalf("Subscribe: %v", err)
	}
	defer hub.Unsubscribe(sub)

	logger := logging.New(io.Discard, slog.LevelInfo)
	h, state := startAPI(ctx, cfg, logger, hub, apiControl{settings: st, outcomes: st})
	if state.State != apiproto.APIOn {
		t.Fatalf("api state = %+v, want on", state)
	}
	t.Cleanup(func() {
		sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = h.stop(sctx)
	})
	token, err := api.LoadOrCreateToken(config.TokenPath(cfg.ConfigPath))
	if err != nil {
		t.Fatalf("token: %v", err)
	}

	body, err := os.ReadFile("../outcome/testdata/valid.json")
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	code, first := postOutcome(t, state.Addr, token, body)
	if code != http.StatusCreated {
		t.Fatalf("first POST = %d, want 201", code)
	}
	if first.Duplicate || first.OutcomeCardID == 0 || len(first.DecisionCardIDs) != 2 {
		t.Fatalf("first answer = %+v, want a new outcome card and 2 decision cards", first)
	}
	want := map[int64]bool{first.OutcomeCardID: true}
	for _, id := range first.DecisionCardIDs {
		want[id] = true
	}
	// Count first: deleting from want inside a range over want can skip keys.
	for range len(want) {
		nctx, cancel := context.WithTimeout(ctx, 3*time.Second)
		ev, err := sub.Next(nctx)
		cancel()
		if err != nil {
			t.Fatalf("waiting for card.created: %v", err)
		}
		var data map[string]any
		if err := json.Unmarshal(ev.Data, &data); err != nil {
			t.Fatalf("event data %s: %v", ev.Data, err)
		}
		id, _ := data["card_id"].(float64)
		if ev.Name != apiproto.EventCardCreated || !want[int64(id)] {
			t.Fatalf("event = %s %v, want card.created for a new card id", ev.Name, data)
		}
		if title, _ := data["title"].(string); title == "" {
			t.Errorf("event %v has an empty title", data)
		}
		delete(want, int64(id))
	}
	if _, err := st.GetCard(ctx, first.OutcomeCardID); err != nil {
		t.Errorf("outcome card %d not stored: %v", first.OutcomeCardID, err)
	}

	code, second := postOutcome(t, state.Addr, token, body)
	if code != http.StatusOK || !second.Duplicate || second.OutcomeCardID != first.OutcomeCardID {
		t.Fatalf("second POST = %d %+v, want 200 duplicate with the same ids", code, second)
	}
	short, cancel := context.WithTimeout(ctx, 100*time.Millisecond)
	defer cancel()
	if ev, err := sub.Next(short); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("extra event after a duplicate = %+v, %v; want none", ev, err)
	}

	if code, _ := postOutcome(t, state.Addr, token, []byte(`{"project":"x","summary":""}`)); code != http.StatusBadRequest {
		t.Errorf("invalid outcome = %d, want 400", code)
	}
}
