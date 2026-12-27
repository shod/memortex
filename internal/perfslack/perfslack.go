// Package perfslack scales the time limits of speed tests.
//
// The limits in the tests are the budgets of the success criteria (for
// example SC-1: search in 100 ms). On a loaded developer machine these tests
// can fail without a real slowdown. The environment variable MEMORTEX_PERF_SLACK
// multiplies every limit there. CI does not set it, so CI checks the real
// budgets.
package perfslack

import (
	"os"
	"strconv"
	"time"
)

// EnvVar is the name of the environment variable that holds the factor.
const EnvVar = "MEMORTEX_PERF_SLACK"

// maxFactor caps the factor so that a typo cannot turn a check off.
const maxFactor = 10

// Factor returns the limit factor from MEMORTEX_PERF_SLACK. It returns 1 when
// the variable is not set, is not a number, or is below 1. A value above 10
// gives 10.
func Factor() float64 {
	return parse(os.Getenv(EnvVar))
}

// Scale returns the limit d multiplied by Factor.
func Scale(d time.Duration) time.Duration {
	return time.Duration(float64(d) * Factor())
}

func parse(s string) float64 {
	f, err := strconv.ParseFloat(s, 64)
	// !(f >= 1) is also true for NaN.
	if err != nil || !(f >= 1) {
		return 1
	}
	if f > maxFactor {
		return maxFactor
	}
	return f
}
