package brainsync

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/shod/memortex/pkg/redact"
)

const (
	noteTestOrigin = "01JCX4ZK8Q2M7N3P5R6S8T9V0W"
	noteTestUID    = "01JCX5A0000000000000000000"
	noteTestBody   = "\n# A title\n\nBody text.\n"
)

// noteTestSecret builds a secret that redact.Default() masks. It is built at
// run time so that no secret-like text is in the source (research R9).
func noteTestSecret() string {
	return "sk-" + "ant-" + strings.Repeat("A1b2", 8)
}

// noteField is one frontmatter line of a generated test note.
type noteField struct {
	key string
	val string // the value as written after "key: ", already quoted
}

// noteTestFields returns the required and common keys of a valid note.
func noteTestFields() []noteField {
	return []noteField{
		{"shodbrain", "card"},
		{"format", "1"},
		{"uid", strconv.Quote(noteTestUID)},
		{"origin", strconv.Quote(noteTestOrigin)},
		{"id", "3"},
		{"type", `"note"`},
		{"namespace", `"personal"`},
		{"occurred_at", `"2026-11-10T14:03:22.120Z"`},
		{"importance", "2"},
		{"pinned", "false"},
		{"title", `"A title"`},
		{"summary", `"A summary."`},
		{"source", `"claude-code"`},
	}
}

// buildNote renders a note from fields. The body hash is computed from the
// body, unless a body_sha256 field is already in fields.
func buildNote(fields []noteField, body string) []byte {
	has := false
	for _, f := range fields {
		if f.key == "body_sha256" {
			has = true
		}
	}
	if !has {
		sum := sha256.Sum256([]byte(body))
		fields = append(fields, noteField{"body_sha256", strconv.Quote(hex.EncodeToString(sum[:]))})
	}
	var b strings.Builder
	b.WriteString("---\n")
	for _, f := range fields {
		b.WriteString(f.key + ": " + f.val + "\n")
	}
	b.WriteString("---\n")
	b.WriteString(body)
	return []byte(b.String())
}

// withField returns fields with key set to val (added when missing).
func withField(fields []noteField, key, val string) []noteField {
	out := append([]noteField{}, fields...)
	for i := range out {
		if out[i].key == key {
			out[i].val = val
			return out
		}
	}
	return append(out, noteField{key, val})
}

// withoutField returns fields without key.
func withoutField(fields []noteField, key string) []noteField {
	var out []noteField
	for _, f := range fields {
		if f.key != key {
			out = append(out, f)
		}
	}
	return out
}

// readNoteFixture reads a file of testdata.
func readNoteFixture(t *testing.T, rel string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", rel))
	if err != nil {
		t.Fatalf("read fixture %s: %v", rel, err)
	}
	return b
}

// @created-by T020
// @spec FR-006
func TestParseCardNoteGoodFull(t *testing.T) {
	raw := readNoteFixture(t, "good/card_full.note")
	got, err := ParseCardNote(raw, noteTestOrigin)
	if err != nil {
		t.Fatalf("ParseCardNote: %v", err)
	}

	want := ParsedNote{
		UID:          "01JCX5A0000000000000000000",
		Origin:       noteTestOrigin,
		Type:         "decision",
		Namespace:    "personal",
		ProjectSlug:  "scribe",
		ProjectName:  "Scribe App",
		OccurredAt:   time.Date(2026, 11, 10, 14, 3, 22, 120_000_000, time.UTC),
		Importance:   2,
		Pinned:       true,
		Title:        "Choose FTS5 for search",
		Summary:      "Use FTS5 for card search.\nSecond line.",
		KeywordsRaw:  "fts5, search",
		QuestionsRaw: "Why FTS5?\nHow to rank?",
		Entities:     []EntityRef{{Kind: "tech", Name: "SQLite"}},
		Links: []NoteLink{
			{Relation: "fixes", UID: "01JCX5B0000000000000000000", Origin: noteTestOrigin},
			{Relation: "relates", UID: "01JCY1C0000000000000000000", Origin: "01JCY0A1B2C3D4E5F6G7H8J9K0"},
		},
		BodySHA256: "b9d5ce38ae2dcf8c1e7fa3fb36353d0ccfadc14efdb680bec79155496c4e0280",
	}

	// AtomsJSON is compared as JSON, not as bytes: T027 may re-encode it.
	atoms := got.AtomsJSON
	got.AtomsJSON = ""
	if !got.OccurredAt.Equal(want.OccurredAt) {
		t.Errorf("OccurredAt = %v, want %v", got.OccurredAt, want.OccurredAt)
	}
	got.OccurredAt = want.OccurredAt
	if !reflect.DeepEqual(got, want) {
		t.Errorf("ParsedNote mismatch:\n got  %+v\n want %+v", got, want)
	}
	var gotAtoms, wantAtoms []map[string]string
	if err := json.Unmarshal([]byte(atoms), &gotAtoms); err != nil {
		t.Fatalf("AtomsJSON %q is not JSON: %v", atoms, err)
	}
	_ = json.Unmarshal([]byte(`[{"type":"decision","text":"Use FTS5"}]`), &wantAtoms)
	if !reflect.DeepEqual(gotAtoms, wantAtoms) {
		t.Errorf("AtomsJSON = %v, want %v", gotAtoms, wantAtoms)
	}
}

// @created-by T020
// @spec FR-006
func TestParseCardNoteGoodNoProject(t *testing.T) {
	raw := readNoteFixture(t, "good/card_no_project.note")
	got, err := ParseCardNote(raw, noteTestOrigin)
	if err != nil {
		t.Fatalf("ParseCardNote: %v", err)
	}
	if got.ProjectSlug != "" || got.ProjectName != "" {
		t.Errorf("project = %q/%q, want empty", got.ProjectSlug, got.ProjectName)
	}
	if got.UID != "01JCX5C0000000000000000000" || got.Type != "note" || got.Importance != 1 || got.Pinned {
		t.Errorf("unexpected fields: %+v", got)
	}
	if got.Title != "A loose note" || got.Summary != "A card without a project." {
		t.Errorf("title/summary = %q/%q", got.Title, got.Summary)
	}
	if len(got.Entities) != 0 || len(got.Links) != 0 {
		t.Errorf("entities/links = %v/%v, want none", got.Entities, got.Links)
	}
	if got.KeywordsRaw != "" || got.QuestionsRaw != "" {
		t.Errorf("keywords/questions = %q/%q, want empty", got.KeywordsRaw, got.QuestionsRaw)
	}
	if got.AtomsJSON != "[]" {
		t.Errorf("AtomsJSON = %q, want []", got.AtomsJSON)
	}
	wantAt := time.Date(2026, 1, 2, 23, 59, 0, 0, time.UTC)
	if !got.OccurredAt.Equal(wantAt) {
		t.Errorf("OccurredAt = %v, want %v", got.OccurredAt, wantAt)
	}
}

// @created-by T020
// @spec FR-006
func TestParseCardNoteMinimalGenerated(t *testing.T) {
	// The optional keys are absent: the note is still valid.
	got, err := ParseCardNote(buildNote(noteTestFields(), noteTestBody), noteTestOrigin)
	if err != nil {
		t.Fatalf("ParseCardNote: %v", err)
	}
	if got.UID != noteTestUID || got.Origin != noteTestOrigin || got.Title != "A title" {
		t.Errorf("unexpected fields: %+v", got)
	}
}

// @created-by T020
// @spec FR-006
func TestParseCardNotePartial(t *testing.T) {
	for _, name := range []string{"partial/body_cut.note", "partial/body_changed.note"} {
		t.Run(name, func(t *testing.T) {
			_, err := ParseCardNote(readNoteFixture(t, name), noteTestOrigin)
			if !errors.Is(err, ErrPartial) {
				t.Fatalf("err = %v, want ErrPartial", err)
			}
		})
	}

	t.Run("generated hash mismatch", func(t *testing.T) {
		raw := buildNote(withField(noteTestFields(), "body_sha256", strconv.Quote(strings.Repeat("0", 64))), noteTestBody)
		if _, err := ParseCardNote(raw, noteTestOrigin); !errors.Is(err, ErrPartial) {
			t.Fatalf("err = %v, want ErrPartial", err)
		}
	})

	t.Run("empty body", func(t *testing.T) {
		// The note was hashed with a body, but the file ends at the closing line.
		raw := buildNote(noteTestFields(), noteTestBody)
		cut := raw[:strings.Index(string(raw), "---\n"+noteTestBody)+len("---\n")]
		if _, err := ParseCardNote(cut, noteTestOrigin); !errors.Is(err, ErrPartial) {
			t.Fatalf("err = %v, want ErrPartial", err)
		}
	})
}

// @created-by T020
// @spec FR-006
func TestParseCardNoteMissingRequiredKey(t *testing.T) {
	required := []string{
		"shodbrain", "format", "uid", "origin", "type", "namespace", "occurred_at",
		"importance", "pinned", "title", "summary", "body_sha256",
	}
	for _, key := range required {
		t.Run(key, func(t *testing.T) {
			fields := withoutField(noteTestFields(), key)
			var raw []byte
			if key == "body_sha256" {
				// buildNote adds the hash when it is missing, so build the note by hand.
				raw = []byte(strings.Replace(string(buildNote(noteTestFields(), noteTestBody)),
					"body_sha256", "other_key", 1))
			} else {
				raw = buildNote(fields, noteTestBody)
			}
			_, err := ParseCardNote(raw, noteTestOrigin)
			if !errors.Is(err, ErrBadFrontmatter) {
				t.Fatalf("err = %v, want ErrBadFrontmatter", err)
			}
		})
	}
}

// @created-by T020
// @spec FR-006
func TestParseCardNoteNotACard(t *testing.T) {
	cases := map[string][]byte{
		"shodbrain is not card": buildNote(withField(noteTestFields(), "shodbrain", "tombstone"), noteTestBody),
		"no frontmatter":        []byte("# Just a note\n\nNo frontmatter.\n"),
		"empty file":            {},
		"unclosed frontmatter":  []byte("---\nshodbrain: card\nformat: 1\n"),
		"garbage line":          []byte("---\nthis is not a property\n---\nbody\n"),
	}
	for name, raw := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := ParseCardNote(raw, noteTestOrigin); !errors.Is(err, ErrBadFrontmatter) {
				t.Fatalf("err = %v, want ErrBadFrontmatter", err)
			}
		})
	}
}

// @created-by T020
// @spec FR-006
func TestParseCardNoteUnknownFormat(t *testing.T) {
	for _, format := range []string{"2", "0", "99"} {
		t.Run(format, func(t *testing.T) {
			raw := buildNote(withField(noteTestFields(), "format", format), noteTestBody)
			if _, err := ParseCardNote(raw, noteTestOrigin); !errors.Is(err, ErrUnknownFormat) {
				t.Fatalf("err = %v, want ErrUnknownFormat", err)
			}
		})
	}
}

// @created-by T020
// @spec FR-006
func TestParseCardNoteOriginMismatch(t *testing.T) {
	other := "01JCY0A1B2C3D4E5F6G7H8J9K0"
	raw := buildNote(noteTestFields(), noteTestBody)
	if _, err := ParseCardNote(raw, other); !errors.Is(err, ErrBadFrontmatter) {
		t.Fatalf("err = %v, want ErrBadFrontmatter", err)
	}
}

// @created-by T020
// @spec FR-006
func TestParseCardNoteBadValues(t *testing.T) {
	cases := []struct {
		name string
		key  string
		val  string
	}{
		{"uid lower case", "uid", `"01jcx5a0000000000000000000"`},
		{"uid too short", "uid", `"01JCX5A00000"`},
		{"uid too long", "uid", `"01JCX5A00000000000000000000"`},
		{"uid has I", "uid", `"01JCX5A000000000000000000I"`},
		{"uid has U", "uid", `"01JCX5A000000000000000000U"`},
		{"uid empty", "uid", `""`},
		{"importance zero", "importance", "0"},
		{"importance five", "importance", "5"},
		{"importance negative", "importance", "-1"},
		{"importance not a number", "importance", `"high"`},
		{"pinned not a bool", "pinned", `"yes"`},
		{"title empty", "title", `""`},
		{"summary empty", "summary", `""`},
		{"occurred_at not RFC 3339", "occurred_at", `"2026-11-10"`},
		{"occurred_at garbage", "occurred_at", `"yesterday"`},
		{"type empty", "type", `""`},
		{"namespace empty", "namespace", `""`},
		{"type unknown", "type", `"Type From A Newer Version"`},
		{"occurred_at zero time", "occurred_at", `"0001-01-01T00:00:00Z"`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			raw := buildNote(withField(noteTestFields(), tc.key, tc.val), noteTestBody)
			if _, err := ParseCardNote(raw, noteTestOrigin); !errors.Is(err, ErrBadFrontmatter) {
				t.Fatalf("err = %v, want ErrBadFrontmatter", err)
			}
		})
	}

	t.Run("origin is not a ULID", func(t *testing.T) {
		bad := "01JCX4ZK8Q2M7N3P5R6S8T9V0L" // L is not in the alphabet
		raw := buildNote(withField(noteTestFields(), "origin", strconv.Quote(bad)), noteTestBody)
		// The folder id is the same bad value, so only the ULID rule can refuse it.
		if _, err := ParseCardNote(raw, bad); !errors.Is(err, ErrBadFrontmatter) {
			t.Fatalf("err = %v, want ErrBadFrontmatter", err)
		}
	})

	t.Run("importance bounds are accepted", func(t *testing.T) {
		for _, n := range []string{"1", "2", "3", "4"} {
			raw := buildNote(withField(noteTestFields(), "importance", n), noteTestBody)
			if _, err := ParseCardNote(raw, noteTestOrigin); err != nil {
				t.Errorf("importance %s: %v", n, err)
			}
		}
	})
}

// @created-by T020
// @spec FR-006
func TestParseCardNoteBadLists(t *testing.T) {
	// A block list is written as a key without a value, then list items.
	build := func(listKey string, items ...string) []byte {
		var b strings.Builder
		for _, it := range items {
			b.WriteString("  - " + strconv.Quote(it) + "\n")
		}
		fields := noteTestFields()
		// Put the list before body_sha256 by building the head by hand.
		head := string(buildNote(fields, noteTestBody))
		idx := strings.Index(head, "body_sha256:")
		return []byte(head[:idx] + listKey + ":\n" + b.String() + head[idx:])
	}

	for name, raw := range map[string][]byte{
		"link without uid":       build("links", "fixes"),
		"link uid not a ULID":    build("links", "fixes not-a-uid@"+noteTestOrigin),
		"link origin not a ULID": build("links", "fixes "+noteTestUID+"@bad"),
		"entity without kind":    build("entity_refs", "SQLite"),
		"entity with empty name": build("entity_refs", "tech:"),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := ParseCardNote(raw, noteTestOrigin); !errors.Is(err, ErrBadFrontmatter) {
				t.Fatalf("err = %v, want ErrBadFrontmatter", err)
			}
		})
	}
}

// @created-by T020
// @spec FR-006
func TestParseCardNoteIgnoresUnknownKeys(t *testing.T) {
	fields := withField(noteTestFields(), "future_key", `"from a newer version"`)
	fields = withField(fields, "future_list", "[]")
	got, err := ParseCardNote(buildNote(fields, noteTestBody), noteTestOrigin)
	if err != nil {
		t.Fatalf("ParseCardNote: %v", err)
	}
	if got.UID != noteTestUID {
		t.Errorf("UID = %q, want %q", got.UID, noteTestUID)
	}
}

// @created-by T020
// @spec FR-006
func TestParseCardNoteBodyHashCoversAllBytes(t *testing.T) {
	// The body keeps CRLF and a missing final newline: the hash covers the bytes as written.
	body := "\r\n# A title\r\n\r\nBody without a final newline"
	raw := buildNote(noteTestFields(), body)
	got, err := ParseCardNote(raw, noteTestOrigin)
	if err != nil {
		t.Fatalf("ParseCardNote: %v", err)
	}
	sum := sha256.Sum256([]byte(body))
	if got.BodySHA256 != hex.EncodeToString(sum[:]) {
		t.Errorf("BodySHA256 = %q, want %q", got.BodySHA256, hex.EncodeToString(sum[:]))
	}
}

// @created-by T020
// @spec FR-013
func TestParseCardNoteRedactsTextFields(t *testing.T) {
	secret := noteTestSecret()
	if strings.Contains(redact.Default().Redact(secret).Text, secret) {
		t.Fatal("test secret is not masked by redact.Default(): fix noteTestSecret")
	}
	withSecret := func(prefix string) string { return prefix + " " + secret + " end" }

	atoms := func() string {
		b, _ := json.Marshal([]map[string]string{{"type": "decision", "text": withSecret("atom")}})
		return strconv.Quote(string(b))
	}

	listNote := func(key, item string) []byte {
		head := string(buildNote(noteTestFields(), noteTestBody))
		idx := strings.Index(head, "body_sha256:")
		return []byte(head[:idx] + key + ":\n  - " + strconv.Quote(item) + "\n" + head[idx:])
	}

	cases := []struct {
		name  string
		raw   []byte
		field func(ParsedNote) string
	}{
		{
			"title",
			buildNote(withField(noteTestFields(), "title", strconv.Quote(withSecret("title"))), noteTestBody),
			func(p ParsedNote) string { return p.Title },
		},
		{
			"summary",
			buildNote(withField(noteTestFields(), "summary", strconv.Quote(withSecret("summary"))), noteTestBody),
			func(p ParsedNote) string { return p.Summary },
		},
		{
			"keywords_raw",
			buildNote(withField(noteTestFields(), "keywords_raw", strconv.Quote(withSecret("kw"))), noteTestBody),
			func(p ParsedNote) string { return p.KeywordsRaw },
		},
		{
			"questions_raw",
			buildNote(withField(noteTestFields(), "questions_raw", strconv.Quote(withSecret("why"))), noteTestBody),
			func(p ParsedNote) string { return p.QuestionsRaw },
		},
		{
			"atoms_json",
			buildNote(withField(noteTestFields(), "atoms_json", atoms()), noteTestBody),
			func(p ParsedNote) string { return p.AtomsJSON },
		},
		{
			"project_name",
			buildNote(withField(withField(noteTestFields(), "project", `"proj"`), "project_name",
				strconv.Quote(withSecret("proj"))), noteTestBody),
			func(p ParsedNote) string { return p.ProjectName },
		},
		{
			"project slug",
			buildNote(withField(noteTestFields(), "project", strconv.Quote(withSecret("slug"))), noteTestBody),
			func(p ParsedNote) string { return p.ProjectSlug },
		},
		{
			"namespace",
			buildNote(withField(noteTestFields(), "namespace", strconv.Quote(withSecret("ns"))), noteTestBody),
			func(p ParsedNote) string { return p.Namespace },
		},
		{
			"link relation",
			listNote("links", secret+" "+noteTestUID+"@"+noteTestOrigin),
			func(p ParsedNote) string {
				if len(p.Links) != 1 {
					return ""
				}
				return p.Links[0].Relation
			},
		},
		{
			"entity name",
			listNote("entity_refs", "tech:"+withSecret("name")),
			func(p ParsedNote) string {
				if len(p.Entities) != 1 {
					return ""
				}
				return p.Entities[0].Name
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ParseCardNote(tc.raw, noteTestOrigin)
			if err != nil {
				t.Fatalf("ParseCardNote: %v", err)
			}
			text := tc.field(got)
			if text == "" {
				t.Fatalf("field %s is empty: %+v", tc.name, got)
			}
			if strings.Contains(text, secret) {
				t.Errorf("field %s still holds the secret: %q", tc.name, text)
			}
			if !strings.Contains(text, "[REDACTED:") {
				t.Errorf("field %s has no redaction marker: %q", tc.name, text)
			}
		})
	}
}

// @created-by T033
// @spec FR-013
func TestParseCardNoteSecretInTypeIsRejected(t *testing.T) {
	secret := noteTestSecret()
	raw := buildNote(withField(noteTestFields(), "type", strconv.Quote(secret)), noteTestBody)
	_, err := ParseCardNote(raw, noteTestOrigin)
	if !errors.Is(err, ErrBadFrontmatter) {
		t.Fatalf("err = %v, want ErrBadFrontmatter", err)
	}
	if strings.Contains(err.Error(), secret) {
		t.Errorf("the error holds the secret: %v", err)
	}
}
