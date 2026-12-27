package config

import (
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

// mdResolve writes content to a config file and resolves it for goos with the
// given home folder and extra environment values. A Resolve error fails the
// test: markdown problems are reported in Config.MarkdownProblems, not as an
// error.
//
// @created-by T006
// @spec FR-007
func mdResolve(t *testing.T, goos, home string, extraEnv map[string]string, content string) (Config, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	env := map[string]string{"XDG_CONFIG_HOME": "/cfg", "XDG_DATA_HOME": "/data", "APPDATA": `C:\Users\u\AppData\Roaming`, "LOCALAPPDATA": `C:\Users\u\AppData\Local`}
	for k, v := range extraEnv {
		env[k] = v
	}
	cfg, err := Resolve(Overrides{ConfigPath: path}, mapEnv(env), goos, home)
	if err != nil {
		t.Fatalf("Resolve error = %v, want nil (markdown problems go to MarkdownProblems)", err)
	}
	return cfg, path
}

// mdLine returns the 1-based line and column of the first line of text that
// holds needle. The column is the first non-blank character of that line.
//
// @created-by T006
func mdLine(t *testing.T, text, needle string) (line, col int) {
	t.Helper()
	for i, l := range strings.Split(text, "\n") {
		if strings.Contains(l, needle) {
			return i + 1, len(l) - len(strings.TrimLeft(l, " \t")) + 1
		}
	}
	t.Fatalf("no line with %q in the config text", needle)
	return 0, 0
}

// mdSlash returns p with forward slashes, so a check does not depend on the
// separator of the test host.
//
// @created-by T006
func mdSlash(p string) string { return strings.ReplaceAll(p, `\`, "/") }

// wantProblem asserts that cfg.MarkdownProblems holds exactly one problem with
// the config path, the position and a message that holds every part.
//
// @created-by T006
// @spec FR-007
func wantProblem(t *testing.T, cfg Config, path string, line, col int, parts ...string) {
	t.Helper()
	if len(cfg.MarkdownProblems) != 1 {
		t.Fatalf("MarkdownProblems = %v, want exactly 1", cfg.MarkdownProblems)
	}
	p := cfg.MarkdownProblems[0]
	if p.Path != path {
		t.Errorf("problem Path = %q, want %q", p.Path, path)
	}
	if p.Line != line || p.Column != col {
		t.Errorf("problem position = %d:%d, want %d:%d", p.Line, p.Column, line, col)
	}
	for _, part := range parts {
		if !strings.Contains(p.Msg, part) {
			t.Errorf("problem Msg = %q, want it to contain %q", p.Msg, part)
		}
	}
	if want := "config error: " + path + ":"; !strings.HasPrefix(p.Error(), want) {
		t.Errorf("problem text = %q, want the prefix %q", p.Error(), want)
	}
}

// TestMarkdownDefaults checks that a config without [markdown] gives the
// default limits, no source and no problem.
//
// @created-by T006
// @spec FR-007
func TestMarkdownDefaults(t *testing.T) {
	cfg, _ := mdResolve(t, "linux", "/home/u", nil, "")
	if cfg.MarkdownMaxSegmentChars != 8000 {
		t.Errorf("MarkdownMaxSegmentChars = %d, want 8000", cfg.MarkdownMaxSegmentChars)
	}
	if cfg.MarkdownMaxFileBytes != 1048576 {
		t.Errorf("MarkdownMaxFileBytes = %d, want 1048576", cfg.MarkdownMaxFileBytes)
	}
	if len(cfg.MarkdownSources) != 0 {
		t.Errorf("MarkdownSources = %v, want none", cfg.MarkdownSources)
	}
	if len(cfg.MarkdownProblems) != 0 {
		t.Errorf("MarkdownProblems = %v, want none", cfg.MarkdownProblems)
	}
}

// TestMarkdownLimitsValid checks that in-range limits are used, including both
// bounds of each range.
//
// @created-by T006
// @spec FR-007
func TestMarkdownLimitsValid(t *testing.T) {
	cases := []struct {
		name         string
		seg, bytes   int
		wantSegChars int
	}{
		{"inside", 4000, 2048, 4000},
		{"lower bounds", 1000, 1024, 1000},
		{"upper bounds", 12000, 16777216, 12000},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			text := "[markdown]\nmax_segment_chars = " + strconv.Itoa(c.seg) + "\nmax_file_bytes = " + strconv.Itoa(c.bytes) + "\n"
			cfg, _ := mdResolve(t, "linux", "/home/u", nil, text)
			if cfg.MarkdownMaxSegmentChars != c.seg || cfg.MarkdownMaxFileBytes != c.bytes {
				t.Errorf("limits = %d, %d, want %d, %d", cfg.MarkdownMaxSegmentChars, cfg.MarkdownMaxFileBytes, c.seg, c.bytes)
			}
			if len(cfg.MarkdownProblems) != 0 {
				t.Errorf("MarkdownProblems = %v, want none", cfg.MarkdownProblems)
			}
		})
	}
}

// TestMarkdownLimitsOutOfRange checks that an out-of-range limit gives a
// problem at the key position and that the default is used.
//
// @created-by T006
// @spec FR-007
func TestMarkdownLimitsOutOfRange(t *testing.T) {
	cases := []struct {
		name, key, value, allowed string
		wantSeg, wantBytes        int
	}{
		{"segment too small", "max_segment_chars", "999", "1000..12000", 8000, 1048576},
		{"segment too large", "max_segment_chars", "12001", "1000..12000", 8000, 1048576},
		{"file too small", "max_file_bytes", "1023", "1024..16777216", 8000, 1048576},
		{"file too large", "max_file_bytes", "16777217", "1024..16777216", 8000, 1048576},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			text := "# a comment line\n[markdown]\n  " + c.key + " = " + c.value + "\n"
			cfg, path := mdResolve(t, "linux", "/home/u", nil, text)
			if cfg.MarkdownMaxSegmentChars != c.wantSeg || cfg.MarkdownMaxFileBytes != c.wantBytes {
				t.Errorf("limits = %d, %d, want the defaults %d, %d", cfg.MarkdownMaxSegmentChars, cfg.MarkdownMaxFileBytes, c.wantSeg, c.wantBytes)
			}
			line, col := mdLine(t, text, c.key)
			wantProblem(t, cfg, path, line, col, "markdown."+c.key, c.allowed)
		})
	}
}

// TestMarkdownOneLimitBadOtherKept checks that a bad limit does not reset the
// other limit.
//
// @created-by T006
// @spec FR-007
func TestMarkdownOneLimitBadOtherKept(t *testing.T) {
	text := "[markdown]\nmax_segment_chars = 50\nmax_file_bytes = 4096\n"
	cfg, _ := mdResolve(t, "linux", "/home/u", nil, text)
	if cfg.MarkdownMaxSegmentChars != 8000 {
		t.Errorf("MarkdownMaxSegmentChars = %d, want the default 8000", cfg.MarkdownMaxSegmentChars)
	}
	if cfg.MarkdownMaxFileBytes != 4096 {
		t.Errorf("MarkdownMaxFileBytes = %d, want 4096", cfg.MarkdownMaxFileBytes)
	}
	if len(cfg.MarkdownProblems) != 1 {
		t.Errorf("MarkdownProblems = %v, want 1", cfg.MarkdownProblems)
	}
}

// TestMarkdownSourceValid checks the fields of full and minimal entries and the
// defaults for name, namespace and exclude.
//
// @created-by T006
// @spec FR-007
func TestMarkdownSourceValid(t *testing.T) {
	text := `[[markdown.sources]]
path = "/work/notes"
name = "my_notes-2"
namespace = "work"
exclude = ["drafts/**", "*.tmp.md", "archive/"]

[[markdown.sources]]
path = "/work/Team_KB"
`
	cfg, _ := mdResolve(t, "linux", "/home/u", nil, text)
	if len(cfg.MarkdownProblems) != 0 {
		t.Fatalf("MarkdownProblems = %v, want none", cfg.MarkdownProblems)
	}
	if len(cfg.MarkdownSources) != 2 {
		t.Fatalf("MarkdownSources = %v, want 2 entries", cfg.MarkdownSources)
	}
	first, second := cfg.MarkdownSources[0], cfg.MarkdownSources[1]
	if mdSlash(first.Path) != "/work/notes" || first.Name != "my_notes-2" || first.Namespace != "work" {
		t.Errorf("first = %+v, want path /work/notes, name my_notes-2, namespace work", first)
	}
	if want := []string{"drafts/**", "*.tmp.md", "archive/"}; !reflect.DeepEqual(first.Exclude, want) {
		t.Errorf("first.Exclude = %q, want %q", first.Exclude, want)
	}
	if mdSlash(second.Path) != "/work/Team_KB" {
		t.Errorf("second.Path = %q, want /work/Team_KB", second.Path)
	}
	if second.Namespace != "personal" {
		t.Errorf("second.Namespace = %q, want the default personal", second.Namespace)
	}
	if len(second.Exclude) != 0 {
		t.Errorf("second.Exclude = %q, want none", second.Exclude)
	}
}

// TestMarkdownSourceDefaultName checks that the name defaults to the last
// folder name of the path, also with a trailing separator.
//
// @created-by T006
// @spec FR-007
func TestMarkdownSourceDefaultName(t *testing.T) {
	text := "[[markdown.sources]]\npath = \"/work/team-kb/\"\n"
	cfg, _ := mdResolve(t, "linux", "/home/u", nil, text)
	if len(cfg.MarkdownSources) != 1 {
		t.Fatalf("MarkdownSources = %v, want 1 entry (problems: %v)", cfg.MarkdownSources, cfg.MarkdownProblems)
	}
	if got := cfg.MarkdownSources[0].Name; got != "team-kb" {
		t.Errorf("Name = %q, want team-kb", got)
	}
}

// TestMarkdownSourcePathExpansion checks "~", "$VAR" and "%VAR%" expansion and
// that the path is cleaned.
//
// @created-by T006
// @spec FR-007
func TestMarkdownSourcePathExpansion(t *testing.T) {
	cases := []struct{ name, in, want string }{
		{"tilde", "~/kb", "/home/u/kb"},
		{"dollar", "$KBROOT/notes", "/kbroot/notes"},
		{"dollar braces", "${KBROOT}/notes", "/kbroot/notes"},
		{"percent", "%KBROOT%/notes", "/kbroot/notes"},
		{"clean", "/work/./a//b/../notes", "/work/a/notes"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			text := "[[markdown.sources]]\npath = \"" + c.in + "\"\n"
			cfg, _ := mdResolve(t, "linux", "/home/u", map[string]string{"KBROOT": "/kbroot"}, text)
			if len(cfg.MarkdownSources) != 1 {
				t.Fatalf("MarkdownSources = %v, want 1 entry (problems: %v)", cfg.MarkdownSources, cfg.MarkdownProblems)
			}
			if got := mdSlash(cfg.MarkdownSources[0].Path); got != c.want {
				t.Errorf("Path = %q, want %q", got, c.want)
			}
		})
	}
}

// TestMarkdownSourceInvalid checks each single-entry rule: the entry is
// disabled and the problem has the key position and the contract text.
//
// @created-by T006
// @spec FR-007
func TestMarkdownSourceInvalid(t *testing.T) {
	cases := []struct {
		name  string
		text  string
		needl string // the text of the line the problem points at
		parts []string
	}{
		{
			"path missing", "[[markdown.sources]]\nname = \"notes\"\n", "[[markdown.sources]]",
			[]string{"markdown.sources[0].path", "required"},
		},
		{
			"path empty", "[[markdown.sources]]\npath = \"\"\n", "path",
			[]string{"markdown.sources[0].path", "required"},
		},
		{
			"path relative", "[[markdown.sources]]\npath = \"notes/x\"\n", "path",
			[]string{"markdown.sources[0].path", "must be absolute"},
		},
		{
			"path inside data folder", "data_dir = \"/data/mx\"\n\n[[markdown.sources]]\npath = \"/data/mx/notes\"\n", "path = \"/data/mx/notes\"",
			[]string{"markdown.sources[0].path", "must not be inside the data folder"},
		},
		{
			"path is the data folder", "data_dir = \"/data/mx\"\n\n[[markdown.sources]]\npath = \"/data/mx\"\n", "path = \"/data/mx\"",
			[]string{"markdown.sources[0].path", "must not be inside the data folder"},
		},
		{
			"name uppercase", "[[markdown.sources]]\npath = \"/w/a\"\nname = \"Notes\"\n", "name",
			[]string{"markdown.sources[0].name", "use a-z, 0-9, - and _"},
		},
		{
			"name with space", "[[markdown.sources]]\npath = \"/w/a\"\nname = \"my notes\"\n", "name",
			[]string{"markdown.sources[0].name", "use a-z, 0-9, - and _"},
		},
		{
			"namespace unknown", "[[markdown.sources]]\npath = \"/w/a\"\nnamespace = \"team\"\n", "namespace",
			[]string{"markdown.sources[0].namespace", "must be personal or work"},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			cfg, path := mdResolve(t, "linux", "/home/u", nil, c.text)
			if len(cfg.MarkdownSources) != 0 {
				t.Errorf("MarkdownSources = %v, want the broken entry disabled", cfg.MarkdownSources)
			}
			line, col := mdLine(t, c.text, c.needl)
			wantProblem(t, cfg, path, line, col, c.parts...)
		})
	}
}

// TestMarkdownBrokenEntryKeepsOthers checks that one broken entry does not stop
// the other entries (FR-007).
//
// @created-by T006
// @spec FR-007
func TestMarkdownBrokenEntryKeepsOthers(t *testing.T) {
	text := `[[markdown.sources]]
path = "/w/good-one"

[[markdown.sources]]
path = "/w/bad"
namespace = "team"

[[markdown.sources]]
path = "/w/good-two"
`
	cfg, path := mdResolve(t, "linux", "/home/u", nil, text)
	var names []string
	for _, s := range cfg.MarkdownSources {
		names = append(names, s.Name)
	}
	if want := []string{"good-one", "good-two"}; !reflect.DeepEqual(names, want) {
		t.Errorf("source names = %q, want %q", names, want)
	}
	line, col := mdLine(t, text, "namespace")
	wantProblem(t, cfg, path, line, col, "markdown.sources[1].namespace", "must be personal or work")
}

// TestMarkdownTwoBrokenEntries checks that every broken entry reports its own
// problem.
//
// @created-by T006
// @spec FR-007
func TestMarkdownTwoBrokenEntries(t *testing.T) {
	text := `[[markdown.sources]]
path = "relative/a"

[[markdown.sources]]
path = "/w/b"
name = "BAD"
`
	cfg, path := mdResolve(t, "linux", "/home/u", nil, text)
	if len(cfg.MarkdownSources) != 0 {
		t.Errorf("MarkdownSources = %v, want none", cfg.MarkdownSources)
	}
	if len(cfg.MarkdownProblems) != 2 {
		t.Fatalf("MarkdownProblems = %v, want 2", cfg.MarkdownProblems)
	}
	l0, _ := mdLine(t, text, "relative/a")
	l1, _ := mdLine(t, text, "BAD")
	for i, wantLine := range []int{l0, l1} {
		p := cfg.MarkdownProblems[i]
		if p.Path != path || p.Line != wantLine || p.Column != 1 {
			t.Errorf("problem %d = %s:%d:%d, want %s:%d:1", i, p.Path, p.Line, p.Column, path, wantLine)
		}
		if want := "markdown.sources[" + strconv.Itoa(i) + "]"; !strings.Contains(p.Msg, want) {
			t.Errorf("problem %d Msg = %q, want it to contain %q", i, p.Msg, want)
		}
	}
}

// TestMarkdownDuplicatePath checks that the second entry with the same cleaned
// path is disabled and the error names both indexes.
//
// @created-by T006
// @spec FR-007
func TestMarkdownDuplicatePath(t *testing.T) {
	text := `[[markdown.sources]]
path = "/w/notes"
name = "one"

[[markdown.sources]]
path = "/w/other/../notes/"
name = "two"
`
	cfg, path := mdResolve(t, "linux", "/home/u", nil, text)
	if len(cfg.MarkdownSources) != 1 || cfg.MarkdownSources[0].Name != "one" {
		t.Errorf("MarkdownSources = %v, want only the first entry (one)", cfg.MarkdownSources)
	}
	line, col := mdLine(t, text, "other")
	wantProblem(t, cfg, path, line, col, "markdown.sources[1].path", "duplicate of markdown.sources[0]")
}

// TestMarkdownDuplicatePathCase checks the case rule: ignored for windows,
// respected for linux.
//
// @created-by T006
// @spec FR-007
func TestMarkdownDuplicatePathCase(t *testing.T) {
	t.Run("windows ignores case", func(t *testing.T) {
		text := "[[markdown.sources]]\npath = 'C:\\Notes'\nname = \"one\"\n\n[[markdown.sources]]\npath = 'c:\\notes'\nname = \"two\"\n"
		cfg, path := mdResolve(t, "windows", `C:\Users\u`, nil, text)
		if len(cfg.MarkdownSources) != 1 {
			t.Errorf("MarkdownSources = %v, want 1 entry", cfg.MarkdownSources)
		}
		line, col := mdLine(t, text, "c:")
		wantProblem(t, cfg, path, line, col, "markdown.sources[1].path", "duplicate of markdown.sources[0]")
	})
	t.Run("linux respects case", func(t *testing.T) {
		text := "[[markdown.sources]]\npath = \"/w/Notes\"\nname = \"one\"\n\n[[markdown.sources]]\npath = \"/w/notes\"\nname = \"two\"\n"
		cfg, _ := mdResolve(t, "linux", "/home/u", nil, text)
		if len(cfg.MarkdownSources) != 2 || len(cfg.MarkdownProblems) != 0 {
			t.Errorf("sources = %v, problems = %v, want 2 entries and no problem", cfg.MarkdownSources, cfg.MarkdownProblems)
		}
	})
}

// TestMarkdownDuplicateName checks that the second entry with the same name is
// disabled and the error names both indexes.
//
// @created-by T006
// @spec FR-007
func TestMarkdownDuplicateName(t *testing.T) {
	text := `[[markdown.sources]]
path = "/w/a"
name = "notes"

[[markdown.sources]]
path = "/w/b"
name = "notes"
`
	cfg, path := mdResolve(t, "linux", "/home/u", nil, text)
	if len(cfg.MarkdownSources) != 1 || mdSlash(cfg.MarkdownSources[0].Path) != "/w/a" {
		t.Errorf("MarkdownSources = %v, want only the first entry (/w/a)", cfg.MarkdownSources)
	}
	// Both entries have a name line; the problem points at the second one.
	line := 0
	for i, l := range strings.Split(text, "\n") {
		if strings.HasPrefix(l, "name") {
			line = i + 1
		}
	}
	wantProblem(t, cfg, path, line, 1, "markdown.sources[1].name", "duplicate", "markdown.sources[0]")
}

// TestMarkdownDuplicateDefaultName checks that two entries whose default names
// are equal also clash.
//
// @created-by T006
// @spec FR-007
func TestMarkdownDuplicateDefaultName(t *testing.T) {
	text := "[[markdown.sources]]\npath = \"/a/notes\"\n\n[[markdown.sources]]\npath = \"/b/notes\"\n"
	cfg, _ := mdResolve(t, "linux", "/home/u", nil, text)
	if len(cfg.MarkdownSources) != 1 || mdSlash(cfg.MarkdownSources[0].Path) != "/a/notes" {
		t.Errorf("MarkdownSources = %v, want only the first entry", cfg.MarkdownSources)
	}
	if len(cfg.MarkdownProblems) != 1 || !strings.Contains(cfg.MarkdownProblems[0].Msg, "markdown.sources[1].name") {
		t.Errorf("MarkdownProblems = %v, want one problem for markdown.sources[1].name", cfg.MarkdownProblems)
	}
}

// TestMarkdownSourceSync checks the key sync: a missing key means true, a boolean
// is kept, and a value that is not a boolean disables the entry with a problem at
// the key position.
//
// @created-by T001
// @spec FR-007
func TestMarkdownSourceSync(t *testing.T) {
	text := "[[markdown.sources]]\npath = \"/w/a\"\n\n[[markdown.sources]]\npath = \"/w/b\"\nsync = false\n\n[[markdown.sources]]\npath = \"/w/c\"\nsync = true\n"
	cfg, _ := mdResolve(t, "linux", "/home/u", nil, text)
	if len(cfg.MarkdownProblems) != 0 || len(cfg.MarkdownSources) != 3 {
		t.Fatalf("sources = %v, problems = %v, want 3 sources and no problem", cfg.MarkdownSources, cfg.MarkdownProblems)
	}
	for i, want := range []bool{true, false, true} {
		if got := cfg.MarkdownSources[i].Sync; got != want {
			t.Errorf("source %d Sync = %v, want %v", i, got, want)
		}
	}

	for _, bad := range []string{`"no"`, `0`, `[true]`} {
		text := "[[markdown.sources]]\npath = \"/w/a\"\n  sync = " + bad + "\n"
		cfg, path := mdResolve(t, "linux", "/home/u", nil, text)
		if len(cfg.MarkdownSources) != 0 {
			t.Errorf("sync = %s: MarkdownSources = %v, want the entry disabled", bad, cfg.MarkdownSources)
		}
		line, col := mdLine(t, text, "sync")
		wantProblem(t, cfg, path, line, col, "markdown.sources[0].sync", "must be true or false")
	}
}

// TestMarkdownSyncOffNames checks that a dropped entry keeps its sync intent: the name
// of an entry that a problem disables and that has a sync key which is not true is in
// MarkdownSyncOffNames (fail closed).
//
// @created-by phase-1-review
func TestMarkdownSyncOffNames(t *testing.T) {
	for _, tc := range []struct {
		name, text string
		want       []string
		enabled    int
	}{
		{"wrong type", "[[markdown.sources]]\npath = \"/w/priv\"\nsync = \"false\"\n", []string{"priv"}, 0},
		{"false and bad namespace", "[[markdown.sources]]\npath = \"/w/priv\"\nname = \"secret\"\nnamespace = \"Bad\"\nsync = false\n", []string{"secret"}, 0},
		{"true and bad namespace", "[[markdown.sources]]\npath = \"/w/priv\"\nnamespace = \"Bad\"\nsync = true\n", nil, 0},
		{"no sync and bad key", "[[markdown.sources]]\npath = \"/w/priv\"\nnamespace = \"Bad\"\n", nil, 0},
		{"valid false is not listed", "[[markdown.sources]]\npath = \"/w/priv\"\nsync = false\n", nil, 1},
		{"duplicate with false", "[[markdown.sources]]\npath = \"/w/a\"\n\n[[markdown.sources]]\npath = \"/w/a\"\nname = \"copy\"\nsync = false\n", []string{"copy"}, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg, _ := mdResolve(t, "linux", "/home/u", nil, tc.text)
			if !reflect.DeepEqual(cfg.MarkdownSyncOffNames, tc.want) {
				t.Errorf("MarkdownSyncOffNames = %v, want %v", cfg.MarkdownSyncOffNames, tc.want)
			}
			if len(cfg.MarkdownSources) != tc.enabled {
				t.Errorf("MarkdownSources = %v, want %d entries", cfg.MarkdownSources, tc.enabled)
			}
		})
	}
}
