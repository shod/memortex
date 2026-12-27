package outcome

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/pkg/redact"
)

// fakeNoteStore records the notes it receives.
//
// @created-by T006
type fakeNoteStore struct {
	got []store.NoteRecord
	ids store.NoteIDs
	err error
}

// RecordNote saves the record and returns the canned result.
//
// @created-by T006
func (f *fakeNoteStore) RecordNote(_ context.Context, rec store.NoteRecord) (store.NoteIDs, error) {
	f.got = append(f.got, rec)
	return f.ids, f.err
}

// newNoteRecorder returns a recorder on a fake store with a fixed clock.
//
// @created-by T006
func newNoteRecorder(fs *fakeNoteStore) *NoteRecorder {
	return &NoteRecorder{
		Store:    fs,
		Redactor: redact.Default(),
		Now:      func() time.Time { return buildAt },
	}
}

// TestNoteRecorderValid checks that a valid note reaches the store once, with
// the normalized project and the key of the masked input.
//
// @created-by T006
// @spec FR-001
func TestNoteRecorderValid(t *testing.T) {
	fs := &fakeNoteStore{ids: store.NoteIDs{CardID: 7}}
	in := NoteInput{Text: "use sqlite", Type: "decision", Reason: "simple", Project: " Stargazer ", Tags: []string{"db"}}

	ids, problems, err := newNoteRecorder(fs).Record(t.Context(), in)
	if err != nil || len(problems) > 0 {
		t.Fatalf("Record: problems = %+v, err = %v", problems, err)
	}
	if ids.CardID != 7 {
		t.Errorf("ids = %+v, want card 7", ids)
	}
	if len(fs.got) != 1 {
		t.Fatalf("store calls = %d, want 1", len(fs.got))
	}
	rec := fs.got[0]
	in.Project = "stargazer"
	if want := NoteHash(MaskNote(in, redact.Default())); rec.Key != want {
		t.Errorf("Key = %q, want %q", rec.Key, want)
	}
	if rec.Project != "stargazer" || rec.Type != "decision" || rec.Summary != "use sqlite" {
		t.Errorf("record = %+v", rec)
	}
	if !rec.At.Equal(buildAt.UTC()) {
		t.Errorf("At = %v, want %v", rec.At, buildAt.UTC())
	}
}

// TestNoteRecorderInvalid checks that invalid input returns problems and
// stores nothing.
//
// @created-by T006
// @spec FR-001
func TestNoteRecorderInvalid(t *testing.T) {
	fs := &fakeNoteStore{}

	ids, problems, err := newNoteRecorder(fs).Record(t.Context(), NoteInput{Text: "  "})
	if err != nil {
		t.Fatalf("Record: %v", err)
	}
	if len(problems) == 0 {
		t.Fatal("want field problems for an empty text")
	}
	if ids != (store.NoteIDs{}) {
		t.Errorf("ids = %+v, want zero", ids)
	}
	if len(fs.got) != 0 {
		t.Errorf("store calls = %d, want 0", len(fs.got))
	}
}

// TestNoteRecorderMasksSecrets checks that a secret is masked before the store.
//
// @created-by T006
// @spec FR-001
func TestNoteRecorderMasksSecrets(t *testing.T) {
	fs := &fakeNoteStore{}
	secret := "AKIAIOSFODNN7EXAMPLE"

	_, problems, err := newNoteRecorder(fs).Record(t.Context(), NoteInput{Text: "key is " + secret})
	if err != nil || len(problems) > 0 {
		t.Fatalf("Record: problems = %+v, err = %v", problems, err)
	}
	if len(fs.got) != 1 {
		t.Fatalf("store calls = %d, want 1", len(fs.got))
	}
	if strings.Contains(fs.got[0].Summary, secret) || !strings.Contains(fs.got[0].Summary, "[REDACTED:") {
		t.Errorf("summary not masked: %q", fs.got[0].Summary)
	}
}

// TestNoteRecorderStoreError checks that a store error is passed through.
//
// @created-by T006
// @spec FR-001
func TestNoteRecorderStoreError(t *testing.T) {
	boom := errors.New("boom")
	fs := &fakeNoteStore{err: boom}

	ids, problems, err := newNoteRecorder(fs).Record(t.Context(), NoteInput{Text: "x"})
	if !errors.Is(err, boom) {
		t.Errorf("err = %v, want boom", err)
	}
	if len(problems) != 0 || ids != (store.NoteIDs{}) {
		t.Errorf("ids = %+v, problems = %+v, want zero", ids, problems)
	}
}

// TestNoteRecorderDuplicate checks that a duplicate result is passed through.
//
// @created-by T006
// @spec FR-001
func TestNoteRecorderDuplicate(t *testing.T) {
	fs := &fakeNoteStore{ids: store.NoteIDs{CardID: 3, Duplicate: true}}

	ids, _, err := newNoteRecorder(fs).Record(t.Context(), NoteInput{Text: "x"})
	if err != nil {
		t.Fatalf("Record: %v", err)
	}
	if ids != (store.NoteIDs{CardID: 3, Duplicate: true}) {
		t.Errorf("ids = %+v", ids)
	}
}

// TestNoteRecorderNowDefault checks that Now defaults to time.Now.
//
// @created-by T006
// @spec FR-001
func TestNoteRecorderNowDefault(t *testing.T) {
	fs := &fakeNoteStore{}
	rec := &NoteRecorder{Store: fs, Redactor: redact.Default()}

	before := time.Now().UTC()
	if _, _, err := rec.Record(t.Context(), NoteInput{Text: "x"}); err != nil {
		t.Fatalf("Record: %v", err)
	}
	at := fs.got[0].At
	if at.Before(before) || at.After(time.Now().UTC()) {
		t.Errorf("At = %v, want about now", at)
	}
}
