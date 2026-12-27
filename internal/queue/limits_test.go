package queue

import (
	"errors"
	"testing"
)

// TestParseDailyUSD covers the plain decimal rule and the range of
// budget.daily_usd.
//
// @created-by T041
// @spec FR-019
func TestParseDailyUSD(t *testing.T) {
	t.Parallel()

	tests := []struct {
		in   string
		want float64
		ok   bool
	}{
		{"1", 1, true},
		{"0", 0, true},
		{"2.50", 2.5, true},
		{" 0.10 ", 0.1, true},
		{"1000", 1000, true},
		{"1000.01", 0, false},
		{"5000", 0, false},
		{"1e2", 0, false},
		{"+5", 0, false},
		{"-0", 0, false},
		{"-1", 0, false},
		{"0x1p1", 0, false},
		{"1,5", 0, false},
		{"NaN", 0, false},
		{"Inf", 0, false},
		{".5", 0, false},
		{"", 0, false},
		{"abc", 0, false},
	}
	for _, tc := range tests {
		got, ok := ParseDailyUSD(tc.in)
		if got != tc.want || ok != tc.ok {
			t.Errorf("ParseDailyUSD(%q) = %v, %v; want %v, %v", tc.in, got, ok, tc.want, tc.ok)
		}
	}
}

// TestParseDailyCards covers the integer rule and the range of
// budget.daily_cards.
//
// @created-by T041
// @spec FR-019
func TestParseDailyCards(t *testing.T) {
	t.Parallel()

	tests := []struct {
		in   string
		want int
		ok   bool
	}{
		{"0", 0, true},
		{"300", 300, true},
		{" 120 ", 120, true},
		{"100000", 100000, true},
		{"100001", 0, false},
		{"-1", 0, false},
		{"1.5", 0, false},
		{"1e2", 0, false},
		{"", 0, false},
		{"abc", 0, false},
	}
	for _, tc := range tests {
		got, ok := ParseDailyCards(tc.in)
		if got != tc.want || ok != tc.ok {
			t.Errorf("ParseDailyCards(%q) = %v, %v; want %v, %v", tc.in, got, ok, tc.want, tc.ok)
		}
	}
}

// TestReadLimits checks that ReadLimits uses valid values and falls back to
// the defaults for missing, invalid and out-of-range values.
//
// @created-by T041
// @spec FR-018
// @spec FR-019
func TestReadLimits(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		stored map[string]string
		want   Limits
	}{
		{"missing", map[string]string{}, DefaultLimits()},
		{"valid", map[string]string{KeyDailyUSD: "2.5", KeyDailyCards: "120"}, Limits{Cards: 120, USD: 2.5}},
		{"exponent", map[string]string{KeyDailyUSD: "1e2"}, DefaultLimits()},
		{"sign", map[string]string{KeyDailyUSD: "+5"}, DefaultLimits()},
		{"hex", map[string]string{KeyDailyUSD: "0x1p1"}, DefaultLimits()},
		{"negative zero", map[string]string{KeyDailyUSD: "-0"}, DefaultLimits()},
		{"empty", map[string]string{KeyDailyUSD: "", KeyDailyCards: ""}, DefaultLimits()},
		{"out of range", map[string]string{KeyDailyUSD: "5000", KeyDailyCards: "100001"}, DefaultLimits()},
		{"zero stops", map[string]string{KeyDailyUSD: "0", KeyDailyCards: "0"}, Limits{}},
	}
	for _, tc := range tests {
		got, err := ReadLimits(func(key string) (string, bool, error) {
			v, ok := tc.stored[key]
			return v, ok, nil
		})
		if err != nil {
			t.Fatalf("%s: ReadLimits: %v", tc.name, err)
		}
		if got != tc.want {
			t.Errorf("%s: ReadLimits = %+v, want %+v", tc.name, got, tc.want)
		}
	}
}

// TestReadLimitsError checks that ReadLimits returns the error of get.
//
// @created-by T041
// @spec FR-018
func TestReadLimitsError(t *testing.T) {
	t.Parallel()

	boom := errors.New("boom")
	_, err := ReadLimits(func(string) (string, bool, error) { return "", false, boom })
	if !errors.Is(err, boom) {
		t.Fatalf("ReadLimits error = %v, want %v", err, boom)
	}
}
