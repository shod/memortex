package app

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/internal/store/storetest"
)

// Tests of the "due" line of the status text and the "due" key of GET /status
// (research.md R10, data-model.md "status"). The line and the key exist only when at least one
// markdown source is enabled. The count is the "overdue" count of all notes, any scope.
//
// The tests check the JSON through a raw map and the text through its lines, so they do not
// depend on the Go type of the field.
//
// @created-by T019
// @spec FR-023
// @spec SC-005

// dueStatusNote is one markdown note of the status tests.
//
// @created-by T019
type dueStatusNote struct {
	path string
	// source is "notes" (personal) or "team-kb" (team).
	source string
	// frontmatter is the frontmatter map of the note; nil means no frontmatter.
	frontmatter map[string]any
	// changedDaysAgo is the age of the last text change.
	changedDaysAgo int
}

// dueStatusDate returns the date that is days from today, as the frontmatter text.
//
// @created-by T019
func dueStatusDate(days int) string {
	return time.Now().AddDate(0, 0, days).Format(time.DateOnly)
}

// dueStatusSeed creates the store in a fresh data folder with two enabled markdown sources,
// "notes" (personal) and "team-kb" (team), and the given notes. It returns the config.
//
// @created-by T019
func dueStatusSeed(t *testing.T, notes []dueStatusNote) config.Config {
	t.Helper()
	cfg := statusConfig(t)
	if err := os.MkdirAll(cfg.DataDir, 0o700); err != nil {
		t.Fatal(err)
	}
	cfg.MarkdownSources = []config.MarkdownSource{
		{Name: "notes", Path: t.TempDir(), Namespace: "personal"},
		{Name: "team-kb", Path: t.TempDir(), Namespace: "work"},
	}

	ctx := t.Context()
	s, err := store.Open(ctx, config.StorePath(cfg.DataDir), store.ReadWrite, storetest.WithInstance())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	if err := prepareMarkdownSources(ctx, s, cfg, mdStatusCheckedAt); err != nil {
		t.Fatalf("prepareMarkdownSources: %v", err)
	}
	rows, err := s.ListSources(ctx)
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]int64{}
	for _, r := range rows {
		ids[r.Name] = r.ID
	}

	now := time.Now().UTC()
	for _, n := range notes {
		srcID := ids[markdownNamePrefix+n.source]
		if srcID == 0 {
			t.Fatalf("no source row for %q", n.source)
		}
		meta := "{}"
		if n.frontmatter != nil {
			b, err := json.Marshal(map[string]any{"frontmatter": n.frontmatter})
			if err != nil {
				t.Fatalf("encode frontmatter of %s: %v", n.path, err)
			}
			meta = string(b)
		}
		_, err := s.ApplyDocUpdate(ctx, store.DocUpdate{
			SourceID: srcID, Path: n.path, Title: n.path, MetaJSON: meta,
			OccurredAt: now.AddDate(0, 0, -n.changedDaysAgo),
			File:       store.SourceFile{SourceID: srcID, Path: n.path, SizeBytes: 64, State: "active", FileHash: "sha256:" + n.path},
			Parts:      []store.DocPart{{Text: "Body of " + n.path, Heading: "Doc", Part: 1, Parts: 1}},
		})
		if err != nil {
			t.Fatalf("ApplyDocUpdate %s: %v", n.path, err)
		}
	}

	// The team-kb folder gets the team scope, as the scope step of the daemon does.
	folders, err := s.ListScopeFolders(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var targets []store.ScopeTarget
	for _, f := range folders {
		if f.SourceID == ids[markdownNamePrefix+"team-kb"] {
			targets = append(targets, store.ScopeTarget{ID: f.ID, Scope: "team", Reason: "bundle"})
		}
	}
	if len(targets) != 1 {
		t.Fatalf("scope folders of team-kb = %d, want 1", len(targets))
	}
	if _, err := s.ApplyScope(ctx, store.ScopeInput{BundleState: "none", Folders: targets}); err != nil {
		t.Fatalf("ApplyScope: %v", err)
	}
	return cfg
}

// dueStatusLineAfterBlock returns the line right after the "Markdown sources:" block and
// whether it exists.
//
// @created-by T019
func dueStatusLineAfterBlock(t *testing.T, text string) (string, bool) {
	t.Helper()
	block, ok := mdStatusBlock(text)
	if !ok {
		t.Fatalf("no \"Markdown sources:\" block in the status text:\n%s", text)
	}
	lines := strings.Split(text, "\n")
	start := slices.IndexFunc(lines, func(l string) bool { return strings.TrimSpace(l) == "Markdown sources:" })
	next := start + len(block)
	if next >= len(lines) {
		return "", false
	}
	return lines[next], true
}

// dueStatusDueLines returns the lines of the text that start with "due:".
//
// @created-by T019
func dueStatusDueLines(text string) []string {
	var out []string
	for _, l := range strings.Split(text, "\n") {
		if strings.HasPrefix(strings.TrimSpace(l), "due:") {
			out = append(out, l)
		}
	}
	return out
}

// dueStatusOverdueNotes returns two overdue notes (one team, one personal), one stalled note
// without a date and one closed note with a past date.
//
// @created-by T019
func dueStatusOverdueNotes() []dueStatusNote {
	return []dueStatusNote{
		{path: "late-team.md", source: "team-kb", frontmatter: map[string]any{"next_action_date": dueStatusDate(-5), "owner": "Anna"}},
		{path: "late-personal.md", source: "notes", frontmatter: map[string]any{"next_action_date": dueStatusDate(-2), "owner": "Boris"}},
		{path: "stalled.md", source: "notes", frontmatter: map[string]any{"owner": "Anna"}, changedDaysAgo: 60},
		{path: "closed.md", source: "notes", frontmatter: map[string]any{"next_action_date": dueStatusDate(-9), "status": "done"}},
	}
}

// TestStatusDueTextLine checks that the status text has the line "due: 2 overdue" right after
// the Markdown block. A stalled note without a date and a closed note are not counted, and a
// team note is (FR-023).
//
// @created-by T019
// @spec FR-023
func TestStatusDueTextLine(t *testing.T) {
	cfg := dueStatusSeed(t, dueStatusOverdueNotes())

	text := statusText(t, cfg)
	if got := dueStatusDueLines(text); len(got) != 1 {
		t.Fatalf("lines with \"due:\" = %q, want exactly one\nfull text:\n%s", got, text)
	}
	line, ok := dueStatusLineAfterBlock(t, text)
	if !ok || line != "due: 2 overdue" {
		t.Errorf("line after the Markdown block = %q (exists: %v), want %q\nfull text:\n%s", line, ok, "due: 2 overdue", text)
	}
}

// TestStatusDueTextZero checks that with no overdue note the line is "due: 0 overdue": the
// line is shown because a markdown source is enabled.
//
// @created-by T019
// @spec FR-023
func TestStatusDueTextZero(t *testing.T) {
	cfg := dueStatusSeed(t, []dueStatusNote{
		{path: "soon.md", source: "notes", frontmatter: map[string]any{"next_action_date": dueStatusDate(3), "owner": "Anna"}},
		{path: "closed.md", source: "notes", frontmatter: map[string]any{"next_action_date": dueStatusDate(-9), "status": "done"}},
		{path: "plain.md", source: "team-kb"},
	})

	text := statusText(t, cfg)
	line, ok := dueStatusLineAfterBlock(t, text)
	if !ok || line != "due: 0 overdue" {
		t.Errorf("line after the Markdown block = %q (exists: %v), want %q\nfull text:\n%s", line, ok, "due: 0 overdue", text)
	}
}

// TestStatusDueAPIKey checks that GET /status has "due":{"overdue":2} for the same store, and
// "due":{"overdue":0} when no note is overdue.
//
// @created-by T019
// @spec FR-023
func TestStatusDueAPIKey(t *testing.T) {
	tests := []struct {
		name  string
		notes []dueStatusNote
		want  float64
	}{
		{"two overdue", dueStatusOverdueNotes(), 2},
		{"none overdue", []dueStatusNote{
			{path: "closed.md", source: "notes", frontmatter: map[string]any{"next_action_date": dueStatusDate(-9), "status": "closed"}},
		}, 0},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			raw := mdStatusAPIJSON(t, dueStatusSeed(t, tc.notes))
			due, ok := raw["due"].(map[string]any)
			if !ok {
				t.Fatalf("due = %#v, want an object", raw["due"])
			}
			if got, present := due["overdue"]; !present || got != tc.want {
				t.Errorf("due.overdue = %#v, want %v (the key must be there even for 0)", got, tc.want)
			}
			if len(due) != 1 {
				t.Errorf("due = %v, want only the overdue key", due)
			}
		})
	}
}

// TestStatusDueAbsentWithoutMarkdownSource checks SC-005 (intent SC-9): with no enabled
// markdown source the text has no "due:" line and the JSON has no "due" key. The store is the
// one of the older status tests, so its text is the output before this feature: the check is
// that nothing about "due" or "overdue" appears in it.
//
// @created-by T019
// @spec SC-005
func TestStatusDueAbsentWithoutMarkdownSource(t *testing.T) {
	cfg := statusConfig(t)
	seedStatusStore(t, cfg)

	text := statusText(t, cfg)
	if got := dueStatusDueLines(text); len(got) != 0 {
		t.Errorf("status text has due lines %q without a markdown source:\n%s", got, text)
	}
	if strings.Contains(text, "overdue") || strings.Contains(text, "Markdown sources") {
		t.Errorf("status text mentions overdue or the Markdown block without a markdown source:\n%s", text)
	}
	if _, present := mdStatusAPIJSON(t, cfg)["due"]; present {
		t.Error("the \"due\" key is present in GET /status without a markdown source")
	}
}

// TestStatusDueAbsentAfterSourceRemoved checks that the line and the key go away when the last
// markdown source is removed from the config, although overdue notes stay in the store.
//
// @created-by T019
// @spec SC-005
func TestStatusDueAbsentAfterSourceRemoved(t *testing.T) {
	cfg := dueStatusSeed(t, dueStatusOverdueNotes())
	withSources := statusText(t, cfg)
	if len(dueStatusDueLines(withSources)) != 1 {
		t.Fatalf("status text with sources has no single due line:\n%s", withSources)
	}

	s, err := store.Open(t.Context(), config.StorePath(cfg.DataDir), store.ReadWrite, storetest.WithInstance())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	cfg.MarkdownSources = nil
	if err := prepareMarkdownSources(t.Context(), s, cfg, mdStatusCheckedAt.Add(time.Hour)); err != nil {
		t.Fatalf("prepareMarkdownSources: %v", err)
	}

	text := statusText(t, cfg)
	if got := dueStatusDueLines(text); len(got) != 0 {
		t.Errorf("status text has due lines %q after all sources were removed:\n%s", got, text)
	}
	if _, present := mdStatusAPIJSON(t, cfg)["due"]; present {
		t.Error("the \"due\" key is present in GET /status after all sources were removed")
	}
}
