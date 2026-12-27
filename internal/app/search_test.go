package app

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	_ "modernc.org/sqlite" // pure-Go SQLite driver, to set items.stale_at directly

	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/search"
	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/internal/store/storetest"
)

// Tests of the "search" command (contracts/cli.md "search").
//
// Date flags: --since D means From = D 00:00 UTC; --until D includes the whole
// day D, so To = (D + 1 day) 00:00 UTC, exclusive.
//
// @created-by T048
// @spec FR-005

type searchFixtureCard struct {
	Key        string   `json:"key"`
	Project    string   `json:"project"`
	Type       string   `json:"type"`
	Title      string   `json:"title"`
	Summary    string   `json:"summary"`
	Keywords   string   `json:"keywords"`
	Questions  string   `json:"questions"`
	Atoms      []string `json:"atoms"`
	Importance int      `json:"importance"`
	Pinned     bool     `json:"pinned"`
	AgeDays    float64  `json:"age_days"`
}

// searchEnv is a data folder with a seeded store.
type searchEnv struct {
	dataDir string
	now     time.Time
	byKey   map[string]store.Card
}

// seedSearchEnv writes the cards of the search fixture (occurred_at = now minus
// age_days) plus one card of the "work" namespace into memortex.db of a temp data
// folder. The store is closed before it returns.
func seedSearchEnv(t *testing.T) searchEnv {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "search", "testdata", "cards.json"))
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	var fx struct {
		Cards []searchFixtureCard `json:"cards"`
	}
	if err := json.Unmarshal(data, &fx); err != nil {
		t.Fatalf("parse fixture: %v", err)
	}
	now := time.Now().UTC().Truncate(time.Second)
	dataDir := t.TempDir()
	s, err := store.Open(t.Context(), config.StorePath(dataDir), store.ReadWrite, storetest.WithInstance())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer func() { _ = s.Close() }()

	cards := make([]store.Card, 0, len(fx.Cards)+1)
	slugs := make([]string, 0, len(fx.Cards)+1)
	for _, fc := range fx.Cards {
		atoms, err := json.Marshal(fc.Atoms)
		if err != nil {
			t.Fatal(err)
		}
		cards = append(cards, store.Card{
			Type: fc.Type, Title: fc.Title, Summary: fc.Summary, Keywords: fc.Keywords,
			Questions: fc.Questions, AtomsJSON: string(atoms), AtomsText: strings.Join(fc.Atoms, "\n"),
			Importance: fc.Importance, Pinned: fc.Pinned,
			OccurredAt: now.Add(-time.Duration(fc.AgeDays * 24 * float64(time.Hour))),
			Model:      "test-model", PromptVersion: 1,
		})
		slugs = append(slugs, fc.Project)
	}
	cards = append(cards, store.Card{
		Namespace: "work", Type: "note", Title: "nginx work namespace card", Summary: "nginx in the work namespace",
		AtomsJSON: "[]", Importance: 2, OccurredAt: now.Add(-5 * 24 * time.Hour), Model: "test-model", PromptVersion: 1,
	})
	slugs = append(slugs, "infra")
	stored := storetest.SeedCards(t, s, cards, slugs...)

	byKey := map[string]store.Card{}
	for i, fc := range fx.Cards {
		byKey[fc.Key] = stored[i]
	}
	return searchEnv{dataDir: dataDir, now: now, byKey: byKey}
}

// run calls Main with MEMORTEX_DATA_DIR set to the data folder.
func (e searchEnv) run(args ...string) (code int, stdout, stderr string) {
	return runSearchIn(e.dataDir, args...)
}

func runSearchIn(dataDir string, args ...string) (code int, stdout, stderr string) {
	// The base folders point at an empty temp folder, so no real config file is read.
	base := filepath.Join(filepath.Dir(dataDir), "cfg-base")
	env := func(key string) string {
		switch key {
		case "MEMORTEX_DATA_DIR":
			return dataDir
		case "APPDATA", "LOCALAPPDATA", "XDG_CONFIG_HOME", "XDG_DATA_HOME":
			return base
		}
		return ""
	}
	var out, errOut bytes.Buffer
	code = Main(append([]string{"search"}, args...), &out, &errOut, env)
	return code, out.String(), errOut.String()
}

// direct runs the search library on the same store, as the expected value.
func (e searchEnv) direct(t *testing.T, q search.Query) []search.Result {
	t.Helper()
	s, err := store.Open(t.Context(), config.StorePath(e.dataDir), store.ReadOnly)
	if err != nil {
		t.Fatalf("open store read-only: %v", err)
	}
	defer func() { _ = s.Close() }()
	res, err := search.New(s).Search(context.Background(), q)
	if err != nil {
		t.Fatalf("direct search: %v", err)
	}
	return res
}

func day(t time.Time) string { return t.UTC().Format("2006-01-02") }

func mustDay(t *testing.T, s string) time.Time {
	t.Helper()
	d, err := time.Parse("2006-01-02", s)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

var textRow = regexp.MustCompile(`^\s*(\d+)\s{2}(\d+\.\d{4})\s{2}#(\d+)\s{2}(\S+)\s{2}(\S+)\s{2}(\d{4}-\d{2}-\d{2})\s{2}(.+)$`)

type jsonRow struct {
	Rank       int     `json:"rank"`
	Score      float64 `json:"score"`
	CardID     int64   `json:"card_id"`
	Title      string  `json:"title"`
	Summary    string  `json:"summary"`
	Type       string  `json:"type"`
	Project    string  `json:"project"`
	OccurredAt string  `json:"occurred_at"`
}

func parseJSONRows(t *testing.T, out string) []jsonRow {
	t.Helper()
	var rows []jsonRow
	if err := json.Unmarshal([]byte(out), &rows); err != nil {
		t.Fatalf("stdout is not a JSON list: %v\n%s", err, out)
	}
	return rows
}

func rowIDs(rows []jsonRow) []int64 {
	out := make([]int64, 0, len(rows))
	for _, r := range rows {
		out = append(out, r.CardID)
	}
	return out
}

func resultIDs(res []search.Result) []int64 {
	out := make([]int64, 0, len(res))
	for _, r := range res {
		out = append(out, r.CardID)
	}
	return out
}

func equalIDs(a, b []int64) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestSearchCommandTextRows(t *testing.T) {
	e := seedSearchEnv(t)
	want := e.direct(t, search.Query{Text: "nginx"})
	if len(want) == 0 {
		t.Fatal("fixture error: no results for nginx")
	}

	code, stdout, stderr := e.run("nginx")
	if code != ExitOK {
		t.Fatalf("exit = %d, want 0; stderr: %s", code, stderr)
	}
	lines := strings.Split(strings.TrimRight(stdout, "\n"), "\n")
	if len(lines) != len(want) {
		t.Fatalf("got %d rows, want %d:\n%s", len(lines), len(want), stdout)
	}
	for i, line := range lines {
		m := textRow.FindStringSubmatch(line)
		if m == nil {
			t.Fatalf("row %d does not match the row format: %q", i+1, line)
		}
		if rank, _ := strconv.Atoi(m[1]); rank != i+1 {
			t.Errorf("row %d: rank = %s", i+1, m[1])
		}
		score, _ := strconv.ParseFloat(m[2], 64)
		if math.Abs(score-want[i].Score) > 0.001 {
			t.Errorf("row %d: score = %v, want about %v", i+1, score, want[i].Score)
		}
		if id, _ := strconv.ParseInt(m[3], 10, 64); id != want[i].CardID {
			t.Errorf("row %d: card id = %s, want #%d", i+1, m[3], want[i].CardID)
		}
		if m[4] != want[i].Type {
			t.Errorf("row %d: type = %s, want %s", i+1, m[4], want[i].Type)
		}
		if m[5] != want[i].Project {
			t.Errorf("row %d: project = %s, want %s", i+1, m[5], want[i].Project)
		}
		if m[6] != day(want[i].OccurredAt) {
			t.Errorf("row %d: date = %s, want %s", i+1, m[6], day(want[i].OccurredAt))
		}
		if m[7] != want[i].Title {
			t.Errorf("row %d: title = %q, want %q", i+1, m[7], want[i].Title)
		}
	}
}

func TestSearchCommandJSON(t *testing.T) {
	e := seedSearchEnv(t)
	want := e.direct(t, search.Query{Text: "nginx"})

	code, stdout, stderr := e.run("--json", "nginx")
	if code != ExitOK {
		t.Fatalf("exit = %d, want 0; stderr: %s", code, stderr)
	}

	var raw []map[string]any
	if err := json.Unmarshal([]byte(stdout), &raw); err != nil {
		t.Fatalf("stdout is not a JSON list: %v\n%s", err, stdout)
	}
	wantKeys := []string{"card_id", "occurred_at", "project", "rank", "scope", "score", "summary", "title", "type"}
	for i, obj := range raw {
		keys := make([]string, 0, len(obj))
		for k := range obj {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		if strings.Join(keys, ",") != strings.Join(wantKeys, ",") {
			t.Errorf("row %d: fields = %v, want %v", i+1, keys, wantKeys)
		}
	}

	rows := parseJSONRows(t, stdout)
	if len(rows) != len(want) {
		t.Fatalf("got %d rows, want %d", len(rows), len(want))
	}
	for i, r := range rows {
		w := want[i]
		if r.Rank != i+1 || r.CardID != w.CardID || r.Title != w.Title || r.Summary != w.Summary ||
			r.Type != w.Type || r.Project != w.Project {
			t.Errorf("row %d = %+v, want card %+v", i+1, r, w)
		}
		if math.Abs(r.Score-w.Score) > 0.001 {
			t.Errorf("row %d: score = %v, want about %v", i+1, r.Score, w.Score)
		}
		at, err := time.Parse(time.RFC3339, r.OccurredAt)
		if err != nil || !at.Equal(w.OccurredAt) {
			t.Errorf("row %d: occurred_at = %q, want %s (err %v)", i+1, r.OccurredAt, w.OccurredAt.Format(time.RFC3339), err)
		}
	}
}

func TestSearchCommandNoResultsJSONIsEmptyList(t *testing.T) {
	e := seedSearchEnv(t)
	code, stdout, stderr := e.run("--json", "zzzqqqxxx")
	if code != ExitOK {
		t.Fatalf("exit = %d, want 0; stderr: %s", code, stderr)
	}
	if rows := parseJSONRows(t, stdout); len(rows) != 0 {
		t.Errorf("got %d rows, want 0", len(rows))
	}
}

func TestSearchCommandQueryIsJoinedArguments(t *testing.T) {
	e := seedSearchEnv(t)
	want := e.direct(t, search.Query{Text: "nginx note"})
	code, stdout, stderr := e.run("--json", "nginx", "note")
	if code != ExitOK {
		t.Fatalf("exit = %d, want 0; stderr: %s", code, stderr)
	}
	if got := rowIDs(parseJSONRows(t, stdout)); !equalIDs(got, resultIDs(want)) {
		t.Errorf("ids = %v, want %v", got, resultIDs(want))
	}
}

func TestSearchCommandFilters(t *testing.T) {
	e := seedSearchEnv(t)
	nginx04 := e.byKey["nginx-04"] // 100 days old
	d04 := day(nginx04.OccurredAt)
	d03 := day(e.byKey["nginx-03"].OccurredAt)
	from04 := mustDay(t, d04)

	tests := []struct {
		name string
		args []string
		q    search.Query
	}{
		{"project", []string{"--project", "infra"}, search.Query{Project: "infra"}},
		{"type", []string{"--type", "note"}, search.Query{Type: "note"}},
		{"namespace", []string{"--namespace", "work"}, search.Query{Namespace: "work"}},
		{"limit", []string{"--limit", "3"}, search.Query{Limit: 3}},
		{"since", []string{"--since", d04}, search.Query{From: from04}},
		{"until is inclusive", []string{"--until", d03}, search.Query{To: mustDay(t, d03).AddDate(0, 0, 1)}},
		{"since and until", []string{"--since", d04, "--until", d04}, search.Query{From: from04, To: from04.AddDate(0, 0, 1)}},
		{"all", []string{"--project", "infra", "--type", "note", "--limit", "2", "--since", d04}, search.Query{Project: "infra", Type: "note", Limit: 2, From: from04}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			tc.q.Text = "nginx"
			want := e.direct(t, tc.q)
			if len(want) == 0 {
				t.Fatal("fixture error: the filter matches nothing, the test proves nothing")
			}
			args := append(append([]string{"--json"}, tc.args...), "nginx")
			code, stdout, stderr := e.run(args...)
			if code != ExitOK {
				t.Fatalf("exit = %d, want 0; stderr: %s", code, stderr)
			}
			if got := rowIDs(parseJSONRows(t, stdout)); !equalIDs(got, resultIDs(want)) {
				t.Errorf("ids = %v, want %v", got, resultIDs(want))
			}
		})
	}

	t.Run("since and until on one day is exactly that day", func(t *testing.T) {
		code, stdout, stderr := e.run("--json", "--since", d04, "--until", d04, "nginx")
		if code != ExitOK {
			t.Fatalf("exit = %d, want 0; stderr: %s", code, stderr)
		}
		if got := rowIDs(parseJSONRows(t, stdout)); !equalIDs(got, []int64{nginx04.ID}) {
			t.Errorf("ids = %v, want [%d]", got, nginx04.ID)
		}
	})

	t.Run("default namespace is personal", func(t *testing.T) {
		_, stdout, _ := e.run("--json", "nginx")
		for _, r := range parseJSONRows(t, stdout) {
			if r.Title == "nginx work namespace card" {
				t.Error("a card of the work namespace is in the default result")
			}
		}
	})
}

func TestSearchCommandUsageErrors(t *testing.T) {
	e := seedSearchEnv(t)
	tests := []struct {
		name string
		args []string
	}{
		{"no query", nil},
		{"only flags", []string{"--json"}},
		{"blank query", []string{" "}},
		{"bad since", []string{"--since", "03-11-2026", "nginx"}},
		{"bad until", []string{"--until", "tomorrow", "nginx"}},
		{"impossible date", []string{"--since", "2026-13-40", "nginx"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			code, stdout, stderr := e.run(tc.args...)
			if code != ExitUsage {
				t.Errorf("exit = %d, want %d; stdout: %q", code, ExitUsage, stdout)
			}
			if stdout != "" {
				t.Errorf("stdout = %q, want empty", stdout)
			}
			if strings.TrimSpace(stderr) == "" {
				t.Error("stderr is empty, want a usage message")
			}
		})
	}
}

func TestSearchCommandMissingStore(t *testing.T) {
	dataDir := filepath.Join(t.TempDir(), "data")
	code, stdout, stderr := runSearchIn(dataDir, "nginx")
	if code != ExitFailure {
		t.Errorf("exit = %d, want %d", code, ExitFailure)
	}
	if stdout != "" {
		t.Errorf("stdout = %q, want empty", stdout)
	}
	want := "store not found: " + config.StorePath(dataDir)
	if !strings.Contains(stderr, want) {
		t.Errorf("stderr = %q, want it to contain %q", stderr, want)
	}
	if _, err := os.Stat(dataDir); !os.IsNotExist(err) {
		t.Errorf("data folder was created (stat err: %v)", err)
	}
}

func TestSearchCommandStoreOpenedReadOnly(t *testing.T) {
	e := seedSearchEnv(t)
	path := config.StorePath(e.dataDir)

	// A writer stays open on the same file while the command runs.
	w, err := store.Open(t.Context(), path, store.ReadWrite, storetest.WithInstance())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = w.Close() }()

	snapshot := func() ([sha256.Size]byte, int64, time.Time) {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		fi, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		return sha256.Sum256(data), fi.Size(), fi.ModTime()
	}
	hashBefore, sizeBefore, mtimeBefore := snapshot()

	code, stdout, stderr := e.run("--json", "nginx")
	if code != ExitOK {
		t.Fatalf("exit = %d with a writer open, want 0; stderr: %s", code, stderr)
	}
	if len(parseJSONRows(t, stdout)) == 0 {
		t.Error("no results while a writer is open")
	}

	hashAfter, sizeAfter, mtimeAfter := snapshot()
	if hashBefore != hashAfter || sizeBefore != sizeAfter || !mtimeBefore.Equal(mtimeAfter) {
		t.Errorf("memortex.db changed during search: size %d -> %d, mtime %s -> %s",
			sizeBefore, sizeAfter, mtimeBefore, mtimeAfter)
	}
}

// linkSearchCards adds links to the store of the data folder.
func (e searchEnv) linkSearchCards(t *testing.T, links []store.CardLink) {
	t.Helper()
	s, err := store.Open(t.Context(), config.StorePath(e.dataDir), store.ReadWrite, storetest.WithInstance())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer func() { _ = s.Close() }()
	for _, l := range links {
		if err := s.UpsertCardLink(t.Context(), l); err != nil {
			t.Fatalf("UpsertCardLink: %v", err)
		}
	}
}

// TestSearchCommandShowsMarks checks the mark lines in the text output, the
// mark fields in --json, and that cards without marks print as before (FR-010).
//
// @created-by T021
// @spec FR-009
// @spec FR-010
func TestSearchCommandShowsMarks(t *testing.T) {
	e := seedSearchEnv(t)
	want := e.direct(t, search.Query{Text: "nginx"})
	if len(want) < 3 {
		t.Fatalf("fixture error: %d results for nginx, want at least 3", len(want))
	}
	a, b, c := want[0].CardID, want[1].CardID, want[2].CardID
	_, plainText, _ := e.run("nginx")
	_, plainJSON, _ := e.run("--json", "nginx")

	e.linkSearchCards(t, []store.CardLink{
		{SrcCardID: a, DstCardID: b, Relation: "supersedes"},
		{SrcCardID: a, DstCardID: c, Relation: "conflicts"},
		{SrcCardID: c, DstCardID: a, Relation: "conflicts"},
	})

	code, text, stderr := e.run("nginx")
	if code != ExitOK {
		t.Fatalf("exit = %d; stderr: %s", code, stderr)
	}
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	wantLines := map[string]bool{
		"   Superseded by #" + strconv.FormatInt(a, 10):  false,
		"   Conflicts with #" + strconv.FormatInt(c, 10): false,
		"   Conflicts with #" + strconv.FormatInt(a, 10): false,
	}
	for _, l := range lines {
		if _, ok := wantLines[l]; ok {
			wantLines[l] = true
		}
	}
	for l, seen := range wantLines {
		if !seen {
			t.Errorf("text lacks the line %q:\n%s", l, text)
		}
	}
	// Without the mark lines the text is the same as before the links.
	var rows []string
	for _, l := range lines {
		if !strings.HasPrefix(l, "   ") {
			rows = append(rows, l)
		}
	}
	if strings.Join(rows, "\n")+"\n" != plainText {
		t.Errorf("rows changed by the marks:\n%s\nwant:\n%s", strings.Join(rows, "\n"), plainText)
	}

	_, js, _ := e.run("--json", "nginx")
	got := map[int64]map[string]any{}
	var raw []map[string]any
	if err := json.Unmarshal([]byte(js), &raw); err != nil {
		t.Fatalf("stdout is not a JSON list: %v\n%s", err, js)
	}
	for _, obj := range raw {
		got[int64(obj["card_id"].(float64))] = obj
	}
	if v, _ := got[b]["superseded_by"].([]any); len(v) != 1 || int64(v[0].(float64)) != a {
		t.Errorf("card %d superseded_by = %v; want [%d]", b, got[b]["superseded_by"], a)
	}
	if v, _ := got[a]["conflicts_with"].([]any); len(v) != 1 || int64(v[0].(float64)) != c {
		t.Errorf("card %d conflicts_with = %v; want [%d]", a, got[a]["conflicts_with"], c)
	}
	for _, obj := range raw {
		id := int64(obj["card_id"].(float64))
		if id == a || id == b || id == c {
			continue
		}
		if _, ok := obj["superseded_by"]; ok {
			t.Errorf("card %d has superseded_by without marks", id)
		}
		if _, ok := obj["conflicts_with"]; ok {
			t.Errorf("card %d has conflicts_with without marks", id)
		}
	}
	if plainJSON == "" || strings.Contains(plainJSON, "superseded_by") {
		t.Errorf("baseline JSON is wrong: %s", plainJSON)
	}
}

// markSearchCard adds three wrong and one useful mark to a card of the data folder.
func (e searchEnv) markSearchCard(t *testing.T, id int64) {
	t.Helper()
	s, err := store.Open(t.Context(), config.StorePath(e.dataDir), store.ReadWrite, storetest.WithInstance())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer func() { _ = s.Close() }()
	for i, verdict := range []string{"wrong", "wrong", "wrong", "useful"} {
		in := store.FeedbackInput{CardID: id, Verdict: verdict, Source: "user", Client: "c" + strconv.Itoa(i)}
		if _, err := s.AddFeedback(t.Context(), in); err != nil {
			t.Fatalf("AddFeedback: %v", err)
		}
	}
}

// feedbackCLILine is the line the CLI prints for a card marked wrong by three wrong and one
// useful mark.
const feedbackCLILine = "   Marked wrong by feedback (useful 1, wrong 3)."

// TestSearchCommandShowsFeedback checks the feedback line in the text output and the feedback
// object in --json for a marked card, and that the other rows print as before (FR-012, FR-013).
//
// @created-by T035
// @spec FR-012
// @spec FR-013
func TestSearchCommandShowsFeedback(t *testing.T) {
	e := seedSearchEnv(t)
	want := e.direct(t, search.Query{Text: "nginx"})
	if len(want) < 2 {
		t.Fatalf("fixture error: %d results for nginx, want at least 2", len(want))
	}
	marked := want[0].CardID
	_, plainText, _ := e.run("nginx")
	e.markSearchCard(t, marked)

	code, text, stderr := e.run("nginx")
	if code != ExitOK {
		t.Fatalf("exit = %d; stderr: %s", code, stderr)
	}
	if got := strings.Count(text, feedbackCLILine+"\n"); got != 1 {
		t.Errorf("text has the feedback line %d times, want 1:\n%s", got, text)
	}
	// The marks move the card down and change its score (FR-022), so compare the rows from the
	// card id on, as a set: only the line is new.
	rankScore := regexp.MustCompile(`(?m)^\s*\d+\s+[0-9.]+\s+`)
	gotRows := strings.Split(rankScore.ReplaceAllString(strings.Replace(text, feedbackCLILine+"\n", "", 1), ""), "\n")
	wantRows := strings.Split(rankScore.ReplaceAllString(plainText, ""), "\n")
	sort.Strings(gotRows)
	sort.Strings(wantRows)
	if strings.Join(gotRows, "\n") != strings.Join(wantRows, "\n") {
		t.Errorf("rows changed by the marks:\n%s\nwant the rows of:\n%s", text, plainText)
	}

	_, js, _ := e.run("--json", "nginx")
	var raw []map[string]any
	if err := json.Unmarshal([]byte(js), &raw); err != nil {
		t.Fatalf("stdout is not a JSON list: %v\n%s", err, js)
	}
	withFeedback := 0
	for _, obj := range raw {
		fb, has := obj["feedback"].(map[string]any)
		if !has {
			continue
		}
		withFeedback++
		if int64(obj["card_id"].(float64)) != marked || fb["useful"] != float64(1) || fb["wrong"] != float64(3) || fb["marked_wrong"] != true {
			t.Errorf("unexpected feedback on card %v: %v", obj["card_id"], fb)
		}
	}
	if withFeedback != 1 {
		t.Errorf("%d rows have a feedback object, want 1:\n%s", withFeedback, js)
	}
}

// TestMemoryCLIShowsFeedback checks the feedback line of the decisions, recent and card commands
// for a marked card (FR-012). The output of a command is the MCP text plus a newline.
//
// @created-by T035
// @spec FR-012
func TestMemoryCLIShowsFeedback(t *testing.T) {
	e := seedSearchEnv(t)
	marked := e.byKey["brain-fts-decision"].ID
	e.markSearchCard(t, marked)
	cfg := memoryCfg(e.dataDir)
	cases := []struct {
		name string
		args []string
	}{
		{"decisions", []string{"--project", "acme-store"}},
		{"recent", []string{"--project", "acme-store", "--days", "365"}},
		{"card", []string{strconv.FormatInt(marked, 10)}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			code, out, stderr := runMemoryCLI(t, cfg, t.TempDir(), tc.name, tc.args...)
			if code != ExitOK {
				t.Fatalf("exit = %d; stderr: %s", code, stderr)
			}
			if !strings.Contains(out, "\n"+feedbackCLILine+"\n") {
				t.Errorf("output lacks the feedback line:\n%s", out)
			}
		})
	}
}

// TestSearchCommandMarkdownSuffix checks that the text row of a markdown card ends with
// "— <name>:<path>#<section>" and that a row of another card has no such suffix.
//
// @created-by T021
// @spec FR-014
func TestSearchCommandMarkdownSuffix(t *testing.T) {
	dataDir := t.TempDir()
	ctx := t.Context()
	s, err := store.Open(ctx, config.StorePath(dataDir), store.ReadWrite, storetest.WithInstance())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	now := time.Now().UTC().Truncate(time.Second)
	srcID, err := s.UpsertSource(ctx, store.Source{Kind: "markdown", Name: "markdown:notes", Enabled: true})
	if err != nil {
		t.Fatalf("upsert source: %v", err)
	}
	res, err := s.ApplyDocUpdate(ctx, store.DocUpdate{
		SourceID: srcID, ExternalID: "md:fixture-1", Path: "adr/0003.md", Title: "ADR 3",
		MetaJSON: "{}", OccurredAt: now, File: store.SourceFile{Path: "adr/0003.md"},
		Parts: []store.DocPart{{Text: "Use SQLite FTS5.", Heading: "Decision", Part: 1, Parts: 1}},
	})
	if err != nil {
		t.Fatalf("ApplyDocUpdate: %v", err)
	}
	batch, err := s.NextBatch(ctx, now, func(segs []store.Segment) []store.Segment { return segs })
	if err != nil {
		t.Fatalf("NextBatch: %v", err)
	}
	batchID := batch.ID
	if _, err := s.CreateCard(ctx, store.Card{
		ItemID: res.ItemID, SegmentID: &batch.Segments[0].ID, BatchID: &batchID, Seq: 1,
		Namespace: "personal", Type: "decision", Title: "mdclipword markdown decision",
		Summary: "mdclipword in a file", AtomsJSON: "[]", Importance: 2, OccurredAt: now,
		Model: "test-model", PromptVersion: 1,
	}); err != nil {
		t.Fatalf("create markdown card: %v", err)
	}
	storetest.SeedCards(t, s, []store.Card{{
		Namespace: "personal", Type: "note", Title: "mdclipword plain note", Summary: "mdclipword in a session",
		AtomsJSON: "[]", Importance: 2, OccurredAt: now, Model: "test-model", PromptVersion: 1,
	}})
	if err := s.Close(); err != nil {
		t.Fatalf("close store: %v", err)
	}

	code, stdout, stderr := runSearchIn(dataDir, "mdclipword")
	if code != ExitOK {
		t.Fatalf("exit = %d, want 0; stderr: %s", code, stderr)
	}
	var mdRows, plainRows int
	for _, line := range strings.Split(strings.TrimRight(stdout, "\n"), "\n") {
		switch {
		case strings.Contains(line, "markdown decision"):
			mdRows++
			if !strings.HasSuffix(line, " — notes:adr/0003.md#Decision") {
				t.Errorf("markdown row = %q; want the suffix %q", line, " — notes:adr/0003.md#Decision")
			}
		case strings.Contains(line, "plain note"):
			plainRows++
			if strings.Contains(line, " — ") {
				t.Errorf("plain row = %q; want no source suffix", line)
			}
		}
	}
	if mdRows != 1 || plainRows != 1 {
		t.Fatalf("got %d markdown rows and %d plain rows, want 1 and 1:\n%s", mdRows, plainRows, stdout)
	}
}

// TestSearchCommandNoStale checks that a stale card is printed with the prefix "[stale <date>] "
// and that --no-stale drops it (contracts/status-search-mcp.md).
//
// @created-by T026
// @spec FR-016
func TestSearchCommandNoStale(t *testing.T) {
	dataDir := t.TempDir()
	ctx := t.Context()
	path := config.StorePath(dataDir)
	s, err := store.Open(ctx, path, store.ReadWrite, storetest.WithInstance())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	now := time.Now().UTC().Truncate(time.Second)
	card := func(title string) store.Card {
		return store.Card{
			Namespace: "personal", Type: "decision", Title: title, Summary: "stalecliword in a file",
			AtomsJSON: "[]", Importance: 2, OccurredAt: now, Model: "test-model", PromptVersion: 1,
		}
	}
	cards := storetest.SeedCards(t, s, []store.Card{card("stalecliword active decision"), card("stalecliword stale decision")})
	if err := s.Close(); err != nil {
		t.Fatalf("close store: %v", err)
	}
	db, err := sql.Open("sqlite", rawStoreDSN(path))
	if err != nil {
		t.Fatalf("open raw db: %v", err)
	}
	_, err = db.ExecContext(ctx, `UPDATE items SET stale_at = ? WHERE id = (SELECT item_id FROM cards WHERE id = ?)`,
		"2026-11-20T10:00:00Z", cards[1].ID)
	_ = db.Close()
	if err != nil {
		t.Fatalf("set stale_at: %v", err)
	}

	code, stdout, stderr := runSearchIn(dataDir, "stalecliword")
	if code != ExitOK {
		t.Fatalf("exit = %d, want 0; stderr: %s", code, stderr)
	}
	var activeRows, staleRows int
	for _, line := range strings.Split(strings.TrimRight(stdout, "\n"), "\n") {
		switch {
		case strings.Contains(line, "stale decision"):
			staleRows++
			if !strings.Contains(line, "[stale 2026-11-20] stalecliword stale decision") {
				t.Errorf("stale row = %q; want the title to start with %q", line, "[stale 2026-11-20] ")
			}
		case strings.Contains(line, "active decision"):
			activeRows++
			if strings.Contains(line, "[stale") {
				t.Errorf("active row = %q; want no stale prefix", line)
			}
		}
	}
	if activeRows != 1 || staleRows != 1 {
		t.Fatalf("got %d active rows and %d stale rows, want 1 and 1:\n%s", activeRows, staleRows, stdout)
	}

	code, stdout, stderr = runSearchIn(dataDir, "--no-stale", "stalecliword")
	if code != ExitOK {
		t.Fatalf("--no-stale: exit = %d, want 0; stderr: %s", code, stderr)
	}
	if strings.Contains(stdout, "stale decision") || !strings.Contains(stdout, "active decision") {
		t.Errorf("--no-stale output must hold only the active card:\n%s", stdout)
	}
}
