package store

import (
	"context"
	"database/sql"
	"time"
)

// slowTxThreshold is the time after which a write transaction is logged as slow.
// A transaction that takes exactly this time is not slow.
//
// @created-by T002
const slowTxThreshold = 2 * time.Second

// The operation names that the slow transaction warning can hold.
//
// @created-by T003
const (
	opApplyCardResult = "apply_card_result"
	opLinkCardEntity  = "link_card_entity"
	opImportChunk     = "import_chunk"
)

// beginTimed begins a write transaction for the operation op. The caller defers
// the returned function in place of the deferred rollback. That function rolls
// back the transaction (no effect after a commit) and logs a warning when the
// transaction held the connection for more than slowTxThreshold.
//
// The time starts when the transaction has the connection, so the wait for the
// connection does not count. The log holds op and the duration only, so op must
// be a constant name, never collected text or an id.
//
// The error of BeginTx is returned without a wrap: each caller adds its own text.
//
// @created-by T001
// @modified-by T002
func (s *Store) beginTimed(ctx context.Context, op string) (*sql.Tx, func(), error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, nil, err
	}
	start := s.now()
	done := func() {
		_ = tx.Rollback()
		if took := s.now().Sub(start); took > slowTxThreshold {
			s.logger.WarnContext(ctx, "store: slow transaction", "op", op, "duration_ms", took.Milliseconds())
		}
	}
	return tx, done, nil
}
