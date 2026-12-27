package api

import (
	"errors"
	"net/http"

	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/pkg/apiproto"
)

// probeUnknownError is the safe text of a probe failure that is not a *store.ProbeError.
// The raw error text can hold paths of user data, so it is never sent.
const probeUnknownError = "the write probe failed"

// handleDoctorProbe serves POST /doctor/probe: the write probe of the doctor (FR-060). It
// reads no body and sends no SSE event. Without a prober it answers 503 unavailable. A failed
// step is a 200 with ok false; the error text is the safe Msg of the *store.ProbeError.
//
// @created-by T013
// @modified-by T016
// @spec FR-060
func (s *Server) handleDoctorProbe(w http.ResponseWriter, r *http.Request) {
	if s.deps.Probe == nil {
		writeError(w, apiproto.CodeUnavailable)
		return
	}
	steps, err := s.deps.Probe.WriteProbe(r.Context())
	if err == nil {
		writeJSON(w, http.StatusOK, apiproto.ProbeAnswer{OK: true, Steps: steps})
		return
	}
	var pe *store.ProbeError
	if errors.As(err, &pe) {
		writeJSON(w, http.StatusOK, apiproto.ProbeAnswer{OK: false, FailedStep: pe.Step, Error: pe.Msg})
		return
	}
	writeJSON(w, http.StatusOK, apiproto.ProbeAnswer{OK: false, Error: probeUnknownError})
}
