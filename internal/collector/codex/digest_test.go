package codex

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

// @created-by T028
// @spec FR-016 FR-017

// nightDigest syncs the codex_run_night fixture and returns its only segment.
func nightDigest(t *testing.T) (text, statsJSON, kind string) {
	t.Helper()
	e := newE2EEnv(t, "")
	e.lowThresholds()
	e.putFixture("2026/11/27", uuid(4), "codex_run_night.jsonl")
	e.sync()

	segs := e.segments(e.item(uuid(4)))
	if len(segs) != 1 {
		t.Fatalf("segments = %d, want exactly 1", len(segs))
	}
	return segs[0].Text, segs[0].StatsJSON, segs[0].Kind
}

// The night run gives one run segment with a digest of at most 12 000
// characters, equal to the golden file (US4, SC-004).
func TestRunNightDigestGolden(t *testing.T) {
	text, _, kind := nightDigest(t)
	if kind != "run" {
		t.Errorf("kind = %q, want run", kind)
	}
	if n := utf8.RuneCountInString(text); n == 0 || n > 12000 {
		t.Errorf("digest has %d characters, want 1..12000", n)
	}
	name := "codex_run_night.digest.golden"
	path := filepath.Join(fixtureTestdata, name)
	if *update {
		writeFixture(t, name, []byte(text))
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("golden file %s is missing (%v): run with -update after T029 and review the file", path, err)
	}
	if string(want) != text {
		t.Errorf("digest differs from %s (run with -update to rewrite, then review the diff):\n%s", path, text)
	}
}

// The stats of the night run: counts and the first and last plan state.
func TestRunNightDigestStats(t *testing.T) {
	_, statsJSON, _ := nightDigest(t)
	var stats struct {
		ToolCalls    int    `json:"tool_calls"`
		FilesChanged int    `json:"files_changed"`
		Commits      int    `json:"commits"`
		Errors       int    `json:"errors"`
		TodoFirst    string `json:"todo_first"`
		TodoLast     string `json:"todo_last"`
	}
	if err := json.Unmarshal([]byte(statsJSON), &stats); err != nil {
		t.Fatalf("stats_json %q: %v", statsJSON, err)
	}
	if stats.ToolCalls != 300 || stats.Commits != 3 || stats.Errors != 5 {
		t.Errorf("stats = %+v, want tool_calls=300 commits=3 errors=5", stats)
	}
	// 6 file paths: 4 are edits (counted), 2 are deletes (not counted by the engine)
	if stats.FilesChanged != 4 {
		t.Errorf("files_changed = %d, want 4", stats.FilesChanged)
	}
	// plan updates: 0 of 3 steps done at the start, 3 of 3 at the end
	if stats.TodoFirst != "0/3" || stats.TodoLast != "3/3" {
		t.Errorf("todo_first/todo_last = %q/%q, want 0/3 and 3/3", stats.TodoFirst, stats.TodoLast)
	}
}

// The three commit messages and the five failed attempts are in the digest.
func TestRunNightDigestHasCommitsAndErrors(t *testing.T) {
	text, _, _ := nightDigest(t)
	for _, m := range []string{
		"feat: add the parser", "feat: add the writer", "docs: update the notes",
		"pkg020: build failed", "pkg060: build failed", "pkg130: build failed",
		"pkg180: build failed", "pkg250: build failed",
	} {
		if !strings.Contains(text, m) {
			t.Errorf("digest does not contain %q", m)
		}
	}
}

// The digest groups the changed files by folder and holds no file body.
func TestRunNightDigestGroupsFilesByFolder(t *testing.T) {
	text, _, _ := nightDigest(t)
	if !strings.Contains(text, "FILES CHANGED (4): internal/parser (2), docs (1), internal/writer (1)") {
		t.Errorf("digest has no files block grouped by folder:\n%s", text)
	}
	for _, body := range []string{"package parser", "-old"} {
		if strings.Contains(text, body) {
			t.Errorf("digest holds file content %q", body)
		}
	}
}
