package example_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/shod/memortex-example-module/example"
	"github.com/shod/memortex/ext"
	"github.com/shod/memortex/ext/exttest"
	"github.com/shod/memortex/pkg/apiproto"
)

// routeModule is a test module with the name of the example module and one extra route.
type routeModule struct {
	pattern, method string
	handler         http.HandlerFunc
}

func (routeModule) Name() string { return "example" }

func (m routeModule) Register(r *ext.Registry) error {
	r.Route(ext.Route{Method: m.method, Pattern: m.pattern, Handler: m.handler})
	return nil
}

// rawDo sends a request to the daemon without the API token.
func rawDo(t *testing.T, kit *exttest.Kit, method, path string, body []byte) (int, apiproto.ErrorBody) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, kit.URL()+path, bytes.NewReader(body))
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("send: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	var eb apiproto.ErrorBody
	if err := json.NewDecoder(resp.Body).Decode(&eb); err != nil {
		t.Fatalf("decode the body of HTTP %d: %v", resp.StatusCode, err)
	}
	return resp.StatusCode, eb
}

// TestModuleRouteAnswersBehindCoreMiddleware checks GET /example/notes through the API client,
// and that the core token check and body limit apply to the module route.
//
// @created-by T021
// @spec FR-008
func TestModuleRouteAnswersBehindCoreMiddleware(t *testing.T) {
	kit := exttest.Start(t, exttest.Options{Modules: []ext.Module{example.New()}})
	ids := kit.SeedCards(exttest.SeedCard{Title: "card"})
	if ans := kit.CallTool("example_add", map[string]any{"card_id": ids[0], "text": "hello"}); ans.IsError {
		t.Fatalf("example_add: %s", ans.Text)
	}

	var out struct {
		Notes []struct {
			CardID int64  `json:"card_id"`
			Text   string `json:"text"`
		} `json:"notes"`
	}
	if err := kit.API().Do(t.Context(), http.MethodGet, "/example/notes", nil, nil, &out); err != nil {
		t.Fatalf("GET /example/notes: %v", err)
	}
	if len(out.Notes) != 1 || out.Notes[0].Text != "hello" || out.Notes[0].CardID != ids[0] {
		t.Fatalf("notes = %+v, want one note \"hello\"", out.Notes)
	}

	status, eb := rawDo(t, kit, http.MethodGet, "/example/notes", nil)
	if status != http.StatusUnauthorized || eb.Error.Code != apiproto.CodeUnauthorized {
		t.Fatalf("no token = %d %q, want 401 %q", status, eb.Error.Code, apiproto.CodeUnauthorized)
	}

	// A body above 64 KiB gets the core too_large answer through the API client.
	big := map[string]any{"card_id": ids[0], "text": strings.Repeat("x", 70*1024)}
	err := kit.API().Do(t.Context(), http.MethodPost, "/example/notes", nil, big, nil)
	var tooLarge *apiproto.APIError
	if !errors.As(err, &tooLarge) || tooLarge.Code != apiproto.CodeTooLarge {
		t.Fatalf("big body error = %v, want code %q", err, apiproto.CodeTooLarge)
	}
}

// TestModuleRoutePanicGivesCore500 checks that a panic in a module handler gives the core 500
// answer and that the daemon keeps running.
//
// @created-by T021
// @spec FR-008
func TestModuleRoutePanicGivesCore500(t *testing.T) {
	boom := routeModule{method: http.MethodGet, pattern: "/example/boom", handler: func(http.ResponseWriter, *http.Request) {
		panic("secret internal detail")
	}}
	kit := exttest.Start(t, exttest.Options{Modules: []ext.Module{boom}})

	err := kit.API().Do(t.Context(), http.MethodGet, "/example/boom", nil, nil, nil)
	var ae *apiproto.APIError
	if !errors.As(err, &ae) || ae.Code != apiproto.CodeInternal {
		t.Fatalf("panic error = %v, want code %q", err, apiproto.CodeInternal)
	}
	if strings.Contains(ae.Error(), "secret internal detail") {
		t.Fatalf("panic text leaked: %v", ae)
	}
	if _, err := kit.API().Status(t.Context()); err != nil {
		t.Fatalf("status after the panic: %v", err)
	}
}

// TestModuleRouteRepeatingCoreRouteStopsStart checks that a module route that repeats a core
// route stops the start with an error that names the core and the module.
//
// @created-by T021
// @spec FR-018
func TestModuleRouteRepeatingCoreRouteStopsStart(t *testing.T) {
	clash := routeModule{method: http.MethodGet, pattern: "/status", handler: func(http.ResponseWriter, *http.Request) {}}
	_, err := exttest.TryStart(t, exttest.Options{Modules: []ext.Module{clash}})
	if err == nil {
		t.Fatal("start succeeded, want an error for GET /status")
	}
	for _, want := range []string{"core", "example"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not name %q", err, want)
		}
	}
}
