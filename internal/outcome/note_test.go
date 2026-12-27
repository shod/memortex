package outcome

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/shod/memortex/pkg/redact"
)

// noteAt is the fixed call time of the note tests.
var noteAt = time.Date(2026, 11, 11, 10, 0, 0, 0, time.UTC)

// loadNote decodes a note fixture of testdata/notes.
//
// @created-by T004
func loadNote(t *testing.T, rel string) NoteInput {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", "notes", filepath.FromSlash(rel)))
	if err != nil {
		t.Fatalf("read fixture %s: %v", rel, err)
	}
	var in NoteInput
	if err := json.Unmarshal(raw, &in); err != nil {
		t.Fatalf("decode fixture %s: %v", rel, err)
	}
	return in
}

// loadNoteSecrets decodes notes/secrets.json with every placeholder expanded
// into a fake secret. It returns the input and the raw secrets.
//
// @created-by T004
func loadNoteSecrets(t *testing.T) (NoteInput, []string) {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", "notes", "secrets.json"))
	if err != nil {
		t.Fatalf("read secrets fixture: %v", err)
	}
	seen := map[string]bool{}
	var secrets []string
	expanded := placeholderRe.ReplaceAllStringFunc(string(raw), func(m string) string {
		kind := placeholderRe.FindStringSubmatch(m)[1]
		val, ok := fakeSecret(kind, 0)
		if !ok {
			t.Fatalf("unknown secret placeholder kind %q", kind)
		}
		if !seen[kind] {
			seen[kind] = true
			secrets = append(secrets, val)
		}
		enc, err := json.Marshal(val)
		if err != nil {
			t.Fatalf("encode secret: %v", err)
		}
		return string(enc[1 : len(enc)-1])
	})
	var in NoteInput
	if err := json.Unmarshal([]byte(expanded), &in); err != nil {
		t.Fatalf("decode secrets fixture: %v", err)
	}
	return in, secrets
}

// TestValidateNoteFixtures checks one problem per bad field and no problem for good notes.
//
// @created-by T004
// @spec FR-001
func TestValidateNoteFixtures(t *testing.T) {
	cases := []struct {
		file string
		want []string
	}{
		{"decision.json", []string{}},
		{"note.json", []string{}},
		{"limits/text_empty.json", []string{"text"}},
		{"limits/text_2001.json", []string{"text"}},
		{"limits/type_idea.json", []string{"type"}},
		{"limits/reason_1001.json", []string{"reason"}},
		{"limits/reason_on_note.json", []string{"reason"}},
		{"limits/project_backslash.json", []string{"project"}},
		{"limits/tags_11.json", []string{"tags"}},
		{"limits/tag_51.json", []string{"tags[2]"}},
		{"limits/tag_space.json", []string{"tags[1]"}},
	}
	for _, tc := range cases {
		t.Run(tc.file, func(t *testing.T) {
			got := problemNames(ValidateNote(loadNote(t, tc.file)))
			if !slices.Equal(got, tc.want) {
				t.Fatalf("problem names = %v, want %v", got, tc.want)
			}
		})
	}
}

// TestValidateNoteRows covers inline cases: a one-word text and the trim rule.
//
// @created-by T004
// @spec FR-001
func TestValidateNoteRows(t *testing.T) {
	cases := []struct {
		name string
		in   NoteInput
		want []string
	}{
		{"one-word text is accepted", NoteInput{Text: "ok"}, []string{}},
		{"text of spaces only", NoteInput{Text: "  \n\t "}, []string{"text"}},
		{"text 2000 after trim", NoteInput{Text: " " + strings.Repeat("a", 2000) + " "}, []string{}},
		{"decision with reason", NoteInput{Type: "decision", Text: "x", Reason: "y"}, []string{}},
		{"two bad fields", NoteInput{Text: "", Type: "idea"}, []string{"text", "type"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := problemNames(ValidateNote(tc.in))
			if !slices.Equal(got, tc.want) {
				t.Fatalf("problem names = %v, want %v", got, tc.want)
			}
		})
	}
}

// TestValidateNoteLimitText checks that each problem names the limit.
//
// @created-by T004
// @spec FR-001
func TestValidateNoteLimitText(t *testing.T) {
	cases := []struct {
		file string
		want string
	}{
		{"limits/text_empty.json", "1-2000 characters"},
		{"limits/text_2001.json", "1-2000 characters"},
		{"limits/type_idea.json", "note"},
		{"limits/reason_1001.json", "1000 characters"},
		{"limits/reason_on_note.json", "decision"},
		{"limits/tags_11.json", "10"},
		{"limits/tag_51.json", "1-50 characters"},
		{"limits/tag_space.json", "no spaces"},
	}
	for _, tc := range cases {
		t.Run(tc.file, func(t *testing.T) {
			ps := ValidateNote(loadNote(t, tc.file))
			if len(ps) != 1 {
				t.Fatalf("problems = %v, want one", ps)
			}
			if !strings.Contains(ps[0].Problem, tc.want) {
				t.Errorf("problem %q does not mention %q", ps[0].Problem, tc.want)
			}
		})
	}
}

// TestMaskNoteSecrets checks that no secret of secrets.json survives.
//
// @created-by T004
// @spec FR-001
func TestMaskNoteSecrets(t *testing.T) {
	in, secrets := loadNoteSecrets(t)
	if len(secrets) != len(secretKinds) {
		t.Fatalf("got %d secrets, want %d", len(secrets), len(secretKinds))
	}
	got := MaskNote(in, redact.Default())

	if len(got.Tags) != len(in.Tags) {
		t.Fatalf("got %d tags, want %d", len(got.Tags), len(in.Tags))
	}
	fields := map[string]string{"text": got.Text, "reason": got.Reason}
	for i, tag := range got.Tags {
		fields["tags["+strconv.Itoa(i)+"]"] = tag
	}
	for name, text := range fields {
		for _, s := range secrets {
			if strings.Contains(text, s) {
				t.Errorf("field %s still holds a secret", name)
				break
			}
		}
	}
	for _, name := range []string{"text", "reason", "tags[0]", "tags[1]"} {
		if !strings.Contains(fields[name], "[REDACTED:") {
			t.Errorf("field %s has no marker", name)
		}
	}
	if got.Tags[2] != "module:search" || got.Type != in.Type || got.Project != in.Project {
		t.Errorf("type, project or a clean tag changed: %+v", got)
	}
	if !strings.Contains(in.Text, secrets[0]) || !strings.Contains(in.Tags[0], secrets[2]) {
		t.Error("MaskNote changed the original input")
	}
}

// TestNoteHash checks the key format and its stability (research R4).
//
// @created-by T004
// @spec FR-001
func TestNoteHash(t *testing.T) {
	in := loadNote(t, "decision.json")
	sum := sha256.Sum256([]byte(in.Type + "\n" + in.Project + "\n" + in.Text))
	want := "note:" + hex.EncodeToString(sum[:])
	if got := NoteHash(in); got != want {
		t.Errorf("NoteHash = %q, want %q", got, want)
	}
	other := in
	other.Reason = "another reason"
	if NoteHash(other) != want {
		t.Error("NoteHash changed with the reason")
	}
	for name, change := range map[string]func(*NoteInput){
		"text":    func(n *NoteInput) { n.Text = "Another text" },
		"type":    func(n *NoteInput) { n.Type = "note" },
		"project": func(n *NoteInput) { n.Project = "other" },
	} {
		n := in
		change(&n)
		if NoteHash(n) == want {
			t.Errorf("NoteHash did not change with %s", name)
		}
	}
}

// TestNoteHashStoredForm checks that inputs with the same stored form share
// one key: an empty type is a note, project case and outer spaces do not count.
//
// @created-by T005
// @spec FR-001
func TestNoteHashStoredForm(t *testing.T) {
	base := NoteInput{Type: "note", Project: "acme-store", Text: "Keep it"}
	want := NoteHash(base)
	for name, in := range map[string]NoteInput{
		"empty type":   {Type: "", Project: "acme-store", Text: "Keep it"},
		"project case": {Type: "note", Project: " Acme-Store ", Text: "Keep it"},
		"text spaces":  {Type: "note", Project: "acme-store", Text: "  Keep it\n"},
	} {
		if got := NoteHash(in); got != want {
			t.Errorf("%s: NoteHash = %q, want %q", name, got, want)
		}
	}
}

// TestBuildNoteDecision checks the record of a decision with a reason.
//
// @created-by T004
// @spec FR-001
func TestBuildNoteDecision(t *testing.T) {
	in := loadNote(t, "decision.json")
	in.Project = "Acme-Store"
	in.Tags = []string{"module:search", "area:db"}
	rec := BuildNote(in, noteAt.In(time.FixedZone("x", 3*3600)))

	if want := NoteHash(in); rec.Key != want || rec.Key == "" {
		t.Errorf("Key = %q, want %q", rec.Key, want)
	}
	if rec.Project != "acme-store" {
		t.Errorf("Project = %q, want acme-store", rec.Project)
	}
	if rec.Type != "decision" {
		t.Errorf("Type = %q, want decision", rec.Type)
	}
	if rec.Title != "We keep FTS5 only" || rec.Summary != "We keep FTS5 only" {
		t.Errorf("Title = %q, Summary = %q", rec.Title, rec.Summary)
	}
	var atoms []atomOf
	if err := json.Unmarshal([]byte(rec.AtomsJSON), &atoms); err != nil {
		t.Fatalf("atoms_json %q: %v", rec.AtomsJSON, err)
	}
	if len(atoms) != 1 || atoms[0] != (atomOf{Type: "reason", Text: in.Reason}) {
		t.Errorf("atoms = %+v", atoms)
	}
	if rec.Keywords != "module:search area:db" {
		t.Errorf("Keywords = %q", rec.Keywords)
	}
	if !rec.At.Equal(noteAt) || rec.At.Location() != time.UTC {
		t.Errorf("At = %v, want %v in UTC", rec.At, noteAt)
	}
}

// TestBuildNoteTitleAndAtoms checks the title cut and the empty atoms.
//
// @created-by T004
// @spec FR-001
func TestBuildNoteTitleAndAtoms(t *testing.T) {
	rec := BuildNote(NoteInput{Type: "note", Text: "First line\nSecond line"}, noteAt)
	if rec.Title != "First line" {
		t.Errorf("Title = %q, want First line", rec.Title)
	}
	if rec.Summary != "First line\nSecond line" {
		t.Errorf("Summary = %q", rec.Summary)
	}
	if rec.AtomsJSON != "[]" {
		t.Errorf("AtomsJSON = %q, want []", rec.AtomsJSON)
	}
	if rec.Keywords != "" || rec.Project != "" {
		t.Errorf("Keywords = %q, Project = %q, want empty", rec.Keywords, rec.Project)
	}

	// A decision without a reason has no atoms either.
	rec = BuildNote(NoteInput{Type: "decision", Text: "Keep it"}, noteAt)
	if rec.AtomsJSON != "[]" {
		t.Errorf("decision without reason: AtomsJSON = %q, want []", rec.AtomsJSON)
	}

	// 150 multi-byte runes: the title keeps 120 runes.
	long := strings.Repeat("é", 150)
	rec = BuildNote(NoteInput{Type: "note", Text: long}, noteAt)
	if n := len([]rune(rec.Title)); n != 120 {
		t.Errorf("title runes = %d, want 120", n)
	}
	if rec.Summary != long {
		t.Error("Summary must hold the whole text")
	}
}
