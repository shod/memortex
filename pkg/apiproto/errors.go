package apiproto

import (
	"net/http"
	"strings"
)

// Error codes of the API (research R4). CodePaused is the 409 of POST /sync
// while the user pause is on (contracts/http-api.md).
//
// @created-by T004
// @spec FR-040
const (
	CodeUnauthorized     = "unauthorized"
	CodeForbiddenOrigin  = "forbidden_origin"
	CodeMisdirectedHost  = "misdirected_host"
	CodeNotFound         = "not_found"
	CodeMethodNotAllowed = "method_not_allowed"
	CodeBadRequest       = "bad_request"
	CodeInvalidSettings  = "invalid_settings"
	CodeTooLarge         = "too_large"
	CodeTooManyStreams   = "too_many_streams"
	CodeUnavailable      = "unavailable"
	CodeInternal         = "internal"
	CodePaused           = "paused"
	CodeForeignCard      = "foreign_card"
	CodeExchangeOff      = "exchange_off"
	CodeBusy             = "busy"
	// CodeTeamOnly is the 403 of the write endpoints in team-only mode (spec 034 R8, FR-021).
	//
	// @created-by T031
	// @spec FR-021
	CodeTeamOnly = "team_only"
	// CodeCardNotFound is the 404 of POST /feedback for a card id that does not exist.
	//
	// @created-by T029
	CodeCardNotFound = "card_not_found"
	// CodeNotReady is the 503 while a module is not built.
	CodeNotReady = "not_ready"
	// CodeConflict is the 409 of a module write endpoint when the request does not fit the
	// current state (for example an ambiguous key or an inactive item).
	//
	// @created-by T012
	CodeConflict = "conflict"
)

// statusByCode maps each code to its HTTP status.
var statusByCode = map[string]int{
	CodeUnauthorized:     http.StatusUnauthorized,
	CodeForbiddenOrigin:  http.StatusForbidden,
	CodeMisdirectedHost:  http.StatusMisdirectedRequest,
	CodeNotFound:         http.StatusNotFound,
	CodeMethodNotAllowed: http.StatusMethodNotAllowed,
	CodeBadRequest:       http.StatusBadRequest,
	CodeInvalidSettings:  http.StatusUnprocessableEntity,
	CodeTooLarge:         http.StatusRequestEntityTooLarge,
	CodeTooManyStreams:   http.StatusServiceUnavailable,
	CodeUnavailable:      http.StatusServiceUnavailable,
	CodeInternal:         http.StatusInternalServerError,
	CodePaused:           http.StatusConflict,
	CodeForeignCard:      http.StatusConflict,
	CodeExchangeOff:      http.StatusConflict,
	CodeBusy:             http.StatusConflict,
	CodeCardNotFound:     http.StatusNotFound,
	CodeNotReady:         http.StatusServiceUnavailable,
	CodeTeamOnly:         http.StatusForbidden,
	CodeConflict:         http.StatusConflict,
}

// StatusFor returns the HTTP status of an error code. An unknown code gives 500.
//
// @created-by T004
func StatusFor(code string) int {
	if s, ok := statusByCode[code]; ok {
		return s
	}
	return http.StatusInternalServerError
}

// FieldProblem names one bad input and what is wrong. It never holds the value.
//
// @created-by T004
type FieldProblem struct {
	Name    string `json:"name"`
	Problem string `json:"problem"`
}

// APIError is the error body: {"error":{"code","message","fields"}}.
// It implements error. Error() never prints input values.
//
// @created-by T004
type APIError struct {
	Code    string         `json:"code"`
	Message string         `json:"message"`
	Fields  []FieldProblem `json:"fields,omitempty"`
	// Status is the HTTP status that a client received with the error. It is not part of
	// the JSON body. A server leaves it zero.
	Status int `json:"-"`
}

// Error returns "code: message" plus the names of the bad fields.
//
// @created-by T004
func (e *APIError) Error() string {
	s := e.Code + ": " + e.Message
	if len(e.Fields) > 0 {
		names := make([]string, len(e.Fields))
		for i, f := range e.Fields {
			names[i] = f.Name
		}
		s += " (" + strings.Join(names, ", ") + ")"
	}
	return s
}

// HTTPStatus returns the status that the client received, when it is set. Otherwise it
// returns the status of the error code. A module code is unknown here, so only the
// received status gives its real value.
//
// @created-by T004
func (e *APIError) HTTPStatus() int {
	if e.Status != 0 {
		return e.Status
	}
	return StatusFor(e.Code)
}

// ErrorBody is the JSON envelope of an error answer.
//
// @created-by T004
type ErrorBody struct {
	Error APIError `json:"error"`
}
