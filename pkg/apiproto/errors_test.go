package apiproto

import (
	"encoding/json"
	"net/http"
	"testing"
)

// TestHTTPStatusFallsBackToCodeMap checks the old mapping when no status was received.
func TestHTTPStatusFallsBackToCodeMap(t *testing.T) {
	if got := (&APIError{Code: CodePaused}).HTTPStatus(); got != http.StatusConflict {
		t.Errorf("paused HTTPStatus() = %d, want 409", got)
	}
	if got := (&APIError{Code: "module_code"}).HTTPStatus(); got != http.StatusInternalServerError {
		t.Errorf("unknown code HTTPStatus() = %d, want 500", got)
	}
}

// TestHTTPStatusPrefersReceivedStatus checks that a set status wins and stays out of the JSON.
func TestHTTPStatusPrefersReceivedStatus(t *testing.T) {
	e := &APIError{Code: "module_code", Message: "m", Status: http.StatusNotFound}
	if got := e.HTTPStatus(); got != http.StatusNotFound {
		t.Errorf("HTTPStatus() = %d, want 404", got)
	}
	data, err := json.Marshal(e)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != `{"code":"module_code","message":"m"}` {
		t.Errorf("JSON = %s, want no status field", data)
	}
}
