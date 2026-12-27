package store

import "context"

// Probe step names reported by WriteProbe and by ProbeError.Step.
//
// @created-by T012
const (
	// ProbeStepInsert is the step that inserts the probe row.
	ProbeStepInsert = "insert"
	// ProbeStepRead is the step that reads the probe row back.
	ProbeStepRead = "read"
	// ProbeStepRollback is the step that rolls the transaction back.
	ProbeStepRollback = "rollback"
)

// Key and value of the probe row. The key is not a real setting name.
//
// @created-by T015
const (
	probeKey   = "_doctor.write_probe"
	probeValue = "probe"
)

// ProbeError reports the step of the write probe that failed. Msg is safe to show to a
// user and to send over the API: it holds no file path and no secret.
//
// @created-by T012
// @spec FR-60
type ProbeError struct {
	// Step is the failed step: ProbeStepInsert, ProbeStepRead or ProbeStepRollback.
	Step string
	// Msg is a safe, redacted error text.
	Msg string
}

// Error returns the safe error text.
//
// @created-by T012
func (e *ProbeError) Error() string { return e.Msg }

// WriteProbe runs one writer transaction that inserts a probe row, reads it back and
// rolls the transaction back, so no row stays in the database. It returns the steps that
// passed, in order. When a step fails, it returns the steps that passed before it and a
// *ProbeError that names the failed step.
//
// The probe row goes into the existing settings table (two small columns, no triggers,
// no FTS index), so the probe touches the real write path of the database file. The
// transaction always rolls back, so no settings row, card or event stays. The error text
// is a fixed safe sentence: the SQLite reason can hold a file path, and the store may not
// import the redact package (see .go-arch-lint.yml).
//
// @created-by T012
// @modified-by T015
// @spec FR-60
func (s *Store) WriteProbe(ctx context.Context) (steps []string, err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, &ProbeError{Step: ProbeStepInsert, Msg: "the database refused to start a write transaction"}
	}
	// The transaction never commits. A rollback after a successful Rollback is a no-op.
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx,
		"INSERT INTO settings(key, value) VALUES (?, ?)", probeKey, probeValue); err != nil {
		return steps, &ProbeError{Step: ProbeStepInsert, Msg: "the database refused the write"}
	}
	steps = append(steps, ProbeStepInsert)

	var got string
	if err := tx.QueryRowContext(ctx,
		"SELECT value FROM settings WHERE key = ?", probeKey).Scan(&got); err != nil || got != probeValue {
		return steps, &ProbeError{Step: ProbeStepRead, Msg: "the database did not return the probe row"}
	}
	steps = append(steps, ProbeStepRead)

	if err := tx.Rollback(); err != nil {
		return steps, &ProbeError{Step: ProbeStepRollback, Msg: "the database could not roll the probe back"}
	}
	steps = append(steps, ProbeStepRollback)
	return steps, nil
}
