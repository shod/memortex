package mcpserver

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/shod/memortex/internal/store"
)

// seedDueToolNotes stores markdown notes through the public store API. The map key is the
// path; the value is the frontmatter of the note.
//
// @created-by T012
func seedDueToolNotes(t *testing.T, st *store.Store, notes map[string]map[string]any) {
	t.Helper()
	ctx := t.Context()
	srcID, err := st.UpsertSource(ctx, store.Source{Kind: "markdown", Name: "notes", Enabled: true})
	if err != nil {
		t.Fatalf("UpsertSource: %v", err)
	}
	for path, fm := range notes {
		meta, err := json.Marshal(map[string]any{"frontmatter": fm})
		if err != nil {
			t.Fatalf("encode frontmatter of %q: %v", path, err)
		}
		sum := sha256.Sum256([]byte(path))
		_, err = st.ApplyDocUpdate(ctx, store.DocUpdate{
			SourceID: srcID, Path: path, Title: "Title of " + path, MetaJSON: string(meta), OccurredAt: dueToday.UTC(),
			File: store.SourceFile{
				SourceID: srcID, Path: path, SizeBytes: 64, State: "active",
				FileHash: "sha256:" + hex.EncodeToString(sum[:]),
			},
			Parts: []store.DocPart{{Text: "Body of " + path, Heading: "Doc > Section A", Part: 1, Parts: 1}},
		})
		if err != nil {
			t.Fatalf("ApplyDocUpdate %q: %v", path, err)
		}
	}
}

// newDueToolEnv seeds two notes (one overdue, one due today) and connects a client whose
// clock is fixed at dueToday.
//
// @created-by T012
func newDueToolEnv(t *testing.T) *aboutMeEnv {
	t.Helper()
	st := newStore(t)
	seedDueToolNotes(t, st, map[string]map[string]any{
		"late.md":  {"owner": "anna", "next_action": "send the draft", "next_action_date": dueDayOffset(-3)},
		"today.md": {"owner": "oleg", "next_action": "write the report", "next_action_date": dueDayOffset(0)},
	})
	cs := connectWith(t, st, WithClock(func() time.Time { return dueToday }))
	return &aboutMeEnv{st: st, cs: cs}
}

// TestListDueRegistered checks that list_due is registered, is in the sorted tool name list,
// and has a description that names deadlines, next actions and what is due.
//
// @created-by T012
// @modified-by T028
// @spec FR-018
func TestListDueRegistered(t *testing.T) {
	e := newDueToolEnv(t)
	res, err := e.cs.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}
	var names []string
	var desc string
	for _, tool := range res.Tools {
		names = append(names, tool.Name)
		if tool.Name == "list_due" {
			desc = tool.Description
		}
	}
	slices.Sort(names)
	if !slices.Contains(names, "list_due") {
		t.Fatalf("list_due is not in the tool list %v", names)
	}
	if !slices.IsSorted(names) || len(names) != 14 {
		t.Errorf("tool names = %v; want 14 sorted names", names)
	}
	lower := strings.ToLower(desc)
	for _, word := range []string{"due", "overdue", "next action", "no change"} {
		if !strings.Contains(lower, word) {
			t.Errorf("description %q does not mention %q", desc, word)
		}
	}
}

// TestListDueDefaultCall checks a call without arguments: the structured DueAnswer and the
// text content.
//
// @created-by T012
// @spec FR-018
// @spec FR-019
func TestListDueDefaultCall(t *testing.T) {
	e := newDueToolEnv(t)
	res := callTool(t, e.cs, "list_due", nil)
	if res.IsError {
		t.Fatalf("list_due returned an error: %s", resultText(t, res))
	}

	var ans DueAnswer
	decodeStructured(t, res, &ans)
	if ans.Today != "2026-11-28" || ans.Days != 7 || ans.Scope != "all" {
		t.Errorf("answer header = today %q days %d scope %q; want 2026-11-28, 7, all", ans.Today, ans.Days, ans.Scope)
	}
	if ans.Total != 2 || ans.Counts.Overdue != 1 || ans.Counts.DueToday != 1 {
		t.Errorf("total %d, counts %+v; want total 2 with 1 overdue and 1 due today", ans.Total, ans.Counts)
	}
	if len(ans.Items) != 2 || ans.Items[0].Path != "late.md" || ans.Items[1].Path != "today.md" {
		t.Fatalf("items = %+v; want late.md then today.md", ans.Items)
	}
	if ans.Items[0].Owner != "anna" || ans.Items[0].NextAction != "send the draft" || ans.Items[0].DaysLate != 3 {
		t.Errorf("first item = %+v", ans.Items[0])
	}

	text := resultText(t, res)
	for _, want := range []string{"OVERDUE 3d", "TODAY", "late.md", "today.md", "owner: anna", "next: send the draft", "Total 2:"} {
		if !strings.Contains(text, want) {
			t.Errorf("text has no %q:\n%s", want, text)
		}
	}
}

// TestListDueInvalidDays checks that days 400 gives a tool error with the text of the
// contract.
//
// @created-by T012
// @spec FR-017
func TestListDueInvalidDays(t *testing.T) {
	e := newDueToolEnv(t)
	res := callTool(t, e.cs, "list_due", map[string]any{"days": 400})
	if !res.IsError {
		t.Fatalf("isError = false; text %q", resultText(t, res))
	}
	if got, want := resultText(t, res), "invalid days: must be 0–365"; got != want {
		t.Errorf("text = %q; want %q", got, want)
	}
}
