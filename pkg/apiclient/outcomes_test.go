package apiclient

import (
	"errors"
	"net/http"
	"reflect"
	"testing"

	"github.com/shod/memortex/pkg/apiproto"
)

// Tests for the RecordOutcome call (POST /outcomes).
//
// They reuse the hand-written httptest server of control_test.go.
//
// @created-by T033
// @spec FR-041, FR-044

func sampleOutcome() apiproto.OutcomeRequest {
	return apiproto.OutcomeRequest{
		Project:   "stargazer",
		Summary:   "Feature 031 done.",
		Decisions: []apiproto.OutcomeDecision{{Text: "Use the emulator", Reason: "no network in CI"}},
		Rejected:  []apiproto.OutcomeRejected{{Option: "mock the SDK", Reason: "too much code"}},
		Problems:  []apiproto.OutcomeProblem{{Problem: "flaky test", Fix: "fixed font"}},
		Tags:      []string{"module:auth"},
	}
}

const sampleOutcomeBody = `{"project":"stargazer","summary":"Feature 031 done.",` +
	`"decisions":[{"text":"Use the emulator","reason":"no network in CI"}],` +
	`"rejected":[{"option":"mock the SDK","reason":"too much code"}],` +
	`"problems":[{"problem":"flaky test","fix":"fixed font"}],"tags":["module:auth"]}`

func TestRecordOutcomeCreated(t *testing.T) {
	tok := testToken(61)
	api := newControlAPI(t, http.StatusCreated, `{"outcome_card_id":402,"decision_card_ids":[403,404],"duplicate":false}`)

	got, err := api.client(tok).RecordOutcome(t.Context(), sampleOutcome())
	if err != nil {
		t.Fatalf("RecordOutcome: %v", err)
	}
	api.check(t, tok, "POST", "/outcomes", sampleOutcomeBody, true)
	want := apiproto.OutcomeAnswer{OutcomeCardID: 402, DecisionCardIDs: []int64{403, 404}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("answer = %+v, want %+v", got, want)
	}
}

func TestRecordOutcomeDuplicate(t *testing.T) {
	api := newControlAPI(t, http.StatusOK, `{"outcome_card_id":402,"decision_card_ids":[403],"duplicate":true}`)

	got, err := api.client(testToken(62)).RecordOutcome(t.Context(), sampleOutcome())
	if err != nil {
		t.Fatalf("RecordOutcome: %v", err)
	}
	if !got.Duplicate || got.OutcomeCardID != 402 || len(got.DecisionCardIDs) != 1 {
		t.Errorf("answer = %+v, want a duplicate with the old ids", got)
	}
}

func TestRecordOutcomeBadRequestHasFields(t *testing.T) {
	api := newControlAPI(t, http.StatusBadRequest,
		`{"error":{"code":"bad_request","message":"invalid outcome","fields":`+
			`[{"name":"project","problem":"is required"},`+
			`{"name":"decisions[3].text","problem":"must be at most 500 characters"}]}}`)

	got, err := api.client(testToken(63)).RecordOutcome(t.Context(), apiproto.OutcomeRequest{})
	if !reflect.DeepEqual(got, apiproto.OutcomeAnswer{}) {
		t.Errorf("answer = %+v, want zero", got)
	}
	var apiErr *apiproto.APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("err = %v, want *apiproto.APIError", err)
	}
	want := []apiproto.FieldProblem{
		{Name: "project", Problem: "is required"},
		{Name: "decisions[3].text", Problem: "must be at most 500 characters"},
	}
	if apiErr.Code != apiproto.CodeBadRequest || !reflect.DeepEqual(apiErr.Fields, want) {
		t.Errorf("api error = %+v, want code bad_request and fields %+v", apiErr, want)
	}
}

func TestRecordOutcomeServerErrorsAreAPIErrors(t *testing.T) {
	cases := []struct {
		name   string
		status int
		code   string
	}{
		{"unavailable", http.StatusServiceUnavailable, apiproto.CodeUnavailable},
		{"too large", http.StatusRequestEntityTooLarge, apiproto.CodeTooLarge},
		{"internal", http.StatusInternalServerError, apiproto.CodeInternal},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			api := newControlAPI(t, tc.status, `{"error":{"code":"`+tc.code+`","message":"x"}}`)
			_, err := api.client(testToken(64)).RecordOutcome(t.Context(), sampleOutcome())
			var apiErr *apiproto.APIError
			if !errors.As(err, &apiErr) || apiErr.Code != tc.code {
				t.Errorf("err = %v, want *apiproto.APIError with code %s", err, tc.code)
			}
		})
	}
}
