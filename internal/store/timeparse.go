package store

import (
	"fmt"
	"time"
)

// parseStoredTime parses a stored RFC 3339 time and returns it in UTC. The error names no
// stored text.
//
// @created-by T010
// @modified-by T064
func parseStoredTime(v string) (time.Time, error) {
	t, err := time.Parse(time.RFC3339Nano, v)
	if err != nil {
		return time.Time{}, fmt.Errorf("store: parse stored time: %w", err)
	}
	return t.UTC(), nil
}
