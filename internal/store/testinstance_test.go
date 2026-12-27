package store

import (
	"sync/atomic"
)

// testInstanceID is the instance id of stores that internal tests open.
const testInstanceID = "01J00000000000000000000TST"

// testUIDCounter makes uids unique across every store of the test process.
var testUIDCounter atomic.Int64

// testCrockford is the Crockford base32 alphabet (no I, L, O, U), upper case.
const testCrockford = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"

// testUID returns a valid 26-character Crockford base32 uid: the fixed prefix
// "01JTEST000" and n in base32, 16 characters, zero padded.
//
// @created-by T024
func testUID(n int64) string {
	var suffix [16]byte
	for i := len(suffix) - 1; i >= 0; i-- {
		suffix[i] = testCrockford[n&0x1f]
		n >>= 5
	}
	return "01JTEST000" + string(suffix[:])
}

// testInstance returns the option that gives a test store an instance identity.
//
// @created-by T009
// @modified-by T024
// @spec FR-004
func testInstance() Option {
	return WithInstance(testInstanceID, func() string {
		return testUID(testUIDCounter.Add(1))
	})
}
