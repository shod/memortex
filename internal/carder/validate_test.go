package carder

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"
)

// @created-by T015
// @spec FR-006, FR-008

func readAnswer(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "answers", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// baseCard returns a valid card; tests mutate one field of it.
func baseCard() map[string]any {
	return map[string]any{
		"card_type":    "note",
		"title":        "Valid title",
		"summary":      "A valid summary with enough length.",
		"keywords":     []string{"alpha", "beta", "gamma", "delta", "epsilon"},
		"questions":    []string{"What is this card about?", "Why was it written?"},
		"atoms":        []map[string]string{{"type": "fact", "text": "synthetic fact"}},
		"entities":     []map[string]string{{"kind": "tech", "name": "go"}},
		"importance":   2,
		"project_hint": nil,
	}
}

func answerJSON(t *testing.T, skip bool, skipReason any, cards ...map[string]any) string {
	t.Helper()
	if cards == nil {
		cards = []map[string]any{}
	}
	b, err := json.Marshal(map[string]any{"skip": skip, "skip_reason": skipReason, "cards": cards})
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func withCard(t *testing.T, mutate func(c map[string]any)) string {
	t.Helper()
	c := baseCard()
	mutate(c)
	return answerJSON(t, false, nil, c)
}

func rep(s string, n int) string { return strings.Repeat(s, n) }

func strs(n, runes int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = rep("k", runes)
	}
	return out
}

func checkErr(t *testing.T, err error, wantErr string) {
	t.Helper()
	if wantErr == "" {
		if err != nil {
			t.Fatalf("want valid, got error: %v", err)
		}
		return
	}
	if err == nil {
		t.Fatalf("want error containing %q, got none", wantErr)
	}
	if !strings.Contains(err.Error(), wantErr) {
		t.Fatalf("error %q does not mention %q", err.Error(), wantErr)
	}
}

func TestValidateFixtures(t *testing.T) {
	tests := []struct {
		file    string
		mode    string
		wantErr string // empty: must be valid
	}{
		{"example.json", "dialog", ""},
		{"skip.json", "dialog", ""},
		{"skip_with_cards.json", "dialog", "skip"},
		{"six_cards.json", "dialog", "cards"},
		{"extra_field.json", "dialog", "confidence"},
		{"title_long.json", "dialog", "title"},
		{"run_ok.json", "run", ""},
		{"run_ok.json", "dialog", "run"},
		{"run_two.json", "run", "run"},
		{"run_two.json", "dialog", "run"},
	}
	for _, tt := range tests {
		t.Run(tt.file+"/"+tt.mode, func(t *testing.T) {
			_, err := Validate(readAnswer(t, tt.file), tt.mode, cardTypes)
			checkErr(t, err, tt.wantErr)
		})
	}
}

func TestValidateSkipSemantics(t *testing.T) {
	a, err := Validate(readAnswer(t, "skip.json"), "dialog", cardTypes)
	if err != nil || !a.Skip || len(a.Cards) != 0 || a.SkipReason == "" {
		t.Fatalf("skip.json: got %+v, err %v", a, err)
	}
	a, err = Validate(readAnswer(t, "empty.json"), "dialog", cardTypes)
	if err != nil {
		t.Fatalf("empty.json must become a skip, got error: %v", err)
	}
	if !a.Skip || a.SkipReason != "empty_answer" || len(a.Cards) != 0 {
		t.Fatalf("empty.json: want skip with empty_answer, got %+v", a)
	}
}

// TestValidateBlankSkipReasonDefaults checks that a skip answer with an empty or
// blank skip_reason gets the reason no_reason: the store refuses a skip without a
// reason, and one such answer must not stop the carder.
//
// @created-by T001
func TestValidateBlankSkipReasonDefaults(t *testing.T) {
	for name, reason := range map[string]string{
		"empty":      "",
		"spaces":     "   ",
		"whitespace": " \t\n ",
	} {
		t.Run(name, func(t *testing.T) {
			a, err := Validate(answerJSON(t, true, reason), "dialog", cardTypes)
			if err != nil {
				t.Fatalf("a skip with a blank reason must be valid, got error: %v", err)
			}
			if !a.Skip || len(a.Cards) != 0 || a.SkipReason != "no_reason" {
				t.Fatalf("want skip with no_reason, got %+v", a)
			}
		})
	}
}

func TestValidateExampleDecodes(t *testing.T) {
	a, err := Validate(readAnswer(t, "example.json"), "dialog", cardTypes)
	if err != nil {
		t.Fatal(err)
	}
	if a.Skip || len(a.Cards) == 0 || a.Cards[0].Title == "" {
		t.Fatalf("example.json decoded wrong: %+v", a)
	}
}

func TestValidateLimits(t *testing.T) {
	obj := func(k, v string) map[string]string { return map[string]string{"kind": k, "name": v} }
	set := func(key string, v any) func(c map[string]any) {
		return func(c map[string]any) { c[key] = v }
	}
	atoms := func(n int) []map[string]string {
		out := make([]map[string]string, n)
		for i := range out {
			out[i] = map[string]string{"type": "fact", "text": "synthetic fact"}
		}
		return out
	}
	ents := func(n int) []map[string]string {
		out := make([]map[string]string, n)
		for i := range out {
			out[i] = obj("tech", "go")
		}
		return out
	}
	hint := func(s string) *string { return &s }
	atom := func(typ, text string) []map[string]string {
		return []map[string]string{{"type": typ, "text": text}}
	}
	ent := func(kind, name string) []map[string]string {
		return []map[string]string{obj(kind, name)}
	}

	tests := []struct {
		name    string
		mut     func(c map[string]any)
		wantErr string
	}{
		{"title min ok", set("title", rep("t", 5)), ""},
		{"title too short", set("title", rep("t", 4)), "title"},
		{"title max ok", set("title", rep("t", 90)), ""},
		{"title too long", set("title", rep("t", 91)), "title"},
		{"title counts runes not bytes", set("title", rep("é", 90)), ""},
		{"summary min ok", set("summary", rep("s", 20)), ""},
		{"summary too short", set("summary", rep("s", 19)), "summary"},
		{"summary max ok", set("summary", rep("s", 500)), ""},
		{"summary too long", set("summary", rep("s", 501)), "summary"},
		{"keywords min ok", set("keywords", strs(5, 2)), ""},
		{"keywords too few", set("keywords", strs(4, 5)), "keywords"},
		{"keywords max ok", set("keywords", strs(25, 40)), ""},
		{"keywords too many", set("keywords", strs(26, 5)), "keywords"},
		{"keyword too short", set("keywords", append(strs(4, 5), "k")), "keywords"},
		{"keyword too long", set("keywords", append(strs(4, 5), rep("k", 41))), "keywords"},
		{"questions min ok", set("questions", strs(2, 8)), ""},
		{"questions too few", set("questions", strs(1, 10)), "questions"},
		{"questions max ok", set("questions", strs(6, 160)), ""},
		{"questions too many", set("questions", strs(7, 10)), "questions"},
		{"question too short", set("questions", []string{rep("q", 7), rep("q", 10)}), "questions"},
		{"question too long", set("questions", []string{rep("q", 161), rep("q", 10)}), "questions"},
		{"atoms max ok", set("atoms", atoms(12)), ""},
		{"atoms none ok", set("atoms", atoms(0)), ""},
		{"atoms too many", set("atoms", atoms(13)), "atoms"},
		{"atom text min ok", set("atoms", atom("fact", "abc")), ""},
		{"atom text too short", set("atoms", atom("fact", "ab")), "atoms"},
		{"atom text max ok", set("atoms", atom("fact", rep("a", 600))), ""},
		{"atom text too long", set("atoms", atom("fact", rep("a", 601))), "atoms"},
		{"atom type unknown", set("atoms", atom("bogus", "synthetic")), "atoms"},
		{"entities max ok", set("entities", ents(15)), ""},
		{"entities too many", set("entities", ents(16)), "entities"},
		{"entity name too short", set("entities", ent("tech", "")), "entities"},
		{"entity name max ok", set("entities", ent("tech", rep("n", 60))), ""},
		{"entity name too long", set("entities", ent("tech", rep("n", 61))), "entities"},
		{"entity kind unknown", set("entities", ent("bogus", "go")), "entities"},
		{"importance 1 ok", set("importance", 1), ""},
		{"importance 3 ok", set("importance", 3), ""},
		{"importance 0", set("importance", 0), "importance"},
		{"importance 4", set("importance", 4), "importance"},
		{"project_hint max ok", set("project_hint", hint(rep("p", 60))), ""},
		{"project_hint too long", set("project_hint", hint(rep("p", 61))), "project_hint"},
		{"card_type unknown", set("card_type", "bogus"), "card_type"},
		{"missing required field", func(c map[string]any) { delete(c, "summary") }, "summary"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Validate(withCard(t, tt.mut), "dialog", cardTypes)
			checkErr(t, err, tt.wantErr)
		})
	}
}

func TestValidateAnswerLevel(t *testing.T) {
	c := baseCard()
	five := []map[string]any{c, c, c, c, c}
	six := append([]map[string]any{c}, five...)
	tests := []struct {
		name    string
		text    string
		wantErr string
	}{
		{"five cards ok", answerJSON(t, false, nil, five...), ""},
		{"six cards", answerJSON(t, false, nil, six...), "cards"},
		{"skip_reason max ok", answerJSON(t, true, rep("r", 200)), ""},
		{"skip_reason too long", answerJSON(t, true, rep("r", 201)), "skip_reason"},
		{"not json", "this is not json", "JSON"},
		{"skip missing", `{"cards": []}`, "skip"},
		{"cards missing", `{"skip": true}`, "cards"},
		{"unknown top-level field", `{"skip": true, "cards": [], "extra": 1}`, "extra"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Validate(tt.text, "dialog", cardTypes)
			checkErr(t, err, tt.wantErr)
		})
	}
}

func TestValidateModes(t *testing.T) {
	run := baseCard()
	run["card_type"] = "run"
	other := baseCard()
	tests := []struct {
		name    string
		mode    string
		cards   []map[string]any
		wantErr string
	}{
		{"run: one run card", "run", []map[string]any{run}, ""},
		{"run: run plus 3 others", "run", []map[string]any{run, other, other, other}, ""},
		{"run: run plus 4 others", "run", []map[string]any{run, other, other, other, other}, "run"},
		{"run: no run card", "run", []map[string]any{other}, "run"},
		{"run: two run cards", "run", []map[string]any{run, run}, "run"},
		{"dialog: run card", "dialog", []map[string]any{run}, "run"},
		{"dialog: no run card", "dialog", []map[string]any{other}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Validate(answerJSON(t, false, nil, tt.cards...), tt.mode, cardTypes)
			checkErr(t, err, tt.wantErr)
		})
	}
}

func TestValidateErrorListsAllProblemsAndIsBounded(t *testing.T) {
	text := withCard(t, func(c map[string]any) {
		c["title"] = "abc"
		c["summary"] = "short"
		c["importance"] = 9
	})
	_, err := Validate(text, "dialog", cardTypes)
	if err == nil {
		t.Fatal("want error")
	}
	for _, want := range []string{"title", "summary", "importance"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not list %q", err.Error(), want)
		}
	}

	// Many problems: the text must still stay within 1000 characters.
	bad := baseCard()
	bad["title"] = "x"
	bad["summary"] = "x"
	bad["keywords"] = []string{}
	bad["questions"] = []string{}
	bad["importance"] = 0
	bad["card_type"] = "bogus"
	cards := []map[string]any{bad, bad, bad, bad, bad}
	_, err = Validate(answerJSON(t, false, rep("r", 500), cards...), "dialog", cardTypes)
	if err == nil {
		t.Fatal("want error")
	}
	if n := utf8.RuneCountInString(err.Error()); n > 1000 {
		t.Fatalf("error text is %d chars, want <= 1000", n)
	}
	if !strings.Contains(err.Error(), "title") {
		t.Fatalf("error %q must name the problems", err.Error())
	}
}

func readProfileAnswer(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "profiles", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// TestValidateAllowedTypes checks the per-batch card_type list.
//
// @created-by T012
// @spec FR-012
func TestValidateAllowedTypes(t *testing.T) {
	tests := []struct {
		name    string
		file    string
		mode    string
		allowed []string
		wantErr []string // all parts must appear in the error; nil: must be valid
	}{
		{"declared types pass", "allowed.json", "dialog", []string{"decision", "task"}, nil},
		{"custom type passes", "custom.json", "dialog", []string{"incident"}, nil},
		{"built-in type outside the list", "not-allowed.json", "dialog", []string{"decision", "task"}, []string{"note", "decision", "task"}},
		{"undeclared custom type", "undeclared.json", "dialog", []string{"decision", "task"}, []string{"outage", "decision", "task"}},
		{"run card with run in the list", "run-mode.json", "run", []string{"run", "decision"}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Validate(readProfileAnswer(t, tt.file), tt.mode, tt.allowed)
			if tt.wantErr == nil {
				if err != nil {
					t.Fatalf("want valid, got error: %v", err)
				}
				return
			}
			if err == nil {
				t.Fatalf("want error naming %v, got none", tt.wantErr)
			}
			for _, part := range tt.wantErr {
				if !strings.Contains(err.Error(), part) {
					t.Fatalf("error %q does not mention %q", err.Error(), part)
				}
			}
		})
	}
}

// TestValidateBuiltinListKeepsOldResults checks that the built-in list accepts
// every built-in type as the old Validate did.
//
// @created-by T012
// @spec FR-012
func TestValidateBuiltinListKeepsOldResults(t *testing.T) {
	for _, typ := range cardTypes {
		if typ == "run" {
			continue
		}
		text := withCard(t, func(c map[string]any) { c["card_type"] = typ })
		if _, err := Validate(text, "dialog", cardTypes); err != nil {
			t.Fatalf("built-in type %q rejected: %v", typ, err)
		}
	}
}

// TestValidateRefusesCaseCard checks that an LLM answer with a card of the type
// case is refused: the engine writes case cards, the LLM carder never does
// (contracts/case-card.md).
//
// @created-by T005
// @spec FR-020
func TestValidateRefusesCaseCard(t *testing.T) {
	for name, allowed := range map[string][]string{
		"default types": cardTypes,
		"custom types":  {"decision", "task", "incident"},
	} {
		t.Run(name, func(t *testing.T) {
			text := withCard(t, func(c map[string]any) { c["card_type"] = "case" })
			_, err := Validate(text, "dialog", allowed)
			if err == nil {
				t.Fatal("Validate accepted a card of the type case")
			}
			if !strings.Contains(err.Error(), `"case" is not allowed`) {
				t.Errorf("error = %v, want the not-allowed message for case", err)
			}
		})
	}
}

// TestValidatorMatchesSchema guards the validator constants against drift
// from the embedded CardSchema.
func TestValidatorMatchesSchema(t *testing.T) {
	type leaf struct {
		Enum      []string `json:"enum"`
		MinLength *int     `json:"minLength"`
		MaxLength *int     `json:"maxLength"`
	}
	type listItems struct {
		MinLength  *int            `json:"minLength"`
		MaxLength  *int            `json:"maxLength"`
		Properties map[string]leaf `json:"properties"`
	}
	type prop struct {
		Enum      []string   `json:"enum"`
		MinLength *int       `json:"minLength"`
		MaxLength *int       `json:"maxLength"`
		MinItems  *int       `json:"minItems"`
		MaxItems  *int       `json:"maxItems"`
		Minimum   *int       `json:"minimum"`
		Maximum   *int       `json:"maximum"`
		Items     *listItems `json:"items"`
	}
	var s struct {
		Properties map[string]prop `json:"properties"`
		Defs       struct {
			Card struct {
				Properties map[string]prop `json:"properties"`
			} `json:"card"`
		} `json:"$defs"`
	}
	if err := json.Unmarshal(CardSchema, &s); err != nil {
		t.Fatal(err)
	}
	p := s.Defs.Card.Properties
	eq := func(name string, got *int, want int) {
		t.Helper()
		if got == nil {
			t.Errorf("%s: schema has no value, validator uses %d", name, want)
			return
		}
		if *got != want {
			t.Errorf("%s: schema %d, validator %d", name, *got, want)
		}
	}
	eqEnum := func(name string, got, want []string) {
		t.Helper()
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s enum: schema %v, validator %v", name, got, want)
		}
	}
	for _, k := range []string{"keywords", "questions", "atoms", "entities"} {
		if p[k].Items == nil {
			t.Fatalf("schema property %s has no items", k)
		}
	}

	eq("cards maxItems", s.Properties["cards"].MaxItems, maxCards)
	eq("skip_reason maxLength", s.Properties["skip_reason"].MaxLength, skipReasonMax)
	eqEnum("card_type", p["card_type"].Enum, cardTypes)
	eq("title min", p["title"].MinLength, titleMin)
	eq("title max", p["title"].MaxLength, titleMax)
	eq("summary min", p["summary"].MinLength, summaryMin)
	eq("summary max", p["summary"].MaxLength, summaryMax)
	eq("keywords minItems", p["keywords"].MinItems, keywordsMin)
	eq("keywords maxItems", p["keywords"].MaxItems, keywordsMax)
	eq("keyword min", p["keywords"].Items.MinLength, keywordLenMin)
	eq("keyword max", p["keywords"].Items.MaxLength, keywordLenMax)
	eq("questions minItems", p["questions"].MinItems, questionsMin)
	eq("questions maxItems", p["questions"].MaxItems, questionsMax)
	eq("question min", p["questions"].Items.MinLength, questionLenMin)
	eq("question max", p["questions"].Items.MaxLength, questionLenMax)
	eq("atoms maxItems", p["atoms"].MaxItems, atomsMax)
	eqEnum("atom type", p["atoms"].Items.Properties["type"].Enum, atomTypes)
	eq("atom text min", p["atoms"].Items.Properties["text"].MinLength, atomTextMin)
	eq("atom text max", p["atoms"].Items.Properties["text"].MaxLength, atomTextMax)
	eq("entities maxItems", p["entities"].MaxItems, entitiesMax)
	eqEnum("entity kind", p["entities"].Items.Properties["kind"].Enum, entityKinds)
	eq("entity name min", p["entities"].Items.Properties["name"].MinLength, entityNameMin)
	eq("entity name max", p["entities"].Items.Properties["name"].MaxLength, entityNameMax)
	eq("importance min", p["importance"].Minimum, importanceMin)
	eq("importance max", p["importance"].Maximum, importanceMax)
	eq("project_hint max", p["project_hint"].MaxLength, projectHintMax)
}
