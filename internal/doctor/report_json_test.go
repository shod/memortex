package doctor

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"testing"
)

// renderJSON runs WriteJSON into a buffer and fails the test on an error.
//
// @created-by T020
func renderJSON(t *testing.T, r Report) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := WriteJSON(&buf, r); err != nil {
		t.Fatalf("WriteJSON returned an error: %v", err)
	}
	return buf.Bytes()
}

// @created-by T020
func TestWriteJSONShape(t *testing.T) {
	out := renderJSON(t, sampleReport())

	var doc map[string]json.RawMessage
	if err := json.Unmarshal(out, &doc); err != nil {
		t.Fatalf("output is not one JSON document: %v\n%s", err, out)
	}
	for _, key := range []string{"version", "results", "summary", "exit_code"} {
		if _, ok := doc[key]; !ok {
			t.Errorf("top-level key %q is missing", key)
		}
	}

	var results []map[string]any
	if err := json.Unmarshal(doc["results"], &results); err != nil {
		t.Fatalf("results is not an array of objects: %v", err)
	}
	for i, res := range results {
		for _, key := range []string{"id", "name", "status", "message", "hint", "duration_ms"} {
			if _, ok := res[key]; !ok {
				t.Errorf("results[%d] has no key %q", i, key)
			}
		}
	}
}

// @created-by T020
func TestWriteJSONStableIDsAndOneEntryPerCheck(t *testing.T) {
	rep := sampleReport()
	out := renderJSON(t, rep)

	var got Report
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(got.Results) != len(rep.Results) {
		t.Fatalf("got %d entries, want %d", len(got.Results), len(rep.Results))
	}
	for i, want := range rep.Results {
		if got.Results[i].ID != want.ID {
			t.Errorf("results[%d].id = %q, want %q", i, got.Results[i].ID, want.ID)
		}
		if got.Results[i].Status != want.Status {
			t.Errorf("results[%d].status = %q, want %q", i, got.Results[i].Status, want.Status)
		}
	}
}

// @created-by T020
func TestWriteJSONSummaryAndExitCode(t *testing.T) {
	out := renderJSON(t, sampleReport())

	var got Report
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if want := (Summary{OK: 1, Warn: 1, Fail: 1, Skip: 1}); got.Summary != want {
		t.Errorf("summary = %+v, want %+v", got.Summary, want)
	}
	if got.ExitCode != 1 {
		t.Errorf("exit_code = %d, want 1", got.ExitCode)
	}
	if got.Version != "0.2.0" {
		t.Errorf("version = %q, want 0.2.0", got.Version)
	}
}

// @created-by T020
func TestWriteJSONMasksSecrets(t *testing.T) {
	// Built at run time from parts, so no secret scanner flags this file.
	anthropic := "sk-" + "ant-" + strings.Repeat("aB3dE5fG7h", 3)
	github := "ghp_" + strings.Repeat("Ab1Cd2Ef3G", 3) + "Ab1Cd2"
	r := Report{
		Version: "0.2.0",
		Results: []Result{
			{
				ID: "a", Name: "mcp entry", Status: StatusFail,
				Message: "key " + anthropic + " rejected",
				Hint:    "token " + github + " must be replaced",
			},
		},
		Summary:  Summary{Fail: 1},
		ExitCode: 1,
	}
	out := string(renderJSON(t, r))
	for _, secret := range []string{anthropic, github} {
		if strings.Contains(out, secret) {
			t.Errorf("secret %q appears in the JSON:\n%s", secret, out)
		}
	}
	for _, marker := range []string{"[REDACTED:anthropic_key]", "[REDACTED:github_token]"} {
		if !strings.Contains(out, marker) {
			t.Errorf("masked form %q is missing in:\n%s", marker, out)
		}
	}
}

// @created-by T020
func TestWriteJSONGolden(t *testing.T) {
	want, err := os.ReadFile("testdata/report.golden.json")
	if err != nil {
		t.Fatalf("read golden file: %v", err)
	}
	got := renderJSON(t, sampleReport())
	if !bytes.Equal(bytes.TrimSpace(got), bytes.TrimSpace(want)) {
		t.Errorf("output differs from testdata/report.golden.json\ngot:\n%s\nwant:\n%s", got, want)
	}
}
