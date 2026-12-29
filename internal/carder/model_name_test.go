package carder

import (
	"database/sql"
	"testing"
)

// @created-by T011
// @spec FR-011 FR-017

// namerProvider is a fake provider that records another model name than the
// llm.model setting.
type namerProvider struct{ *fakeProvider }

func (namerProvider) ModelName(string) string { return "own-model" }

// TestFailedCallRecordsModelOfProvider checks the model of the llm_calls row and
// of the carder state after a failed and a limited call. A provider without
// ModelName keeps the setting value (FR-017).
func TestFailedCallRecordsModelOfProvider(t *testing.T) {
	tests := []struct {
		provider string
		namer    bool
		want     string
	}{
		{"claude-cli", false, "haiku"},
		{"anthropic-api", false, "haiku"},
		{"codex-cli", true, "own-model"},
	}
	errs := map[string]error{"error": &CallError{Kind: "exit", SafeMsg: "failed"}, "limit": &LimitError{}}
	for _, tc := range tests {
		for outcome, callErr := range errs {
			t.Run(tc.provider+" "+outcome, func(t *testing.T) {
				r := newRetryFix(t)
				r.seed()
				r.prov.name = tc.provider
				r.prov.pushErr(callErr)
				var p Provider = r.prov
				if tc.namer {
					p = namerProvider{r.prov}
				}
				r.run(New(r.st, p, WithClock(r.clock)))

				db, err := sql.Open("sqlite", r.dbPath+"?_pragma=busy_timeout(5000)")
				if err != nil {
					t.Fatalf("open llm_calls reader: %v", err)
				}
				defer func() { _ = db.Close() }()
				var model string
				if err := db.QueryRowContext(t.Context(), `SELECT model FROM llm_calls`).Scan(&model); err != nil {
					t.Fatalf("query llm_calls: %v", err)
				}
				if model != tc.want {
					t.Errorf("llm_calls.model = %q, want %q", model, tc.want)
				}
				status, err := r.st.CarderStatus(t.Context(), "")
				if err != nil {
					t.Fatalf("CarderStatus: %v", err)
				}
				if status.State.Model != tc.want {
					t.Errorf("state model = %q, want %q", status.State.Model, tc.want)
				}
			})
		}
	}
}
