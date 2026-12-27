package apiproto

import "testing"

// TestExchangeWarningLocation checks the location text for each mix of folder and path.
func TestExchangeWarningLocation(t *testing.T) {
	cases := []struct {
		w    ExchangeWarning
		want string
	}{
		{ExchangeWarning{Folder: "f", Path: "cards/a.md"}, "f/cards/a.md"},
		{ExchangeWarning{Folder: "f"}, "f"},
		{ExchangeWarning{Path: "cards"}, "cards"},
		{ExchangeWarning{}, "sync folder"},
	}
	for _, c := range cases {
		if got := c.w.Location(); got != c.want {
			t.Errorf("Location(%+v) = %q, want %q", c.w, got, c.want)
		}
	}
}

// TestExchangeStatusMoreWarnings checks the count of warnings that are not listed.
func TestExchangeStatusMoreWarnings(t *testing.T) {
	ex := ExchangeStatus{Warnings: make([]ExchangeWarning, 2), WarningsTotal: 5}
	if got := ex.MoreWarnings(); got != 3 {
		t.Errorf("MoreWarnings = %d, want 3", got)
	}
	if got := (ExchangeStatus{Warnings: make([]ExchangeWarning, 2)}).MoreWarnings(); got != 0 {
		t.Errorf("MoreWarnings without a total = %d, want 0", got)
	}
}
