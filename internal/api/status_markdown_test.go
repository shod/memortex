package api

import (
	"encoding/json"
	"net/http"
	"reflect"
	"testing"
	"time"

	"github.com/shod/memortex/pkg/apiproto"
)

// mdStatus is the answer of the status source of the markdown tests: two sources, one with
// a warning and one without, as in contracts/status-search-mcp.md.
func mdStatus() apiproto.Status {
	checked := apiproto.Time{Time: time.Date(2026, 11, 28, 14, 2, 11, 0, time.UTC)}
	return apiproto.Status{
		State:    "running",
		Warnings: []apiproto.WarningDTO{},
		Markdown: []apiproto.MarkdownSourceStatus{
			{
				Name: "notes", Root: `C:\Notes`, Scope: "personal",
				Files: 412, Skipped: 3, Errors: 1, StaleCards: 5, LastCheckAt: &checked,
				Warnings: []apiproto.MarkdownWarning{{Kind: "md_frontmatter", Message: "guides/setup.md:3:7: mapping values are not allowed here"}},
			},
			{
				Name: "team-kb", Root: "~/src/team-kb", Scope: "team",
				Files: 128, Skipped: 0, Errors: 0, StaleCards: 0, Warnings: []apiproto.MarkdownWarning{},
			},
		},
	}
}

// statusObject sends GET /status and decodes the answer as a raw JSON object.
func statusObject(t *testing.T, st apiproto.Status) map[string]any {
	t.Helper()
	rec := getStatus(t, fakeStatus{status: st})
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body %q)", rec.Code, rec.Body.String())
	}
	var raw map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil {
		t.Fatalf("body is not JSON: %v (body %q)", err, rec.Body.String())
	}
	return raw
}

// TestStatusMarkdownField checks that GET /status carries the "markdown" array with the
// fields and names of contracts/status-search-mcp.md.
//
// @created-by T045
// @spec FR-029
func TestStatusMarkdownField(t *testing.T) {
	raw := statusObject(t, mdStatus())

	list, ok := raw["markdown"].([]any)
	if !ok || len(list) != 2 {
		t.Fatalf("markdown = %#v, want an array of 2 sources", raw["markdown"])
	}
	notes, ok := list[0].(map[string]any)
	if !ok {
		t.Fatalf("markdown[0] = %#v, want an object", list[0])
	}
	want := map[string]any{
		"name": "notes", "root": `C:\Notes`, "scope": "personal",
		"files": float64(412), "skipped": float64(3), "errors": float64(1), "stale_cards": float64(5),
		"last_check_at": "2026-11-28T14:02:11Z",
		"warnings": []any{
			map[string]any{"kind": "md_frontmatter", "message": "guides/setup.md:3:7: mapping values are not allowed here"},
		},
	}
	if !reflect.DeepEqual(notes, want) {
		t.Errorf("markdown[0] = %#v\nwant %#v", notes, want)
	}

	team, ok := list[1].(map[string]any)
	if !ok {
		t.Fatalf("markdown[1] = %#v, want an object", list[1])
	}
	for k, w := range map[string]any{
		"name": "team-kb", "scope": "team", "files": float64(128), "skipped": float64(0), "errors": float64(0), "stale_cards": float64(0),
	} {
		if got := team[k]; got != w {
			t.Errorf("markdown[1].%s = %#v, want %#v", k, got, w)
		}
	}
	if w, ok := team["warnings"].([]any); !ok || len(w) != 0 {
		t.Errorf("markdown[1].warnings = %#v, want an empty array (not null)", team["warnings"])
	}
}

// TestStatusMarkdownFieldAbsentWithoutSources checks SC-009: with no markdown source the
// answer has no "markdown" key, so old and new clients see the same shape as before.
//
// @created-by T045
// @spec FR-029
func TestStatusMarkdownFieldAbsentWithoutSources(t *testing.T) {
	for name, st := range map[string]apiproto.Status{
		"nil":   {State: "running", Warnings: []apiproto.WarningDTO{}},
		"empty": {State: "running", Warnings: []apiproto.WarningDTO{}, Markdown: []apiproto.MarkdownSourceStatus{}},
	} {
		t.Run(name, func(t *testing.T) {
			if raw := statusObject(t, st); raw["markdown"] != nil {
				t.Errorf("markdown = %#v, want the key absent", raw["markdown"])
			}
		})
	}
}

// TestStatusMarkdownRoundTrip checks that the new field decodes back into the same value, and
// that an old answer without the field decodes with no markdown source (older clients and
// daemons stay compatible).
//
// @created-by T045
// @spec FR-029
func TestStatusMarkdownRoundTrip(t *testing.T) {
	rec := getStatus(t, fakeStatus{status: mdStatus()})
	var got apiproto.Status
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if want := mdStatus().Markdown; !reflect.DeepEqual(got.Markdown, want) {
		t.Errorf("Markdown = %#v, want %#v", got.Markdown, want)
	}

	var old apiproto.Status
	if err := json.Unmarshal([]byte(`{"state":"running","warnings":[]}`), &old); err != nil {
		t.Fatalf("decode old answer: %v", err)
	}
	if len(old.Markdown) != 0 {
		t.Errorf("Markdown of an old answer = %#v, want none", old.Markdown)
	}
}
