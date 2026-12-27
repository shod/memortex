package outcome

import (
	"context"
	"strings"
	"time"

	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/pkg/redact"
)

// NoteStore is the part of the store that the note recorder needs.
//
// @created-by T006
type NoteStore interface {
	RecordNote(ctx context.Context, rec store.NoteRecord) (store.NoteIDs, error)
}

// NoteRecorder stores manual notes: validate, mask secrets, hash, build, store.
//
// @created-by T006
// @spec FR-001
type NoteRecorder struct {
	Store    NoteStore
	Redactor *redact.Redactor
	// Now gives the call time. It defaults to time.Now.
	Now func() time.Time
}

// Record validates and stores one note. Invalid input returns the field
// problems and stores nothing. The same note stored twice returns the
// existing id with Duplicate set.
//
// @created-by T006
// @spec FR-001
func (r *NoteRecorder) Record(ctx context.Context, in NoteInput) (store.NoteIDs, []FieldProblem, error) {
	// The project slug is trimmed and lower-cased once (research R4).
	in.Project = strings.ToLower(strings.TrimSpace(in.Project))
	if problems := ValidateNote(in); len(problems) > 0 {
		return store.NoteIDs{}, problems, nil
	}
	masked := MaskNote(in, r.Redactor)
	now := time.Now
	if r.Now != nil {
		now = r.Now
	}
	ids, err := r.Store.RecordNote(ctx, BuildNote(masked, now().UTC()))
	if err != nil {
		return store.NoteIDs{}, nil, err
	}
	return ids, nil, nil
}
