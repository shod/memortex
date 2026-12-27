package example

import (
	"context"
	"fmt"

	"github.com/shod/memortex/ext"
)

// statusBlock is the JSON block of the module in `status --json` and GET /status.
//
// @created-by T029
type statusBlock struct {
	Notes int `json:"notes"`
}

// readNoteCount counts the notes through the read-only database.
//
// @created-by T029
func readNoteCount(ctx context.Context, c ext.StatusContext) (int, error) {
	var n int
	err := c.Read(ctx, func(q ext.Queryer) error {
		return q.QueryRowContext(ctx, `SELECT COUNT(*) FROM example_notes`).Scan(&n)
	})
	return n, err
}

// statusLines is the line of the module in the text of `memortex status`.
//
// @created-by T029
func statusLines(ctx context.Context, c ext.StatusContext) ([]string, error) {
	n, err := readNoteCount(ctx, c)
	if err != nil {
		return nil, err
	}
	return []string{fmt.Sprintf("example: %d notes", n)}, nil
}

// statusJSON is the value of modules.example.
//
// @created-by T029
func statusJSON(ctx context.Context, c ext.StatusContext) (any, error) {
	n, err := readNoteCount(ctx, c)
	if err != nil {
		return nil, err
	}
	return statusBlock{Notes: n}, nil
}
