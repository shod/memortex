package brainsync

import (
	"crypto/rand"
	"time"
)

// ulidAlphabet is the Crockford base32 alphabet (no I, L, O, U), upper case.
const ulidAlphabet = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"

// ulidLen is the length of a ULID string: 10 time characters plus 16 random ones.
const ulidLen = 26

// NewULID returns a 26-character ULID made from now (48 bits of Unix milliseconds
// and 80 bits from crypto/rand), encoded as upper-case Crockford base32.
// Ids from a later millisecond sort after ids from an earlier one.
// Ids made in the same millisecond are unique by their random part only.
//
// @created-by T003
// @modified-by T004
func NewULID(now time.Time) string {
	var b [16]byte
	ms := now.UnixMilli()
	b[0] = byte((ms >> 40) & 0xff)
	b[1] = byte((ms >> 32) & 0xff)
	b[2] = byte((ms >> 24) & 0xff)
	b[3] = byte((ms >> 16) & 0xff)
	b[4] = byte((ms >> 8) & 0xff)
	b[5] = byte(ms & 0xff)
	if _, err := rand.Read(b[6:]); err != nil {
		// crypto/rand.Read never returns an error on supported platforms (Go 1.24+).
		panic("brainsync: crypto/rand failed: " + err.Error())
	}

	// 128 bits are encoded as 26 groups of 5 bits (the first group holds 3 bits).
	var out [ulidLen]byte
	var acc uint16
	bits := 0
	pos := ulidLen - 1
	for i := len(b) - 1; i >= 0; i-- {
		acc |= uint16(b[i]) << bits
		bits += 8
		for bits >= 5 {
			out[pos] = ulidAlphabet[acc&0x1f]
			pos--
			acc >>= 5
			bits -= 5
		}
	}
	if bits > 0 {
		out[pos] = ulidAlphabet[acc&0x1f]
	}
	return string(out[:])
}

// NewULIDNow returns a ULID for the current time. It is the uid maker for store.WithInstance.
//
// @created-by T004
func NewULIDNow() string {
	return NewULID(time.Now())
}

// ValidULID reports whether s is a 26-character upper-case Crockford base32 string.
//
// @created-by T003
// @modified-by T004
func ValidULID(s string) bool {
	if len(s) != ulidLen {
		return false
	}
	for i := range len(s) {
		c := s[i]
		ok := (c >= '0' && c <= '9') ||
			(c >= 'A' && c <= 'Z' && c != 'I' && c != 'L' && c != 'O' && c != 'U')
		if !ok {
			return false
		}
	}
	return true
}
