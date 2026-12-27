package apiclient

import (
	"errors"
	"net/http"
	"slices"
	"testing"

	"github.com/shod/memortex/pkg/apiproto"
)

// Tests for the Projects call. They reuse the overview fake server.
//
// @created-by T007
// @spec FR-001, FR-010

func TestProjectsDecodes(t *testing.T) {
	tok := testToken(41)
	api := newOverviewAPI(t, http.StatusOK, `{"projects":["alpha","beta"],"future_field":1}`)

	got, err := api.client(tok).Projects(t.Context())
	if err != nil {
		t.Fatalf("Projects: %v", err)
	}
	if req := api.request(t, tok); req != "GET /projects" {
		t.Errorf("request = %q, want GET /projects", req)
	}
	if want := []string{"alpha", "beta"}; !slices.Equal(got.Projects, want) {
		t.Errorf("projects = %v, want %v", got.Projects, want)
	}
}

func TestProjectsUnavailableIsAPIError(t *testing.T) {
	api := newOverviewAPI(t, http.StatusServiceUnavailable,
		`{"error":{"code":"unavailable","message":"store is busy"}}`)

	_, err := api.client(testToken(42)).Projects(t.Context())
	var apiErr *apiproto.APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("error = %v, want *apiproto.APIError", err)
	}
	if apiErr.Code != apiproto.CodeUnavailable || apiErr.Message != "store is busy" {
		t.Errorf("APIError = %+v, want code unavailable and message %q", apiErr, "store is busy")
	}
}
