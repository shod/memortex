package outcome

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/pkg/redact"
)

// NoteInput is one manual note or decision as the user typed it.
//
// @created-by T004
// @spec FR-001
type NoteInput struct {
	Text    string   `json:"text"`
	Type    string   `json:"type,omitempty"`
	Reason  string   `json:"reason,omitempty"`
	Project string   `json:"project,omitempty"`
	Tags    []string `json:"tags,omitempty"`
}

// Limits of the note rules (FR-001). Lengths count runes.
const (
	maxNoteTextRunes   = 2000
	maxNoteReasonRunes = 1000
	maxNoteTags        = 10
	noteTypeNote       = "note"
	noteTypeDecision   = "decision"
)

// noteType returns the type of the note; an empty type means a plain note.
func noteType(t string) string {
	if t == "" {
		return noteTypeNote
	}
	return t
}

// ValidateNote checks the note rules. It returns one FieldProblem per bad
// field, sorted by name. An empty result means the note is valid.
//
// @created-by T005
// @spec FR-001
func ValidateNote(in NoteInput) []FieldProblem {
	out := []FieldProblem{}
	add := func(name, problem string) {
		out = append(out, FieldProblem{Name: name, Problem: problem})
	}

	if n := runeLen(strings.TrimSpace(in.Text)); n < 1 || n > maxNoteTextRunes {
		add("text", "must be 1-2000 characters")
	}
	typ := noteType(in.Type)
	if typ != noteTypeNote && typ != noteTypeDecision {
		add("type", "must be note or decision")
	}
	reason := strings.TrimSpace(in.Reason)
	switch {
	case reason != "" && typ != noteTypeDecision:
		add("reason", "is allowed only for type decision")
	case runeLen(reason) > maxNoteReasonRunes:
		add("reason", "must be at most 1000 characters")
	}
	if in.Project != "" {
		if p := checkProject(in.Project); p != "" {
			add("project", p)
		}
	}
	if len(in.Tags) > maxNoteTags {
		add("tags", "must have at most 10 items")
	}
	for i, tag := range in.Tags {
		if n := runeLen(tag); n < 1 || n > maxTagRunes {
			add("tags["+strconv.Itoa(i)+"]", "must be 1-50 characters")
		} else if strings.ContainsFunc(tag, unicode.IsSpace) {
			add("tags["+strconv.Itoa(i)+"]", "must be 1-50 characters with no spaces")
		}
	}

	sort.SliceStable(out, func(a, b int) bool { return out[a].Name < out[b].Name })
	return out
}

// MaskNote returns a copy of the note with every secret in the text, the
// reason and the tags replaced by a redaction marker. The input stays unchanged.
//
// @created-by T005
// @spec FR-001
func MaskNote(in NoteInput, r *redact.Redactor) NoteInput {
	mask := func(s string) string { return r.Redact(s).Text }
	out := NoteInput{Text: mask(in.Text), Type: in.Type, Reason: mask(in.Reason), Project: in.Project}
	if in.Tags != nil {
		out.Tags = make([]string, len(in.Tags))
		for i, t := range in.Tags {
			out.Tags[i] = mask(t)
		}
	}
	return out
}

// NoteHash returns the note key: "note:" and the hex sha256 of type, project
// and text. The reason and the tags are not part of the key. Call it on the
// masked input. It uses the stored form of each field: an empty type is a
// note, the project is trimmed and lower-cased, the text is trimmed.
//
// @created-by T005
// @spec FR-001
func NoteHash(in NoteInput) string {
	key := noteType(in.Type) + "\n" + strings.ToLower(strings.TrimSpace(in.Project)) + "\n" +
		strings.TrimSpace(in.Text)
	sum := sha256.Sum256([]byte(key))
	return "note:" + hex.EncodeToString(sum[:])
}

// BuildNote builds the record to store. The project is trimmed and
// lower-cased, the time is converted to UTC and an empty type is a note.
//
// @created-by T005
// @spec FR-001
func BuildNote(in NoteInput, at time.Time) store.NoteRecord {
	text := strings.TrimSpace(in.Text)
	atoms := []atom{}
	if reason := strings.TrimSpace(in.Reason); reason != "" {
		atoms = append(atoms, atom{Type: "reason", Text: reason})
	}
	atomsJSON, err := json.Marshal(atoms)
	if err != nil { // a slice of two strings never fails to encode
		atomsJSON = []byte("[]")
	}
	var tags []string
	for _, t := range in.Tags {
		if t = strings.ToLower(strings.TrimSpace(t)); t != "" {
			tags = append(tags, t)
		}
	}
	return store.NoteRecord{
		Key:       NoteHash(in),
		Project:   strings.ToLower(strings.TrimSpace(in.Project)),
		Type:      noteType(in.Type),
		Title:     titleOf(text),
		Summary:   text,
		AtomsJSON: string(atomsJSON),
		Keywords:  strings.Join(tags, " "),
		Tags:      tags,
		At:        at.UTC(),
	}
}
