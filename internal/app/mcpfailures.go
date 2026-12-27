package app

import (
	"context"
	"time"

	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/pkg/apiproto"
	"github.com/shod/memortex/pkg/redact"
)

// Length limits for the stored failure text, in characters (FR-052).
const (
	mcpFailureToolMax  = 100
	mcpFailureErrorMax = 300
)

// mcpFailureRecorder stores failed MCP tool calls for POST /mcp/failures. It
// masks the text with the default redactor, cuts it and writes it with the
// read-write store.
//
// @created-by T054
// @spec FR-052
type mcpFailureRecorder struct {
	st    *store.Store
	redor *redact.Redactor
	now   func() time.Time
}

// newMCPFailureRecorder builds the recorder with the default redactor and the
// daemon clock.
//
// @created-by T054
// @spec FR-052
func newMCPFailureRecorder(st *store.Store) *mcpFailureRecorder {
	return &mcpFailureRecorder{st: st, redor: redact.Default(), now: time.Now}
}

// RecordMCPFailure masks tool and error, cuts them to 100 and 300 characters
// and stores one row. The API handler rejects a zero report time.
//
// @created-by T054
// @spec FR-052
func (m *mcpFailureRecorder) RecordMCPFailure(ctx context.Context, report apiproto.MCPFailureReport) error {
	return m.st.AddMCPFailure(ctx, store.MCPFailure{
		Tool:     cutRunes(m.redor.Redact(report.Tool).Text, mcpFailureToolMax),
		Error:    cutRunes(m.redor.Redact(report.Error).Text, mcpFailureErrorMax),
		FailedAt: report.At.Time,
	}, m.now())
}

// cutRunes keeps the first max characters of s. Masking runs before the cut,
// so the cut never leaves a part of a secret.
//
// @created-by T054
// @spec FR-052
func cutRunes(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max])
}
