package outcome

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// loadInput decodes a fixture from testdata.
func loadInput(t *testing.T, rel string) Input {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", filepath.FromSlash(rel)))
	if err != nil {
		t.Fatalf("read fixture %s: %v", rel, err)
	}
	var in Input
	if err := json.Unmarshal(raw, &in); err != nil {
		t.Fatalf("decode fixture %s: %v", rel, err)
	}
	return in
}

// validInput returns an outcome that passes every rule.
func validInput() Input {
	return Input{
		Project:   "stargazer",
		Summary:   "Feature done.",
		Decisions: []Decision{{Text: "use FTS5", Reason: "fast"}},
		Rejected:  []Rejected{{Option: "bleve", Reason: "heavy"}},
		Problems:  []Problem{{Problem: "flaky test", Fix: "fixed font"}},
		Tags:      []string{"module:auth"},
	}
}

// problemNames returns the field names of the problems in order.
func problemNames(ps []FieldProblem) []string {
	out := make([]string, 0, len(ps))
	for _, p := range ps {
		out = append(out, p.Name)
	}
	return out
}

// @created-by T028
func TestValidateFixtures(t *testing.T) {
	cases := []struct {
		file string
		want []string
	}{
		{"valid.json", []string{}},
		{"strings.json", []string{}},
		{"limits/summary_empty.json", []string{"summary"}},
		{"limits/summary_2001.json", []string{"summary"}},
		{"limits/decisions_21.json", []string{"decisions"}},
		{"limits/decision_text_501.json", []string{"decisions[0].text"}},
		{"limits/tag_space.json", []string{"tags[0]"}},
		{"limits/tag_51.json", []string{"tags[0]"}},
		{"limits/project_backslash.json", []string{"project"}},
	}
	for _, tc := range cases {
		t.Run(tc.file, func(t *testing.T) {
			got := problemNames(Validate(loadInput(t, tc.file)))
			if !slices.Equal(got, tc.want) {
				t.Fatalf("problem names = %v, want %v", got, tc.want)
			}
		})
	}
}

// @created-by T028
func TestValidateRules(t *testing.T) {
	rep := strings.Repeat
	cases := []struct {
		name   string
		mutate func(in *Input)
		want   []string
	}{
		{"valid", func(in *Input) {}, []string{}},
		{"project empty", func(in *Input) { in.Project = "" }, []string{"project"}},
		{"project slash", func(in *Input) { in.Project = "a/b" }, []string{"project"}},
		{"project backslash", func(in *Input) { in.Project = `a\b` }, []string{"project"}},
		{"project control char", func(in *Input) { in.Project = "a\x07b" }, []string{"project"}},
		{"project 100 ok", func(in *Input) { in.Project = rep("p", 100) }, []string{}},
		{"project 101", func(in *Input) { in.Project = rep("p", 101) }, []string{"project"}},
		{"project 100 runes ok", func(in *Input) { in.Project = rep("é", 100) }, []string{}},
		{"project 101 runes", func(in *Input) { in.Project = rep("é", 101) }, []string{"project"}},
		{"summary spaces only", func(in *Input) { in.Summary = "   \t " }, []string{"summary"}},
		{"summary 2000 runes ok", func(in *Input) { in.Summary = rep("é", 2000) }, []string{}},
		{"summary 2001 runes", func(in *Input) { in.Summary = rep("é", 2001) }, []string{"summary"}},
		{"summary padded 2000 ok", func(in *Input) { in.Summary = "  " + rep("s", 2000) + "  " }, []string{}},
		{"decisions 20 ok", func(in *Input) { in.Decisions = decisions(20) }, []string{}},
		{"decisions none ok", func(in *Input) { in.Decisions = nil }, []string{}},
		{"decision text empty", func(in *Input) { in.Decisions[0].Text = "" }, []string{"decisions[0].text"}},
		{"decision text 500 runes ok", func(in *Input) { in.Decisions[0].Text = rep("é", 500) }, []string{}},
		{"decision text 501 runes", func(in *Input) { in.Decisions[0].Text = rep("é", 501) }, []string{"decisions[0].text"}},
		{"decision reason 501", func(in *Input) { in.Decisions[0].Reason = rep("r", 501) }, []string{"decisions[0].reason"}},
		{"decision reason empty ok", func(in *Input) { in.Decisions[0].Reason = "" }, []string{}},
		{"rejected 21", func(in *Input) {
			in.Rejected = make([]Rejected, 21)
			for i := range in.Rejected {
				in.Rejected[i] = Rejected{Option: "option"}
			}
		}, []string{"rejected"}},
		{"rejected option empty", func(in *Input) { in.Rejected[0].Option = "" }, []string{"rejected[0].option"}},
		{"rejected reason 501", func(in *Input) { in.Rejected[0].Reason = rep("r", 501) }, []string{"rejected[0].reason"}},
		{"problems 21", func(in *Input) {
			in.Problems = make([]Problem, 21)
			for i := range in.Problems {
				in.Problems[i] = Problem{Problem: "problem"}
			}
		}, []string{"problems"}},
		{"problem text empty", func(in *Input) { in.Problems[0].Problem = "" }, []string{"problems[0].problem"}},
		{"problem fix 501", func(in *Input) { in.Problems[0].Fix = rep("f", 501) }, []string{"problems[0].fix"}},
		{"tags 20 ok", func(in *Input) { in.Tags = tags(20) }, []string{}},
		{"tags 21", func(in *Input) { in.Tags = tags(21) }, []string{"tags"}},
		{"tag empty", func(in *Input) { in.Tags = []string{"ok", ""} }, []string{"tags[1]"}},
		{"tag 50 runes ok", func(in *Input) { in.Tags = []string{rep("é", 50)} }, []string{}},
		{"tag 51 runes", func(in *Input) { in.Tags = []string{rep("é", 51)} }, []string{"tags[0]"}},
		{"tag with space", func(in *Input) { in.Tags = []string{"a", "b", "c", "d e"} }, []string{"tags[3]"}},
		{"several bad fields sorted by name", func(in *Input) {
			in.Tags = []string{"bad tag"}
			in.Summary = ""
			in.Project = "a/b"
			in.Decisions = []Decision{{Text: "ok"}, {Text: "ok"}, {Text: "ok"}, {Text: ""}}
			in.Problems[0].Fix = rep("f", 501)
		}, []string{"decisions[3].text", "problems[0].fix", "project", "summary", "tags[0]"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			in := validInput()
			tc.mutate(&in)
			got := Validate(in)
			if names := problemNames(got); !slices.Equal(names, tc.want) {
				t.Fatalf("problem names = %v, want %v", names, tc.want)
			}
			for _, p := range got {
				if strings.TrimSpace(p.Problem) == "" {
					t.Errorf("field %s has an empty problem text", p.Name)
				}
			}
		})
	}
}

// decisions returns n valid decisions.
func decisions(n int) []Decision {
	out := make([]Decision, n)
	for i := range out {
		out[i] = Decision{Text: "decision"}
	}
	return out
}

// tags returns n valid tags.
func tags(n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = "tag"
	}
	return out
}
