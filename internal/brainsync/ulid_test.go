package brainsync

import (
	"strings"
	"testing"
	"time"
)

const crockford = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"

// @created-by T003
func TestNewULIDFormat(t *testing.T) {
	id := NewULID(time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC))
	if len(id) != 26 {
		t.Fatalf("length = %d, want 26 (id %q)", len(id), id)
	}
	for _, r := range id {
		if !strings.ContainsRune(crockford, r) {
			t.Fatalf("id %q has character %q outside the Crockford alphabet", id, r)
		}
	}
}

// @created-by T003
func TestNewULIDSortsByTime(t *testing.T) {
	base := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	var prev string
	for i := range 50 {
		id := NewULID(base.Add(time.Duration(i) * time.Millisecond))
		if len(id) != 26 {
			t.Fatalf("length = %d, want 26 (id %q)", len(id), id)
		}
		if prev != "" && id <= prev {
			t.Fatalf("id %q made at a later millisecond does not sort after %q", id, prev)
		}
		prev = id
	}
}

// @created-by T003
func TestNewULIDUniqueInOneMillisecond(t *testing.T) {
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	seen := make(map[string]struct{}, 10000)
	for range 10000 {
		id := NewULID(now)
		if _, dup := seen[id]; dup {
			t.Fatalf("duplicate id %q within one millisecond", id)
		}
		seen[id] = struct{}{}
	}
}

// @created-by T003
func TestValidULID(t *testing.T) {
	good := "01ARZ3NDEKTSV4RRFFQ69G5FAV"
	tests := []struct {
		name string
		in   string
		want bool
	}{
		{"good", good, true},
		{"25 characters", good[:25], false},
		{"27 characters", good + "0", false},
		{"lower case", strings.ToLower(good), false},
		{"letter I", "I" + good[1:], false},
		{"letter L", "L" + good[1:], false},
		{"letter O", "O" + good[1:], false},
		{"letter U", "U" + good[1:], false},
		{"empty", "", false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := ValidULID(tc.in); got != tc.want {
				t.Errorf("ValidULID(%q) = %v, want %v", tc.in, got, tc.want)
			}
		})
	}
}

// @created-by T003
func TestNewULIDIsValid(t *testing.T) {
	id := NewULID(time.Now())
	if !ValidULID(id) {
		t.Fatalf("NewULID returned %q, which ValidULID rejects", id)
	}
}
