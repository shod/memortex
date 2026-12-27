package apiclient

import (
	"errors"
	"net/http"
	"testing"

	"github.com/shod/memortex/pkg/apiproto"
)

// TestRejectLinkSuccess checks the request and the decoded 200 answer.
//
// @created-by T026
// @spec FR-011
func TestRejectLinkSuccess(t *testing.T) {
	tok := testToken(81)
	api := newControlAPI(t, http.StatusOK, `{"removed":1,"card_a":812,"card_b":1290}`)

	got, err := api.client(tok).RejectLink(t.Context(), 812, 1290)
	if err != nil {
		t.Fatalf("RejectLink: %v", err)
	}
	api.check(t, tok, "POST", "/links/reject", `{"card_a":812,"card_b":1290}`, true)
	want := apiproto.RejectLinkAnswer{Removed: 1, CardA: 812, CardB: 1290}
	if got != want {
		t.Errorf("answer = %+v, want %+v", got, want)
	}
}

// TestRejectLinkErrorsAreAPIErrors checks that error answers become *apiproto.APIError.
//
// @created-by T026
// @spec FR-011
func TestRejectLinkErrorsAreAPIErrors(t *testing.T) {
	cases := []struct {
		name   string
		status int
		code   string
	}{
		{"no link", http.StatusNotFound, apiproto.CodeNotFound},
		{"bad request", http.StatusBadRequest, apiproto.CodeBadRequest},
		{"unavailable", http.StatusServiceUnavailable, apiproto.CodeUnavailable},
		{"internal", http.StatusInternalServerError, apiproto.CodeInternal},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			api := newControlAPI(t, tc.status, `{"error":{"code":"`+tc.code+`","message":"x"}}`)
			got, err := api.client(testToken(82)).RejectLink(t.Context(), 1, 2)
			if got != (apiproto.RejectLinkAnswer{}) {
				t.Errorf("answer = %+v, want zero", got)
			}
			var apiErr *apiproto.APIError
			if !errors.As(err, &apiErr) || apiErr.Code != tc.code {
				t.Fatalf("err = %v, want *apiproto.APIError with code %s", err, tc.code)
			}
		})
	}
}
