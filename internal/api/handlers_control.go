package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/pkg/apiproto"
)

// syncRequest is the body of POST /sync. A nil Source means all sources.
//
// @created-by T056
// @spec FR-020
type syncRequest struct {
	Source *string `json:"source"`
}

// decodeBody decodes one JSON value from the request body into v. An empty body
// is allowed only when allowEmpty is true. It answers the error itself (413 for a
// body over the limit, 400 for anything else) and returns false then.
//
// @created-by T056
// @spec FR-023
// @spec FR-024
func decodeBody(w http.ResponseWriter, r *http.Request, v any, allowEmpty bool) bool {
	dec := json.NewDecoder(r.Body)
	err := dec.Decode(v)
	if err == nil {
		// Reject trailing data after the first JSON value.
		var extra json.RawMessage
		err = dec.Decode(&extra)
		if errors.Is(err, io.EOF) {
			return true
		}
		if err == nil {
			err = errTrailingData
		}
	} else if errors.Is(err, io.EOF) && allowEmpty {
		return true
	}

	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		writeError(w, apiproto.CodeTooLarge)

		return false
	}
	writeError(w, apiproto.CodeBadRequest)

	return false
}

// errTrailingData means the body holds data after its first JSON value.
var errTrailingData = errors.New("api: data after the JSON value")

// logInternal logs a failed operation without the error text: the text may hold
// paths or values. Only the operation, the error type and the error class are logged.
//
// @created-by T056
// @modified-by T005
// @spec FR-040
func (s *Server) logInternal(r *http.Request, op string, err error) {
	if s.logger == nil {
		return
	}
	s.logger.LogAttrs(r.Context(), slog.LevelError, "api: operation failed",
		slog.String("op", op), slog.String("error_type", errTypeName(err)),
		slog.String("error_class", errClass(err)))
}

// errClass returns the class of err for the log: "timeout", "canceled", "busy"
// (SQLite busy or locked) or "other". It does not use the error text.
//
// When the client stops waiting after its own timeout, the server request context
// ends with context.Canceled, so the log shows "canceled". "timeout" appears only
// for a deadline that the daemon sets.
//
// @created-by T005
// @modified-by phase-1-review
func errClass(err error) string {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	case errors.Is(err, context.Canceled):
		return "canceled"
	case store.IsBusy(err):
		return "busy"
	default:
		return "other"
	}
}

// errTypeName returns the Go type name of err.
func errTypeName(err error) string {
	return fmt.Sprintf("%T", err)
}

// handleSync serves POST /sync (FR-020, FR-021).
//
// @created-by T056
// @modified-by T012
// @spec FR-020
// @spec FR-021
// @spec FR-008
func (s *Server) handleSync(w http.ResponseWriter, r *http.Request) {
	if s.deps.Syncer == nil {
		writeError(w, apiproto.CodeUnavailable)

		return
	}
	var req syncRequest
	if !decodeBody(w, r, &req, true) {
		return
	}
	if s.deps.Pauser != nil && s.deps.Pauser.Paused() {
		writeError(w, apiproto.CodePaused)

		return
	}
	source := ""
	if req.Source != nil {
		source = *req.Source
	}

	started, busy, off, err := s.deps.Syncer.Sync(r.Context(), source)
	switch {
	case errors.Is(err, ErrUnknownSource):
		writeError(w, apiproto.CodeNotFound)
	case errors.Is(err, ErrPaused):
		writeError(w, apiproto.CodePaused)
	case err != nil:
		s.logInternal(r, "sync", err)
		writeError(w, apiproto.CodeInternal)
	default:
		writeJSON(w, http.StatusAccepted, apiproto.SyncAnswer{
			Started: nonNil(started),
			Busy:    nonNil(busy),
			Paused:  false,
			Off:     off,
		})
	}
}

// handlePause serves POST /sync/pause.
//
// @created-by T056
// @spec FR-021
func (s *Server) handlePause(w http.ResponseWriter, r *http.Request) {
	s.setPaused(w, r, true)
}

// handleResume serves POST /sync/resume.
//
// @created-by T056
// @spec FR-021
func (s *Server) handleResume(w http.ResponseWriter, r *http.Request) {
	s.setPaused(w, r, false)
}

// setPaused changes the user pause and answers with the new state.
func (s *Server) setPaused(w http.ResponseWriter, r *http.Request, paused bool) {
	if s.deps.Pauser == nil {
		writeError(w, apiproto.CodeUnavailable)

		return
	}
	if err := s.deps.Pauser.SetPaused(r.Context(), paused); err != nil {
		s.logInternal(r, "set_paused", err)
		writeError(w, apiproto.CodeInternal)

		return
	}
	writeJSON(w, http.StatusOK, apiproto.SyncAnswer{
		Started: []string{},
		Busy:    []string{},
		Paused:  paused,
	})
}

// handleShutdown serves POST /shutdown (FR-025). It writes and flushes the 202
// answer first, then asks the daemon to stop. A second call answers 202 again:
// the Stopper ignores repeated requests.
//
// @created-by T029
// @spec FR-025
func (s *Server) handleShutdown(w http.ResponseWriter, r *http.Request) {
	if s.deps.Stopper == nil {
		writeError(w, apiproto.CodeUnavailable)

		return
	}
	writeJSON(w, http.StatusAccepted, apiproto.ShutdownAnswer{Stopping: true})
	// A flush error means the client is gone; the stop still goes ahead.
	_ = http.NewResponseController(w).Flush()
	s.deps.Stopper.RequestStop("api")
}

// nonNil returns a non-nil slice so that JSON holds [] and not null.
func nonNil(in []string) []string {
	if in == nil {
		return []string{}
	}

	return in
}

// settingsAnswer is the body of GET and PATCH /settings.
//
// @created-by T056
// @spec FR-022
type settingsAnswer struct {
	Settings []apiproto.Setting `json:"settings"`
}

// handleGetSettings serves GET /settings.
//
// @created-by T056
// @spec FR-022
func (s *Server) handleGetSettings(w http.ResponseWriter, r *http.Request) {
	if s.deps.Store == nil {
		writeError(w, apiproto.CodeUnavailable)

		return
	}
	s.writeSettings(w, r, http.StatusOK)
}

// writeSettings reads every registry setting from the store and answers the list.
func (s *Server) writeSettings(w http.ResponseWriter, r *http.Request, status int) {
	list := make([]apiproto.Setting, 0, len(settingsRegistry))
	for _, def := range settingsRegistry {
		stored, ok, err := s.deps.Store.GetSetting(r.Context(), def.Key)
		if err != nil {
			s.logInternal(r, "get_setting", err)
			writeError(w, apiproto.CodeInternal)

			return
		}
		list = append(list, settingDTO(def, stored, ok))
	}
	writeJSON(w, status, settingsAnswer{Settings: list})
}

// handlePatchSettings serves PATCH /settings: validate every field, then write all
// of them in one transaction (FR-023).
//
// The write goes through Deps.Settings (the daemon's read-write store). The answer
// reads the new values through Deps.Store, which may be a separate read-only handle.
//
// @created-by T056
// @modified-by T057
// @spec FR-023
func (s *Server) handlePatchSettings(w http.ResponseWriter, r *http.Request) {
	if s.deps.Store == nil || s.deps.Settings == nil {
		writeError(w, apiproto.CodeUnavailable)

		return
	}
	var in map[string]json.RawMessage
	if !decodeBody(w, r, &in, false) {
		return
	}
	values, problems, err := validateSettings(in)
	switch {
	case errors.Is(err, errSettingsCount):
		writeError(w, apiproto.CodeBadRequest)

		return
	case err != nil:
		s.logInternal(r, "validate_settings", err)
		writeError(w, apiproto.CodeInternal)

		return
	case len(problems) > 0:
		writeError(w, apiproto.CodeInvalidSettings, problems...)

		return
	}
	if err := s.deps.Settings.SetSettings(r.Context(), values); err != nil {
		s.logInternal(r, "set_settings", err)
		writeError(w, apiproto.CodeInternal)

		return
	}
	s.writeSettings(w, r, http.StatusOK)
}

// settingDTO builds the wire form of one setting. The stored text is used when it
// is set and parses; otherwise the value is the default.
//
// @created-by T056
// @spec FR-022
func settingDTO(def settingDef, stored string, found bool) apiproto.Setting {
	out := apiproto.Setting{
		Key:     def.Key,
		Type:    def.Type,
		Default: wireValue(def, def.Default),
		Label:   def.Label,
	}
	out.Value = out.Default
	if found {
		if v := wireValue(def, stored); v != nil {
			out.Value = v
		}
	}
	if def.Type == typeEnum {
		out.Values = make([]any, 0, len(def.Values))
		for _, v := range def.Values {
			out.Values = append(out.Values, v)
		}
	} else {
		out.Min = def.Min
		out.Max = def.Max
	}

	return out
}

// wireValue turns the stored text of a setting into its JSON value: a number for
// int and float, a string otherwise. It returns nil for a number that does not parse.
func wireValue(def settingDef, text string) any {
	switch def.Type {
	case typeInt, typeFloat:
		f, err := strconv.ParseFloat(text, 64)
		if err != nil {
			return nil
		}

		return f
	default:
		return text
	}
}
