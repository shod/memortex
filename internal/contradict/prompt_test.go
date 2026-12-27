package contradict

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

type fixtureCard struct {
	ID      int64    `json:"id"`
	UID     string   `json:"uid"`
	Date    string   `json:"date"`
	Type    string   `json:"type"`
	Title   string   `json:"title"`
	Summary string   `json:"summary"`
	Atoms   []string `json:"atoms"`
}

func (f fixtureCard) text(t *testing.T) CardText {
	t.Helper()
	d, err := time.Parse("2006-01-02", f.Date)
	if err != nil {
		t.Fatalf("fixture date %q: %v", f.Date, err)
	}
	return CardText{ID: f.ID, Date: d, Type: f.Type, Title: f.Title, Summary: f.Summary, Atoms: f.Atoms}
}

type fixturePair struct {
	Older fixtureCard `json:"older"`
	Newer fixtureCard `json:"newer"`
}

func loadPair(t *testing.T, path string) fixturePair {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	var p fixturePair
	if err := json.Unmarshal(raw, &p); err != nil {
		t.Fatalf("parse %s: %v", path, err)
	}
	return p
}

// @created-by T011
func TestBuildInputLayout(t *testing.T) {
	p := loadPair(t, "testdata/pairs/supersedes.json")
	got := BuildInput(p.Older.text(t), p.Newer.text(t))

	older := strings.Index(got, "<older_card>")
	newer := strings.Index(got, "<newer_card>")
	if older < 0 || newer < 0 || older > newer {
		t.Fatalf("older card must come first:\n%s", got)
	}
	for _, want := range []string{
		"id: 812\n", "date: 2026-10-02\n", "type: decision\n",
		"title: Keep the card cache in memory\n", "summary: We decided to keep",
		"atoms:\n- Cache lives in the daemon process\n",
		"id: 1290\n", "date: 2026-11-10\n", "type: session\n",
		"</older_card>\n", "</newer_card>\n",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("input lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "<validation_error>") {
		t.Error("the first input must not have a validation_error block")
	}
}

// @created-by T011
func TestBuildInputAtomLimit(t *testing.T) {
	atoms := make([]string, 15)
	for i := range atoms {
		atoms[i] = fmt.Sprintf("atom-%02d", i)
	}
	c := CardText{ID: 1, Date: time.Now(), Type: "decision", Title: "t", Summary: "s", Atoms: atoms}
	got := BuildInput(c, c)
	if n := strings.Count(got, "- atom-"); n != 2*AtomsMax {
		t.Errorf("atom lines = %d, want %d", n, 2*AtomsMax)
	}
	if strings.Contains(got, "atom-10") {
		t.Error("the 11th atom must be cut")
	}
}

// @created-by T011
func TestBuildRepeatInput(t *testing.T) {
	p := loadPair(t, "testdata/pairs/none.json")
	older, newer := p.Older.text(t), p.Newer.text(t)
	got := BuildRepeatInput(older, newer, `the field "verdict" is missing`)
	if !strings.HasPrefix(got, BuildInput(older, newer)) {
		t.Error("the repeat input must start with the first input")
	}
	if !strings.Contains(got, `<validation_error>the field "verdict" is missing</validation_error>`) {
		t.Errorf("repeat input lacks the validation_error block:\n%s", got)
	}
}

// SC-006: no secret of the fixture goes into the input.
//
// @created-by T011
// @spec SC-006
func TestBuildInputMasksSecrets(t *testing.T) {
	raw, err := os.ReadFile("testdata/secrets.json")
	if err != nil {
		t.Fatal(err)
	}
	var fx struct {
		Secrets [][]string      `json:"secrets"`
		Pair    json.RawMessage `json:"pair"`
	}
	if err := json.Unmarshal(raw, &fx); err != nil {
		t.Fatal(err)
	}
	pairText := string(fx.Pair)
	secrets := make([]string, len(fx.Secrets))
	for i, parts := range fx.Secrets {
		secrets[i] = strings.Join(parts, "")
		pairText = strings.ReplaceAll(pairText, fmt.Sprintf("{{S%d}}", i), secrets[i])
	}
	if !strings.Contains(pairText, secrets[0]) {
		t.Fatal("fixture secret was not filled in")
	}
	var pair fixturePair
	if err := json.Unmarshal([]byte(pairText), &pair); err != nil {
		t.Fatal(err)
	}

	older, newer := pair.Older.text(t), pair.Newer.text(t)
	inputs := map[string]string{
		"first":  BuildInput(older, newer),
		"repeat": BuildRepeatInput(older, newer, "bad answer with "+secrets[0]),
	}
	for name, in := range inputs {
		for i, s := range secrets {
			if strings.Contains(in, s) {
				t.Errorf("%s input holds secret %d", name, i)
			}
		}
	}
}

// @created-by T014
func TestPromptConstants(t *testing.T) {
	if PromptVersion != 1 {
		t.Errorf("PromptVersion = %d, want 1", PromptVersion)
	}
	if !strings.Contains(SystemPrompt, "supersedes") || !strings.Contains(SystemPrompt, "<validation_error>") {
		t.Error("system prompt lacks the verdicts or the validation_error rule")
	}
	var schema map[string]any
	if err := json.Unmarshal(VerdictSchema, &schema); err != nil {
		t.Fatalf("verdict schema is not JSON: %v", err)
	}
}
