package apiclient

import (
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/shod/memortex/pkg/apiproto"
)

// Tests for the ReportMCPFailure call (POST /mcp/failures).
//
// @created-by T055
// @spec FR-052

func sampleFailure() apiproto.MCPFailureReport {
	return apiproto.MCPFailureReport{
		Tool:  "search",
		At:    apiproto.Time{Time: time.Date(2026, 5, 1, 10, 0, 0, 0, time.UTC)},
		Error: "invalid limit: must be 1-50",
	}
}

func TestReportMCPFailureNoContent(t *testing.T) {
	tok := testToken(71)
	api := newControlAPI(t, http.StatusNoContent, "")

	if err := api.client(tok).ReportMCPFailure(t.Context(), sampleFailure()); err != nil {
		t.Fatalf("ReportMCPFailure: %v", err)
	}
	api.check(t, tok, "POST", "/mcp/failures",
		`{"tool":"search","at":"2026-05-01T10:00:00Z","error":"invalid limit: must be 1-50"}`, true)
}

func TestReportMCPFailureErrorStatus(t *testing.T) {
	api := newControlAPI(t, http.StatusBadRequest, `{"error":{"code":"bad_request","message":"bad"}}`)

	err := api.client(testToken(72)).ReportMCPFailure(t.Context(), sampleFailure())
	var ae *apiproto.APIError
	if !errors.As(err, &ae) || ae.Code != apiproto.CodeBadRequest {
		t.Fatalf("error = %v, want an APIError bad_request", err)
	}
}
