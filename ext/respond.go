package ext

import (
	"encoding/json"
	"net/http"

	"github.com/shod/memortex/pkg/apiproto"
)

// WriteJSON writes v as JSON with the given HTTP status, in the shape of the
// core answers.
//
// @created-by T009
func WriteJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	// The status line is sent; an encode or write error cannot be reported.
	_ = json.NewEncoder(w).Encode(v)
}

// WriteError writes the core error body {"error":{"code","message","fields"}}.
// The message is fixed text. The fields name bad inputs and never hold their
// values.
//
// @created-by T009
func WriteError(w http.ResponseWriter, status int, code, message string, fields ...apiproto.FieldProblem) {
	WriteJSON(w, status, apiproto.ErrorBody{Error: apiproto.APIError{
		Code:    code,
		Message: message,
		Fields:  fields,
	}})
}
