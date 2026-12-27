package mcpserver

import (
	"errors"
	"testing"
)

// scopeWarningText is the fixed warning text of research R11.
const scopeWarningText = "allowlist not valid: team items are hidden"

// TestEffectiveScope checks every requested x max_scope pair with a healthy allowlist.
//
// @created-by T005
func TestEffectiveScope(t *testing.T) {
	t.Parallel()
	// The profile default_scope is "personal" and is always inside every ceiling used below
	// except max_scope = team, where the empty request must use the profile default instead.
	cases := []struct {
		name      string
		requested string
		max       string
		def       string
		want      string // effective scope; empty means ErrScopeOutsideCeiling
	}{
		{"personal in all", "personal", "all", "all", "personal"},
		{"personal in personal", "personal", "personal", "personal", "personal"},
		{"personal in team", "personal", "team", "team", ""},
		{"team in all", "team", "all", "all", "team"},
		{"team in personal", "team", "personal", "personal", ""},
		{"team in team", "team", "team", "team", "team"},
		{"all in all", "all", "all", "all", "all"},
		{"all in personal", "all", "personal", "personal", "personal"},
		{"all in team", "all", "team", "team", "team"},
		{"empty uses default all", "", "all", "all", "all"},
		{"empty uses default personal", "", "all", "personal", "personal"},
		{"empty uses default team", "", "all", "team", "team"},
		{"empty uses default in personal ceiling", "", "personal", "personal", "personal"},
		{"empty uses default in team ceiling", "", "team", "team", "team"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			p := Profile{Name: "p", MaxScope: tc.max, DefaultScope: tc.def}
			got, err := effectiveScope(tc.requested, p, true, false)
			if tc.want == "" {
				if !errors.Is(err, ErrScopeOutsideCeiling) {
					t.Fatalf("err = %v; want ErrScopeOutsideCeiling", err)
				}
				wantText := "scope " + tc.requested + " is outside the ceiling " + tc.max + " of this client"
				if err.Error() != wantText {
					t.Errorf("error text = %q; want %q", err.Error(), wantText)
				}
				return
			}
			if err != nil {
				t.Fatalf("effectiveScope: %v", err)
			}
			if got.Effective != tc.want {
				t.Errorf("Effective = %q; want %q", got.Effective, tc.want)
			}
			if got.Warning != "" || got.HideAll {
				t.Errorf("healthy allowlist: Warning = %q, HideAll = %v; want none", got.Warning, got.HideAll)
			}
		})
	}
}

// TestEffectiveScopeInvalid checks that a value outside personal, team and all is rejected.
//
// @created-by T005
func TestEffectiveScopeInvalid(t *testing.T) {
	t.Parallel()
	p := Profile{Name: "p", MaxScope: "all", DefaultScope: "all"}
	for _, requested := range []string{"everyone", "Personal", "ALL", " team", "team,personal"} {
		t.Run(requested, func(t *testing.T) {
			t.Parallel()
			_, err := effectiveScope(requested, p, true, false)
			if !errors.Is(err, ErrInvalidScope) {
				t.Fatalf("err = %v; want ErrInvalidScope", err)
			}
			if err.Error() != "scope must be personal, team or all" {
				t.Errorf("error text = %q", err.Error())
			}
		})
	}
}

// TestEffectiveScopeBrokenAllowlist checks the warning and the hide-all flag when the
// allowlist is not valid: the effective scope never changes.
//
// @created-by T005
func TestEffectiveScopeBrokenAllowlist(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name        string
		requested   string
		teamOnly    bool
		wantScope   string
		wantWarning bool
		wantHideAll bool
	}{
		{"normal team", "team", false, "team", true, false},
		{"normal all", "all", false, "all", true, false},
		{"normal personal", "personal", false, "personal", false, false},
		{"team-only team", "team", true, "team", true, true},
		{"team-only all", "all", true, "all", true, true},
		{"team-only personal", "personal", true, "personal", false, false},
	}
	p := Profile{Name: "p", MaxScope: "all", DefaultScope: "all"}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := effectiveScope(tc.requested, p, false, tc.teamOnly)
			if err != nil {
				t.Fatalf("effectiveScope: %v", err)
			}
			if got.Effective != tc.wantScope {
				t.Errorf("Effective = %q; want %q", got.Effective, tc.wantScope)
			}
			wantWarning := ""
			if tc.wantWarning {
				wantWarning = scopeWarningText
			}
			if got.Warning != wantWarning {
				t.Errorf("Warning = %q; want %q", got.Warning, wantWarning)
			}
			if got.HideAll != tc.wantHideAll {
				t.Errorf("HideAll = %v; want %v", got.HideAll, tc.wantHideAll)
			}
		})
	}
}

// TestEffectiveScopeBrokenAllowlistDefault checks that the warning also follows the
// profile default when the call has no scope.
//
// @created-by T005
func TestEffectiveScopeBrokenAllowlistDefault(t *testing.T) {
	t.Parallel()
	team := Profile{Name: "t", MaxScope: "all", DefaultScope: "team"}
	got, err := effectiveScope("", team, false, true)
	if err != nil {
		t.Fatalf("effectiveScope: %v", err)
	}
	if got.Effective != "team" || got.Warning != scopeWarningText || !got.HideAll {
		t.Errorf("got %+v; want team scope, the warning and hide-all", got)
	}
	personal := Profile{Name: "p", MaxScope: "all", DefaultScope: "personal"}
	got, err = effectiveScope("", personal, false, true)
	if err != nil {
		t.Fatalf("effectiveScope: %v", err)
	}
	if got.Effective != "personal" || got.Warning != "" || got.HideAll {
		t.Errorf("got %+v; want personal scope without warning", got)
	}
}

// TestDefaultProfile checks the built-in profile and the reply fields.
//
// @created-by T006
func TestDefaultProfile(t *testing.T) {
	t.Parallel()
	p := DefaultProfile("personal")
	if p.Name != "default" || p.MaxScope != "all" || p.DefaultScope != "personal" {
		t.Fatalf("DefaultProfile = %+v", p)
	}
	res, err := effectiveScope("", p, false, false)
	if err != nil {
		t.Fatalf("effectiveScope: %v", err)
	}
	if res.fields() != (scopeFields{EffectiveScope: "personal"}) {
		t.Errorf("fields = %+v", res.fields())
	}
	res, err = effectiveScope("all", p, false, false)
	if err != nil {
		t.Fatalf("effectiveScope: %v", err)
	}
	if got := res.fields(); got.EffectiveScope != "all" || got.ScopeWarning != scopeWarningText {
		t.Errorf("fields = %+v", got)
	}
}
