package brainsync

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/pkg/redact"
)

// Errors that ParseCardNote returns. Callers test them with errors.Is.
var (
	// ErrPartial reports a note whose body does not match body_sha256: the
	// file is cut or half written and must be read again later (research R7).
	ErrPartial = errors.New("brainsync: partial note")
	// ErrBadFrontmatter reports a note with frontmatter that does not parse,
	// a missing required key, or a bad value (warning kind bad_frontmatter).
	ErrBadFrontmatter = errors.New("brainsync: bad frontmatter")
	// ErrUnknownFormat reports a note with a format version other than 1
	// (warning kind unknown_format).
	ErrUnknownFormat = errors.New("brainsync: unknown note format")
)

// EntityRef is one entity of a card note, read from an entity_refs item
// "kind:display name".
//
// @created-by T020
// @spec FR-006
type EntityRef struct {
	Kind string
	Name string
}

// NoteLink is one manual outgoing link of a card note, read from a links item
// "<relation> <uid>@<origin>".
//
// @created-by T020
// @spec FR-006
type NoteLink struct {
	Relation string
	UID      string
	Origin   string
}

// ParsedNote is a validated and redacted card note, ready to map to a store
// import card. Every text field has passed redact.Default().
//
// @created-by T020
// @spec FR-006
// @spec FR-013
type ParsedNote struct {
	UID          string
	Origin       string
	Type         string
	Namespace    string
	ProjectSlug  string // empty for a card without a project
	ProjectName  string // empty for a card without a project
	OccurredAt   time.Time
	Importance   int
	Pinned       bool
	Title        string
	Summary      string
	KeywordsRaw  string
	QuestionsRaw string
	AtomsJSON    string // the stored atom JSON, atom texts redacted
	Entities     []EntityRef
	Links        []NoteLink // manual outgoing links only
	BodySHA256   string     // hex SHA-256 of the body, as written in the note
}

// ParseCardNote validates one card note read from the sync folder of the
// instance folderInstanceID and returns its fields with every text field
// redacted. The body hash is checked before the other values, so a cut file
// gives ErrPartial. The input comes from other machines: the function never
// panics, and its error messages name the failed key but never its value.
//
// @created-by T020
// @modified-by T027
// @modified-by T033
// @spec FR-006
// @spec FR-013
// @spec FR-015
func ParseCardNote(raw []byte, folderInstanceID string) (ParsedNote, error) {
	fm, body, err := ParseFrontmatter(raw)
	if err != nil {
		return ParsedNote{}, fmt.Errorf("%w: %w", ErrBadFrontmatter, err)
	}
	if marker, _ := fm.String("shodbrain"); marker != "card" {
		return ParsedNote{}, badKey("shodbrain", "must be card")
	}
	format, ok := fm.Int("format")
	if !ok {
		return ParsedNote{}, badKey("format", "missing or not an integer")
	}
	if format != 1 {
		return ParsedNote{}, fmt.Errorf("%w: format %d", ErrUnknownFormat, format)
	}
	wantHash, ok := fm.String("body_sha256")
	if !ok || wantHash == "" {
		return ParsedNote{}, badKey("body_sha256", "missing")
	}
	sum := sha256.Sum256(body)
	gotHash := hex.EncodeToString(sum[:])
	if !strings.EqualFold(gotHash, wantHash) {
		return ParsedNote{}, fmt.Errorf("%w: body does not match body_sha256", ErrPartial)
	}

	n := ParsedNote{BodySHA256: wantHash}
	if n.UID, err = requiredULID(fm, "uid"); err != nil {
		return ParsedNote{}, err
	}
	if n.Origin, err = requiredULID(fm, "origin"); err != nil {
		return ParsedNote{}, err
	}
	if n.Origin != folderInstanceID {
		return ParsedNote{}, badKey("origin", "differs from the instance folder")
	}
	for _, f := range []struct {
		key string
		dst *string
	}{{"type", &n.Type}, {"namespace", &n.Namespace}} {
		if *f.dst, err = requiredString(fm, f.key); err != nil {
			return ParsedNote{}, err
		}
	}
	at, err := requiredString(fm, "occurred_at")
	if err != nil {
		return ParsedNote{}, err
	}
	if n.OccurredAt, err = time.Parse(time.RFC3339Nano, at); err != nil {
		return ParsedNote{}, badKey("occurred_at", "not an RFC 3339 time")
	}
	if n.OccurredAt.IsZero() {
		return ParsedNote{}, badKey("occurred_at", "zero time")
	}
	if !store.ValidCardType(n.Type) {
		return ParsedNote{}, badKey("type", "unknown card type")
	}
	imp, ok := fm.Int("importance")
	if !ok || imp < 1 || imp > 4 {
		return ParsedNote{}, badKey("importance", "must be an integer from 1 to 4")
	}
	n.Importance = int(imp)
	if n.Pinned, ok = fm.Bool("pinned"); !ok {
		return ParsedNote{}, badKey("pinned", "missing or not a boolean")
	}
	if n.Title, err = requiredString(fm, "title"); err != nil {
		return ParsedNote{}, err
	}
	if n.Summary, err = requiredString(fm, "summary"); err != nil {
		return ParsedNote{}, err
	}
	n.ProjectSlug, _ = fm.String("project")
	n.ProjectName, _ = fm.String("project_name")
	n.KeywordsRaw, _ = fm.String("keywords_raw")
	n.QuestionsRaw, _ = fm.String("questions_raw")
	atoms, _ := fm.String("atoms_json")
	if n.AtomsJSON, err = redactAtoms(atoms); err != nil {
		return ParsedNote{}, err
	}
	if n.Entities, err = parseEntityRefs(fm); err != nil {
		return ParsedNote{}, err
	}
	if n.Links, err = parseNoteLinks(fm); err != nil {
		return ParsedNote{}, err
	}

	r := redact.Default()
	for _, p := range []*string{&n.Title, &n.Summary, &n.KeywordsRaw, &n.QuestionsRaw, &n.ProjectName} {
		*p = r.Redact(*p).Text
	}
	// The slug and the namespace are validated by the store; a value that
	// holds a secret is masked and then fails there as an unusable value.
	for _, p := range []*string{&n.ProjectSlug, &n.Namespace} {
		*p = r.Redact(*p).Text
	}
	for i := range n.Entities {
		n.Entities[i].Name = r.Redact(n.Entities[i].Name).Text
	}
	for i := range n.Links {
		n.Links[i].Relation = r.Redact(n.Links[i].Relation).Text
	}
	return n, nil
}

// badKey builds an ErrBadFrontmatter error that names the key, not its value.
func badKey(key, why string) error {
	return fmt.Errorf("%w: key %s: %s", ErrBadFrontmatter, key, why)
}

// requiredString returns a non-empty string value of key.
func requiredString(fm Frontmatter, key string) (string, error) {
	s, ok := fm.String(key)
	if !ok || strings.TrimSpace(s) == "" {
		return "", badKey(key, "missing or empty")
	}
	return s, nil
}

// requiredULID returns the value of key when it is a valid ULID.
func requiredULID(fm Frontmatter, key string) (string, error) {
	s, ok := fm.String(key)
	if !ok || !ValidULID(s) {
		return "", badKey(key, "missing or not a ULID")
	}
	return s, nil
}

// redactAtoms checks the stored atom JSON and redacts the "text" value of
// every atom. An empty value gives "[]". The JSON is encoded again.
func redactAtoms(s string) (string, error) {
	if strings.TrimSpace(s) == "" {
		return "[]", nil
	}
	var atoms []map[string]any
	if err := json.Unmarshal([]byte(s), &atoms); err != nil {
		return "", badKey("atoms_json", "not a JSON list of objects")
	}
	r := redact.Default()
	for _, atom := range atoms {
		if text, ok := atom["text"].(string); ok {
			atom["text"] = r.Redact(text).Text
		}
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(atoms); err != nil {
		return "", badKey("atoms_json", "cannot be encoded")
	}
	return strings.TrimSuffix(buf.String(), "\n"), nil
}

// parseEntityRefs reads the entity_refs list, items "kind:display name".
func parseEntityRefs(fm Frontmatter) ([]EntityRef, error) {
	items, _ := fm.List("entity_refs")
	var out []EntityRef
	for _, it := range items {
		kind, name, ok := strings.Cut(it, ":")
		name = strings.TrimSpace(name)
		if !ok || strings.TrimSpace(kind) == "" || name == "" {
			return nil, badKey("entity_refs", "item is not kind:name")
		}
		out = append(out, EntityRef{Kind: strings.TrimSpace(kind), Name: name})
	}
	return out, nil
}

// parseNoteLinks reads the links list, items "<relation> <uid>@<origin>".
func parseNoteLinks(fm Frontmatter) ([]NoteLink, error) {
	items, _ := fm.List("links")
	var out []NoteLink
	for _, it := range items {
		relation, target, ok := strings.Cut(it, " ")
		uid, origin, ok2 := strings.Cut(target, "@")
		if !ok || !ok2 || relation == "" || !ValidULID(uid) || !ValidULID(origin) {
			return nil, badKey("links", "item is not <relation> <uid>@<origin>")
		}
		out = append(out, NoteLink{Relation: relation, UID: uid, Origin: origin})
	}
	return out, nil
}
