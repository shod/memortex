package api

import (
	"encoding/json"
	"net/http"

	"github.com/shod/memortex/pkg/apiproto"
)

// jsonContentType is the Content-Type of every non-stream answer.
const jsonContentType = "application/json; charset=utf-8"

// messageByCode holds the fixed English message of each error code. The
// messages never echo input (FR-040).
var messageByCode = map[string]string{
	apiproto.CodeUnauthorized:     "missing or invalid token",
	apiproto.CodeForbiddenOrigin:  "requests with an Origin header are not allowed",
	apiproto.CodeMisdirectedHost:  "the Host header is not accepted",
	apiproto.CodeNotFound:         "not found",
	apiproto.CodeMethodNotAllowed: "method not allowed",
	apiproto.CodeBadRequest:       "the request is not valid",
	apiproto.CodeInvalidSettings:  "some settings are not valid",
	apiproto.CodeTooLarge:         "the request is too large",
	apiproto.CodeTooManyStreams:   "too many event streams",
	apiproto.CodeUnavailable:      "the service is not available",
	apiproto.CodeInternal:         "internal error",
	apiproto.CodePaused:           "syncs are paused",
	apiproto.CodeForeignCard:      "the card belongs to another instance",
	apiproto.CodeExchangeOff:      "the card exchange is off: sync.dir is not set",
	apiproto.CodeCardNotFound:     "the card does not exist",
	apiproto.CodeBusy:             "an exchange is already running",
	apiproto.CodeNotReady:         "the module is not ready",
	apiproto.CodeTeamOnly:         "this instance holds team knowledge only",
	apiproto.CodeConflict:         "the request conflicts with the current state",
}

// writeJSON writes v as JSON with the given status.
//
// @created-by T006
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", jsonContentType)
	w.WriteHeader(status)
	// The status line is sent; an encode or write error cannot be reported.
	_ = json.NewEncoder(w).Encode(v)
}

// writeError writes the error body for code. The message is fixed per code;
// fields name bad inputs and never hold their values.
//
// @created-by T006
// @spec FR-040
func writeError(w http.ResponseWriter, code string, fields ...apiproto.FieldProblem) {
	writeErrorStatus(w, apiproto.StatusFor(code), code, fields...)
}

// writeErrorStatus is writeError with an explicit HTTP status.
//
// @created-by T006
func writeErrorStatus(w http.ResponseWriter, status int, code string, fields ...apiproto.FieldProblem) {
	msg, ok := messageByCode[code]
	if !ok {
		msg = messageByCode[apiproto.CodeInternal]
	}
	writeJSON(w, status, apiproto.ErrorBody{Error: apiproto.APIError{
		Code:    code,
		Message: msg,
		Fields:  fields,
	}})
}
