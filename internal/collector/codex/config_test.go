package codex

import (
	"reflect"
	"strings"
	"testing"

	"github.com/shod/memortex/internal/collector/claudecode"
)

// @created-by T009
func TestParseConfigDefaultRoots(t *testing.T) {
	win := []string{
		`%CODEX_HOME%\sessions`,
		`%CODEX_HOME%\archived_sessions`,
		`%USERPROFILE%\.codex\sessions`,
		`%USERPROFILE%\.codex\archived_sessions`,
	}
	unix := []string{
		"$CODEX_HOME/sessions",
		"$CODEX_HOME/archived_sessions",
		"$HOME/.codex/sessions",
		"$HOME/.codex/archived_sessions",
	}
	for _, goos := range []string{"windows", "linux", "darwin"} {
		want := unix
		if goos == "windows" {
			want = win
		}
		for _, in := range []string{"", "  ", "{}", "null", `{"roots":null}`, `{"future":1}`} {
			cfg, isDefault, err := ParseConfig(in, goos)
			if err != nil {
				t.Fatalf("%s %q: %v", goos, in, err)
			}
			if !isDefault {
				t.Errorf("%s %q: defaultRoots = false, want true", goos, in)
			}
			if !reflect.DeepEqual(cfg.Roots, want) {
				t.Errorf("%s %q: roots = %v, want %v", goos, in, cfg.Roots, want)
			}
		}
	}
}

// @created-by T009
func TestParseConfigValues(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want claudecode.Config
	}{
		{
			name: "all keys",
			in:   `{"roots":["D:\\a","E:\\b"],"exclude_cwd":["C:\\x"],"exclude_projects_glob":["tmp-*"],"future":42}`,
			want: claudecode.Config{
				Roots:          []string{`D:\a`, `E:\b`},
				ExcludeCwd:     []string{`C:\x`},
				ExcludeCwdGlob: []string{"tmp-*"},
			},
		},
		{
			name: "wsl root kept as written",
			in:   `{"roots":["\\\\wsl$\\Ubuntu\\home\\demo\\.codex\\sessions"]}`,
			want: claudecode.Config{
				Roots: []string{`\\wsl$\Ubuntu\home\demo\.codex\sessions`},
			},
		},
		{
			name: "placeholders stay unexpanded",
			in:   `{"roots":["$HOME/x","%USERPROFILE%\\y"]}`,
			want: claudecode.Config{Roots: []string{"$HOME/x", `%USERPROFILE%\y`}},
		},
		{
			name: "empty roots array is not default",
			in:   `{"roots":[]}`,
			want: claudecode.Config{Roots: []string{}},
		},
	}
	for _, goos := range []string{"windows", "linux"} {
		for _, tc := range tests {
			t.Run(goos+"/"+tc.name, func(t *testing.T) {
				cfg, isDefault, err := ParseConfig(tc.in, goos)
				if err != nil {
					t.Fatal(err)
				}
				if isDefault {
					t.Error("defaultRoots = true, want false")
				}
				if !reflect.DeepEqual(cfg, tc.want) {
					t.Errorf("cfg = %+v, want %+v", cfg, tc.want)
				}
			})
		}
	}
}

// @created-by T009
func TestParseConfigInvalid(t *testing.T) {
	secret := "SECRET-PATH-TEXT"
	for _, in := range []string{
		`{"roots":"` + secret + `"}`,
		`{"roots":[1,2]}`,
		`{"exclude_cwd":{"a":"` + secret + `"}}`,
		`{"exclude_projects_glob":5}`,
		`not json ` + secret,
		`[` + secret,
	} {
		_, _, err := ParseConfig(in, "linux")
		if err == nil {
			t.Fatalf("%q: want error", in)
		}
		if err.Error() != "config: invalid codex source config" {
			t.Errorf("%q: error text = %q", in, err.Error())
		}
		if strings.Contains(err.Error(), secret) {
			t.Errorf("%q: error leaks input", in)
		}
	}
}

// @created-by T009
func TestDefaultConfigJSON(t *testing.T) {
	if DefaultConfigJSON != "{}" {
		t.Errorf("DefaultConfigJSON = %q", DefaultConfigJSON)
	}
}
