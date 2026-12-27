package api

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/pkg/apiproto"
)

// handleOutcomes serves POST /outcomes: it stores one outcome through
// Deps.Outcomes. It answers 201 for new cards and 200 for a duplicate. It works
// while the user pause is on. It never logs the body.
//
// @created-by T041
// @spec FR-041
func (s *Server) handleOutcomes(w http.ResponseWriter, r *http.Request) {
	if s.teamOnly {
		writeError(w, apiproto.CodeTeamOnly)
		return
	}
	if s.deps.Outcomes == nil {
		writeError(w, apiproto.CodeUnavailable)
		return
	}
	var req apiproto.OutcomeRequest
	if !decodeBody(w, r, &req, false) {
		return
	}
	answer, problems, err := s.deps.Outcomes.RecordOutcome(r.Context(), req)
	switch {
	case err != nil:
		s.logInternal(r, "record_outcome", err)
		writeError(w, apiproto.CodeInternal)
	case len(problems) > 0:
		writeError(w, apiproto.CodeBadRequest, problems...)
	case answer.Duplicate:
		writeJSON(w, http.StatusOK, answer)
	default:
		writeJSON(w, http.StatusCreated, answer)
	}
}

// handleMCPFailures serves POST /mcp/failures: it stores one failed MCP tool
// call through Deps.MCPFailures and answers 204. It works while the user pause
// is on. It never logs the body.
//
// @created-by T053
// @spec FR-052
func (s *Server) handleMCPFailures(w http.ResponseWriter, r *http.Request) {
	if s.deps.MCPFailures == nil {
		writeError(w, apiproto.CodeUnavailable)
		return
	}
	var req apiproto.MCPFailureReport
	if !decodeBody(w, r, &req, false) {
		return
	}
	if strings.TrimSpace(req.Tool) == "" || strings.TrimSpace(req.Error) == "" || req.At.IsZero() {
		writeError(w, apiproto.CodeBadRequest)
		return
	}
	if err := s.deps.MCPFailures.RecordMCPFailure(r.Context(), req); err != nil {
		s.logInternal(r, "record_mcp_failure", err)
		writeError(w, apiproto.CodeInternal)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleNotes serves POST /notes: it stores one manual record through
// Deps.Notes. It answers 201 for a new card and 200 for a duplicate. It works
// while the user pause is on. The body limit is the default 64 KiB of the
// middleware. It never logs the body and the answer never holds the record text.
//
// @created-by T011
// @spec FR-004
func (s *Server) handleNotes(w http.ResponseWriter, r *http.Request) {
	if s.teamOnly {
		writeError(w, apiproto.CodeTeamOnly)
		return
	}
	if s.deps.Notes == nil {
		writeError(w, apiproto.CodeUnavailable)
		return
	}
	var req apiproto.NoteRequest
	if !decodeBody(w, r, &req, false) {
		return
	}
	answer, problems, err := s.deps.Notes.RecordNote(r.Context(), req)
	switch {
	case err != nil:
		s.logInternal(r, "record_note", err)
		writeError(w, apiproto.CodeInternal)
	case len(problems) > 0:
		writeError(w, apiproto.CodeBadRequest, problems...)
	case answer.Duplicate:
		writeJSON(w, http.StatusOK, answer)
	default:
		writeJSON(w, http.StatusCreated, answer)
	}
}

// handleRejectLink serves POST /links/reject: it removes the automatic
// contradiction links between two cards through Deps.Links. It answers 200 with
// the count, 404 when no automatic link exists or a card is missing, and 400 for
// a missing, non-positive or equal id. It works while the user pause is on.
//
// @created-by T025
// @spec FR-011
func (s *Server) handleRejectLink(w http.ResponseWriter, r *http.Request) {
	if s.deps.Links == nil {
		writeError(w, apiproto.CodeUnavailable)
		return
	}
	var req apiproto.RejectLinkRequest
	if !decodeBody(w, r, &req, false) {
		return
	}
	switch {
	case req.CardA <= 0:
		writeError(w, apiproto.CodeBadRequest, apiproto.FieldProblem{Name: "card_a", Problem: "must be a positive card id"})
		return
	case req.CardB <= 0:
		writeError(w, apiproto.CodeBadRequest, apiproto.FieldProblem{Name: "card_b", Problem: "must be a positive card id"})
		return
	case req.CardA == req.CardB:
		writeError(w, apiproto.CodeBadRequest, apiproto.FieldProblem{Name: "card_b", Problem: "must differ from card_a"})
		return
	}
	removed, err := s.deps.Links.RejectLink(r.Context(), req.CardA, req.CardB)
	switch {
	case errors.Is(err, store.ErrNotFound) || (err == nil && removed == 0):
		writeJSON(w, http.StatusNotFound, apiproto.ErrorBody{Error: apiproto.APIError{
			Code:    apiproto.CodeNotFound,
			Message: fmt.Sprintf("no automatic link between #%d and #%d", req.CardA, req.CardB),
		}})
	case err != nil:
		s.logInternal(r, "reject_link", err)
		writeError(w, apiproto.CodeInternal)
	default:
		writeJSON(w, http.StatusOK, apiproto.RejectLinkAnswer{Removed: removed, CardA: req.CardA, CardB: req.CardB})
	}
}

// handleFeedback serves POST /feedback: it stores one card mark through
// Deps.Feedback. It answers 200 with the counters (also for a duplicate), 400 for
// a bad body or field, 404 card_not_found for a missing card and 503 without a
// recorder. It works while the user pause is on. It never logs the body.
//
// @created-by T029
// @spec FR-010
func (s *Server) handleFeedback(w http.ResponseWriter, r *http.Request) {
	if s.deps.Feedback == nil {
		writeError(w, apiproto.CodeUnavailable)
		return
	}
	var req apiproto.FeedbackRequest
	if !decodeBody(w, r, &req, false) {
		return
	}
	answer, problems, err := s.deps.Feedback.RecordFeedback(r.Context(), req)
	switch {
	case errors.Is(err, store.ErrNotFound):
		writeError(w, apiproto.CodeCardNotFound)
	case err != nil:
		s.logInternal(r, "record_feedback", err)
		writeError(w, apiproto.CodeInternal)
	case len(problems) > 0:
		writeError(w, apiproto.CodeBadRequest, problems...)
	default:
		writeJSON(w, http.StatusOK, answer)
	}
}

// usageIDLimit is the most card ids one POST /usage call may carry in returned
// and opened together.
//
// @created-by T043
// @spec FR-005
const usageIDLimit = 50

// handleUsage serves POST /usage: it counts the cards that an MCP tool returned
// or opened through Deps.Usage. It answers 204 with no body, 400 for a bad body
// or more than 50 ids in total, and 503 without a recorder. It works while the
// user pause is on. It never logs the ids.
//
// @created-by T043
// @spec FR-005
func (s *Server) handleUsage(w http.ResponseWriter, r *http.Request) {
	if s.deps.Usage == nil {
		writeError(w, apiproto.CodeUnavailable)
		return
	}
	var req apiproto.UsageRequest
	if !decodeBody(w, r, &req, false) {
		return
	}
	if len(req.Returned)+len(req.Opened) > usageIDLimit {
		writeError(w, apiproto.CodeBadRequest, apiproto.FieldProblem{Name: "returned", Problem: "too many ids: at most 50 in returned and opened together"})
		return
	}
	if err := s.deps.Usage.RecordUsage(r.Context(), req); err != nil {
		s.logInternal(r, "record_usage", err)
		writeError(w, apiproto.CodeInternal)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
