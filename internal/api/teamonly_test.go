package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Fixed texts of the team_only refusal (spec 034 contracts/config-cli-api.md).
const (
	teamOnlyCode    = "team_only"
	teamOnlyMessage = "this instance holds team knowledge only"
)

// teamOnlyEnv is a server in team-only mode with fake recorders and a fake exchange.
type teamOnlyEnv struct {
	notes    *fakeNotes
	outcomes *fakeOutcomes
	exchange *fakeExchange
	h        http.Handler
}

// newTeamOnlyEnv builds a server with WithTeamOnly(on).
func newTeamOnlyEnv(t *testing.T, on bool) *teamOnlyEnv {
	t.Helper()
	e := &teamOnlyEnv{
		notes:    &fakeNotes{},
		outcomes: &fakeOutcomes{},
		exchange: &fakeExchange{result: exchangeResultFixture()},
	}
	deps := Deps{Pauser: &fakePauser{}, Notes: e.notes, Outcomes: e.outcomes, Exchange: e.exchange}
	e.h = New(deps, append(testOptions(), WithTeamOnly(on))...).Handler()

	return e
}

// wantTeamOnly checks the 403 team_only answer with its fixed message.
func wantTeamOnly(t *testing.T, rec *httptest.ResponseRecorder) {
	t.Helper()
	apiErr := wantErrorCode(t, rec, http.StatusForbidden, teamOnlyCode)
	if apiErr.Message != teamOnlyMessage {
		t.Errorf("message = %q, want %q", apiErr.Message, teamOnlyMessage)
	}
}

// TestTeamOnlyRefusesWrites checks that in team-only mode the three write endpoints answer
// 403 team_only and reach no recorder (spec 034 R8, FR-021).
//
// @created-by T027
// @spec FR-021
func TestTeamOnlyRefusesWrites(t *testing.T) {
	tests := []struct {
		name, path, body string
	}{
		{"notes", "/notes", validNoteJSON()},
		{"outcomes", "/outcomes", validOutcomeJSON()},
		{"card exchange import", "/exchange", ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			e := newTeamOnlyEnv(t, true)

			rec := doBody(t, e.h, http.MethodPost, tc.path, strings.NewReader(tc.body))

			wantTeamOnly(t, rec)
			if n := len(e.notes.callList()); n != 0 {
				t.Errorf("note recorder calls = %d, want 0", n)
			}
			if n := len(e.outcomes.callList()); n != 0 {
				t.Errorf("outcome recorder calls = %d, want 0", n)
			}
			if n := e.exchange.callCount(); n != 0 {
				t.Errorf("exchange runs = %d, want 0 (nothing imported)", n)
			}
		})
	}
}

// TestTeamOffWritesStillWork checks that the same requests work when team-only is off, so
// the refusal comes from the mode and not from a broken request.
//
// @created-by T027
// @spec FR-021
func TestTeamOffWritesStillWork(t *testing.T) {
	e := newTeamOnlyEnv(t, false)
	e.notes.answer.CardID = 512
	e.outcomes.answer.OutcomeCardID = 402

	if rec := doBody(t, e.h, http.MethodPost, "/notes", strings.NewReader(validNoteJSON())); rec.Code != http.StatusCreated {
		t.Errorf("POST /notes status = %d, want 201 (body %q)", rec.Code, rec.Body.String())
	}
	if rec := doBody(t, e.h, http.MethodPost, "/outcomes", strings.NewReader(validOutcomeJSON())); rec.Code != http.StatusCreated {
		t.Errorf("POST /outcomes status = %d, want 201 (body %q)", rec.Code, rec.Body.String())
	}
	if rec := doBody(t, e.h, http.MethodPost, "/exchange", nil); rec.Code != http.StatusOK {
		t.Errorf("POST /exchange status = %d, want 200 (body %q)", rec.Code, rec.Body.String())
	}
}
