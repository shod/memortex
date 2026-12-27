package claudecode

import (
	"encoding/json"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

func TestParseConfigDefaults(t *testing.T) {
	for _, in := range []string{"", "{}", "null", `{"roots":null}`} {
		cfg, err := ParseConfig(in)
		if err != nil {
			t.Fatalf("ParseConfig(%q): %v", in, err)
		}
		want := []string{`%USERPROFILE%\.claude\projects`}
		if runtime.GOOS != "windows" {
			want = []string{"$HOME/.claude/projects"}
		}
		if !reflect.DeepEqual(cfg.Roots, want) {
			t.Errorf("ParseConfig(%q) roots = %v, want %v", in, cfg.Roots, want)
		}
		if len(cfg.ExcludeCwd) != 0 || len(cfg.ExcludeProjectsGlob) != 0 {
			t.Errorf("ParseConfig(%q): excludes not empty: %+v", in, cfg)
		}
	}
}

func TestParseConfigValues(t *testing.T) {
	in := `{"roots":["D:\\a","E:\\b"],"exclude_cwd":["C:\\x"],"exclude_projects_glob":["C--Work-*"],"future":42}`
	cfg, err := ParseConfig(in)
	if err != nil {
		t.Fatal(err)
	}
	want := Config{
		Roots:               []string{`D:\a`, `E:\b`},
		ExcludeCwd:          []string{`C:\x`},
		ExcludeProjectsGlob: []string{"C--Work-*"},
	}
	if !reflect.DeepEqual(cfg, want) {
		t.Errorf("got %+v, want %+v", cfg, want)
	}
}

func TestParseConfigExplicitEmptyRoots(t *testing.T) {
	cfg, err := ParseConfig(`{"roots":[]}`)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Roots) != 0 {
		t.Errorf("explicit empty roots must stay empty, got %v", cfg.Roots)
	}
}

func TestParseConfigWrongTypes(t *testing.T) {
	const safe = "config: invalid claude_code source config"
	for _, in := range []string{
		`{"roots":"SECRET-VALUE"}`,
		`{"roots":[1,2]}`,
		`{"exclude_cwd":{"a":"SECRET-VALUE"}}`,
		`{"exclude_projects_glob":5}`,
		`[ "SECRET-VALUE" ]`,
		`{not json SECRET-VALUE`,
	} {
		_, err := ParseConfig(in)
		if err == nil {
			t.Fatalf("ParseConfig(%q): want error", in)
		}
		if err.Error() != safe {
			t.Errorf("ParseConfig(%q) error = %q, want %q", in, err.Error(), safe)
		}
		if strings.Contains(err.Error(), "SECRET-VALUE") {
			t.Errorf("error leaks JSON text: %q", err.Error())
		}
	}
}

func TestDefaultConfigJSON(t *testing.T) {
	tests := []struct {
		goos string
		root string
	}{
		{"windows", `%USERPROFILE%\.claude\projects`},
		{"linux", "$HOME/.claude/projects"},
		{"darwin", "$HOME/.claude/projects"},
	}
	for _, tt := range tests {
		raw := DefaultConfigJSON(tt.goos)
		var got struct {
			Roots               []string `json:"roots"`
			ExcludeCwd          []string `json:"exclude_cwd"`
			ExcludeProjectsGlob []string `json:"exclude_projects_glob"`
		}
		if err := json.Unmarshal([]byte(raw), &got); err != nil {
			t.Fatalf("%s: invalid JSON %q: %v", tt.goos, raw, err)
		}
		if !reflect.DeepEqual(got.Roots, []string{tt.root}) {
			t.Errorf("%s: roots = %v, want [%s]", tt.goos, got.Roots, tt.root)
		}
		if got.ExcludeCwd == nil || got.ExcludeProjectsGlob == nil ||
			len(got.ExcludeCwd) != 0 || len(got.ExcludeProjectsGlob) != 0 {
			t.Errorf("%s: excludes must be empty arrays: %s", tt.goos, raw)
		}
		if _, err := ParseConfig(raw); err != nil {
			t.Errorf("%s: default JSON does not parse: %v", tt.goos, err)
		}
	}
}

func TestExpandEnv(t *testing.T) {
	env := map[string]string{
		"USERPROFILE": `C:\Users\alex`,
		"HOME":        "/home/alex",
		"A_1":         "x",
	}
	getenv := func(k string) string { return env[k] }
	tests := []struct {
		in     string
		want   string
		wantOK bool
	}{
		{`%USERPROFILE%\.claude\projects`, `C:\Users\alex\.claude\projects`, true},
		{"$HOME/.claude/projects", "/home/alex/.claude/projects", true},
		{"${HOME}/p", "/home/alex/p", true},
		{"${HOME}x", "/home/alexx", true},
		{"$A_1/y", "x/y", true},
		{"plain/path", "plain/path", true},
		{"", "", true},
		{`%MISSING%\x`, "", false},
		{"$MISSING/x", "", false},
		{"${MISSING}/x", "", false},
		{"100%", "100%", true},
		{"cost $", "cost $", true},
		{"${unclosed", "${unclosed", true},
	}
	for _, tt := range tests {
		got, ok := expandEnv(tt.in, getenv)
		if ok != tt.wantOK {
			t.Errorf("expandEnv(%q) ok = %v, want %v", tt.in, ok, tt.wantOK)
			continue
		}
		if ok && got != tt.want {
			t.Errorf("expandEnv(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestNormPath(t *testing.T) {
	tests := []struct{ in, want string }{
		{`C:\Projects\Demo`, `c:\projects\demo`},
		{`C:/Projects/Demo`, `c:\projects\demo`},
		{`C:\Projects\Demo\`, `c:\projects\demo`},
		{`C:\Projects\Demo/`, `c:\projects\demo`},
		{`c:\projects\demo`, `c:\projects\demo`},
		{`C:\`, `c:`},
		{`C:\Projects\MY ÜNÏCODE Project`, `c:\projects\my ünïcode project`},
		{"/home/Alex/Proj/", "/home/alex/proj"},
		{"", ""},
	}
	for _, tt := range tests {
		if got := normPath(tt.in); got != tt.want {
			t.Errorf("normPath(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestIsUnder(t *testing.T) {
	tests := []struct {
		path, dir string
		want      bool
	}{
		{`C:\Projects\scribe`, `C:\Projects\scribe`, true},
		{`C:\Projects\scribe\src`, `C:\Projects\scribe`, true},
		{`C:\Projects\scribe\src\a`, `C:\Projects\scribe\`, true},
		{`C:/projects/SCRIBE/src`, `c:\Projects\scribe`, true},
		{`C:\Projects\scribe2`, `C:\Projects\scribe`, false},
		{`C:\Projects`, `C:\Projects\scribe`, false},
		{`D:\Projects\scribe`, `C:\Projects\scribe`, false},
		{"/home/o/p/sub", "/home/o/p", true},
		{"/home/o/p2", "/home/o/p", false},
		{"/home/o", "/", true},
		{"/", "/", true},
		{"relative", "/", false},
		{`C:\x`, "", false},
		{"", `C:\x`, false},
	}
	for _, tt := range tests {
		if got := isUnder(tt.path, tt.dir); got != tt.want {
			t.Errorf("isUnder(%q, %q) = %v, want %v", tt.path, tt.dir, got, tt.want)
		}
	}
}
