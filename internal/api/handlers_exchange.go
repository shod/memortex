package api

import (
	"errors"
	"net/http"

	"github.com/shod/memortex/pkg/apiproto"
)

// handleExchange serves POST /exchange: one export and one import now (FR-020).
// A run error text is logged by class and never sent to the client.
//
// @created-by T054
// @spec FR-020
func (s *Server) handleExchange(w http.ResponseWriter, r *http.Request) {
	// One call exports and imports; the request cannot ask for an export only. Team-only
	// mode refuses the whole call so no card is imported (spec 034 R8, FR-021).
	if s.teamOnly {
		writeError(w, apiproto.CodeTeamOnly)
		return
	}
	if s.deps.Exchange == nil {
		writeError(w, apiproto.CodeUnavailable)

		return
	}
	res, err := s.deps.Exchange.Exchange(r.Context())
	switch {
	case errors.Is(err, ErrExchangeOff):
		writeError(w, apiproto.CodeExchangeOff)
	case errors.Is(err, ErrExchangeBusy):
		writeError(w, apiproto.CodeBusy)
	case err != nil:
		s.logInternal(r, "exchange", err)
		writeError(w, apiproto.CodeInternal)
	default:
		if res.Warnings == nil {
			res.Warnings = []apiproto.ExchangeWarning{}
		}
		writeJSON(w, http.StatusOK, res)
	}
}
