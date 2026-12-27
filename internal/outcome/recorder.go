package outcome

import (
	"context"
	"strings"
	"time"

	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/pkg/redact"
)

// Store is the part of the store that the recorder needs.
//
// @created-by T039
type Store interface {
	RecordOutcome(ctx context.Context, rec store.OutcomeRecord) (store.OutcomeIDs, error)
}

// Recorder stores agent outcomes: validate, mask secrets, hash, build, store.
//
// @created-by T039
// @spec FR-043, FR-044
type Recorder struct {
	Store    Store
	Redactor *redact.Redactor
	// Now gives the call time. It defaults to time.Now.
	Now func() time.Time
}

// Record validates and stores one outcome. Invalid input returns the field
// problems and stores nothing. The same outcome stored twice returns the
// existing ids with Duplicate set.
//
// @created-by T039
// @spec FR-043, FR-044
func (r *Recorder) Record(ctx context.Context, in Input) (store.OutcomeIDs, []FieldProblem, error) {
	// The project slug is trimmed and lower-cased once (research R4).
	in.Project = strings.ToLower(strings.TrimSpace(in.Project))
	if problems := Validate(in); len(problems) > 0 {
		return store.OutcomeIDs{}, problems, nil
	}
	masked := Mask(in, r.Redactor)
	now := time.Now
	if r.Now != nil {
		now = r.Now
	}
	ids, err := r.Store.RecordOutcome(ctx, Build(masked, now().UTC()))
	if err != nil {
		return store.OutcomeIDs{}, nil, err
	}
	return ids, nil, nil
}
