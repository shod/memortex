package config

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strings"
	"testing"
	"unicode"
)

var (
	// templateTableRe matches a commented table header line such as "# [sync]",
	// "# [bundle.folders]" or the array-of-tables form "# [[markdown.sources]]".
	//
	// @modified-by T006
	templateTableRe = regexp.MustCompile(`^# \[{1,2}([a-z_.]+)\]{1,2}$`)
	// templateKeyRe matches a commented key line such as "# api_port = 47821".
	templateKeyRe = regexp.MustCompile(`^# ([a-z_]+) = `)
)

// templateLines splits the template text for goos into lines, without line
// endings.
//
// @created-by T004
func templateLines(goos string) []string {
	text := strings.ReplaceAll(Template(goos), "\r\n", "\n")
	return strings.Split(text, "\n")
}

// templateKeyLine is one "# key = value" line of the template.
//
// @created-by T004
type templateKeyLine struct {
	index int    // index in the lines slice
	table string // table name from the last "# [table]" line, or ""
	key   string // key name without the table
}

// scanTemplate returns the key lines and the index of each table header line.
//
// @created-by T004
func scanTemplate(lines []string) (keys []templateKeyLine, tables map[string]int) {
	tables = map[string]int{}
	table := ""
	for i, line := range lines {
		if m := templateTableRe.FindStringSubmatch(line); m != nil {
			table = m[1]
			tables[table] = i
			continue
		}
		if m := templateKeyRe.FindStringSubmatch(line); m != nil {
			keys = append(keys, templateKeyLine{index: i, table: table, key: m[1]})
		}
	}
	return keys, tables
}

// fullKey returns the dotted key name ("sync.dir" or "api_port").
//
// @created-by T004
func (k templateKeyLine) fullKey() string {
	if k.table == "" {
		return k.key
	}
	return k.table + "." + k.key
}

// tomlKeys walks the toml tags of typ and returns the dotted key names.
//
// @created-by T004
func tomlKeys(typ reflect.Type, prefix string) []string {
	var out []string
	for i := range typ.NumField() {
		f := typ.Field(i)
		tag := f.Tag.Get("toml")
		if tag == "" {
			continue
		}
		ft := f.Type
		if ft.Kind() == reflect.Pointer && ft.Elem().Kind() == reflect.Struct {
			out = append(out, tomlKeys(ft.Elem(), prefix+tag+".")...)
			continue
		}
		if ft.Kind() == reflect.Slice && ft.Elem().Kind() == reflect.Struct {
			// An array of tables such as [[markdown.sources]].
			out = append(out, tomlKeys(ft.Elem(), prefix+tag+".")...)
			continue
		}
		out = append(out, prefix+tag)
	}
	return out
}

// templateEnv returns a fake environment for goos with default folders.
//
// @created-by T004
func templateEnv(goos string) func(string) string {
	if goos == "windows" {
		return mapEnv(map[string]string{
			"APPDATA":      `C:\Users\u\AppData\Roaming`,
			"LOCALAPPDATA": `C:\Users\u\AppData\Local`,
		})
	}
	return mapEnv(map[string]string{"XDG_CONFIG_HOME": "/cfg", "XDG_DATA_HOME": "/data"})
}

// TestTemplateAllLinesCommented checks that the template is not empty and every
// non-empty line is a comment.
//
// @created-by T004
// @spec FR-003
func TestTemplateAllLinesCommented(t *testing.T) {
	for _, goos := range []string{"linux", "windows"} {
		text := Template(goos)
		if strings.TrimSpace(text) == "" {
			t.Fatalf("Template(%q) is empty", goos)
		}
		for i, line := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
			if line == "" {
				continue
			}
			if !strings.HasPrefix(line, "#") {
				t.Errorf("Template(%q) line %d is not a comment: %q", goos, i+1, line)
			}
		}
	}
}

// TestTemplateLineEndings checks the line ending per operating system (R5).
//
// @created-by T004
// @spec FR-001
func TestTemplateLineEndings(t *testing.T) {
	win := Template("windows")
	if !strings.Contains(win, "\r\n") {
		t.Fatalf("Template(windows) has no CRLF line ending")
	}
	if strings.Contains(strings.ReplaceAll(win, "\r\n", ""), "\n") {
		t.Errorf("Template(windows) has a bare LF")
	}
	lin := Template("linux")
	if !strings.Contains(lin, "\n") {
		t.Fatalf("Template(linux) has no line ending")
	}
	if strings.Contains(lin, "\r") {
		t.Errorf("Template(linux) has a CR")
	}
}

// TestTemplateKeysMatchStructs checks that the keys of the template equal the
// toml tags of the raw structs and the golden list, one line per key, inside
// its table block (contract rules 1 and 2).
//
// @created-by T004
// @spec FR-002
func TestTemplateKeysMatchStructs(t *testing.T) {
	var want []string
	want = append(want, tomlKeys(reflect.TypeFor[rawFile](), "")...)
	sort.Strings(want)

	golden, err := os.ReadFile(filepath.Join("testdata", "template_keys.txt"))
	if err != nil {
		t.Fatal(err)
	}
	var wantGolden []string
	for _, l := range strings.Split(strings.ReplaceAll(string(golden), "\r\n", "\n"), "\n") {
		if l = strings.TrimSpace(l); l != "" {
			wantGolden = append(wantGolden, l)
		}
	}
	sort.Strings(wantGolden)
	if !reflect.DeepEqual(want, wantGolden) {
		t.Fatalf("toml tags = %v, golden list = %v", want, wantGolden)
	}
	// The raw [collectors] field has no toml tag, so add its keys by hand
	// (specs/042-agent-collector-switch/research.md R2).
	want = append(want, "collectors.claude_code", "collectors.codex", "collectors.cursor")
	// The raw [modules.<name>] field has no toml tag either: the template shows
	// one example table (T015).
	want = append(want, "modules.example.enabled")

	lines := templateLines("linux")
	keys, tables := scanTemplate(lines)
	count := map[string]int{}
	for _, k := range keys {
		count[k.fullKey()]++
	}
	for _, key := range want {
		if count[key] != 1 {
			t.Errorf("key %q has %d lines in the template, want 1", key, count[key])
		}
	}
	for key := range count {
		if !contains(want, key) {
			t.Errorf("template has a line for unknown key %q", key)
		}
	}
	for _, k := range keys {
		if k.table != "" {
			if _, ok := tables[k.table]; !ok {
				t.Errorf("key %q is not inside a table block", k.fullKey())
			}
		}
	}
	// A table key must come after its header and not after a later header.
	for _, key := range want {
		i := strings.LastIndex(key, ".")
		if i < 0 {
			continue
		}
		table := key[:i]
		if _, found := tables[table]; !found {
			t.Errorf("table header %q is missing", "# ["+table+"]")
		}
	}
}

// contains reports whether s holds v.
//
// @created-by T004
func contains(s []string, v string) bool {
	for _, x := range s {
		if x == v {
			return true
		}
	}
	return false
}

// TestTemplateEachKeyLoads uncomments one key line (and its table header) at a
// time and checks that Load and Resolve accept the file (FR-004, SC-002).
//
// @created-by T004
// @spec FR-004
func TestTemplateEachKeyLoads(t *testing.T) {
	lines := templateLines("linux")
	keys, tables := scanTemplate(lines)
	if len(keys) == 0 {
		t.Fatal("template has no key lines")
	}
	for _, k := range keys {
		t.Run(k.fullKey(), func(t *testing.T) {
			edited := append([]string(nil), lines...)
			edited[k.index] = strings.TrimPrefix(edited[k.index], "# ")
			if k.table != "" {
				edited[tables[k.table]] = strings.TrimPrefix(edited[tables[k.table]], "# ")
			}
			path := filepath.Join(t.TempDir(), "config.toml")
			if err := os.WriteFile(path, []byte(strings.Join(edited, "\n")), 0o600); err != nil {
				t.Fatal(err)
			}
			if _, err := Load(path); err != nil {
				t.Fatalf("Load error = %v", err)
			}
			for _, goos := range []string{"windows", "linux"} {
				if _, err := Resolve(Overrides{ConfigPath: path}, templateEnv(goos), goos, "/home/u"); err != nil {
					t.Errorf("Resolve(%s) error = %v", goos, err)
				}
			}
		})
	}
}

// TestTemplateEqualsDefaults checks that the full template file gives the same
// Config as no file (FR-003, SC-003).
//
// @created-by T004
// @spec FR-003
func TestTemplateEqualsDefaults(t *testing.T) {
	text := Template("linux")
	if strings.TrimSpace(text) == "" {
		t.Fatal("template is empty")
	}
	dir := t.TempDir()
	withFile := filepath.Join(dir, "config.toml")
	if err := os.WriteFile(withFile, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	noFile := filepath.Join(dir, "absent.toml")
	for _, goos := range []string{"windows", "linux"} {
		env := templateEnv(goos)
		got, err := Resolve(Overrides{ConfigPath: withFile}, env, goos, "/home/u")
		if err != nil {
			t.Fatalf("Resolve(%s, template) error = %v", goos, err)
		}
		want, err := Resolve(Overrides{ConfigPath: noFile}, env, goos, "/home/u")
		if err != nil {
			t.Fatalf("Resolve(%s, no file) error = %v", goos, err)
		}
		got.ConfigPath, want.ConfigPath = "", ""
		gv, wv := reflect.ValueOf(got), reflect.ValueOf(want)
		for i := range gv.NumField() {
			if !reflect.DeepEqual(gv.Field(i).Interface(), wv.Field(i).Interface()) {
				t.Errorf("%s: field %s = %v, want %v", goos, gv.Type().Field(i).Name,
					gv.Field(i).Interface(), wv.Field(i).Interface())
			}
		}
	}
}

// bundleBlock returns the index range [start, end) of the commented [bundle]
// block: from the "# [bundle]" line to the end of the template block that holds
// "# [bundle.folders]". It returns ok = false when a header is missing.
//
// @created-by T011
func bundleBlock(lines []string) (start, end int, ok bool) {
	start, folders := -1, -1
	for i, line := range lines {
		switch line {
		case "# [bundle]":
			start = i
		case "# [bundle.folders]":
			folders = i
		}
	}
	if start < 0 || folders < start {
		return 0, 0, false
	}
	end = len(lines)
	for i := folders + 1; i < len(lines); i++ {
		if lines[i] == "" {
			end = i
			break
		}
	}
	return start, end, true
}

// TestTemplateBundleBlock checks that the template holds the commented [bundle]
// and [bundle.folders] blocks of the contract, with a commented key line in each.
//
// @created-by T011
// @spec FR-001
func TestTemplateBundleBlock(t *testing.T) {
	for _, goos := range []string{"linux", "windows"} {
		lines := templateLines(goos)
		start, end, ok := bundleBlock(lines)
		if !ok {
			t.Fatalf("Template(%q) has no ordered %q and %q headers", goos, "# [bundle]", "# [bundle.folders]")
		}
		block := strings.Join(lines[start:end], "\n")
		for _, want := range []string{"# path = ", "# team-notes = "} {
			if !strings.Contains(block, want) {
				t.Errorf("Template(%q) bundle block has no %q line", goos, want)
			}
		}
	}
}

// TestTemplateBundleBlockLoads uncomments the whole bundle block and checks that
// Load accepts the file.
//
// @created-by T011
// @spec FR-004
func TestTemplateBundleBlockLoads(t *testing.T) {
	lines := templateLines("linux")
	start, end, ok := bundleBlock(lines)
	if !ok {
		t.Fatal("template has no bundle block")
	}
	bundleLine := regexp.MustCompile(`^# (\[[a-z_.]+\]|[a-z_-]+ = .*)$`)
	edited := append([]string(nil), lines...)
	for i := start; i < end; i++ {
		if bundleLine.MatchString(edited[i]) {
			edited[i] = strings.TrimPrefix(edited[i], "# ")
		}
	}
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte(strings.Join(edited, "\n")), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); err != nil {
		t.Fatalf("Load error = %v", err)
	}
}

// markdownBlock returns the index range [start, end) of the commented markdown
// block: from the "# [markdown]" line to the line before the next table header
// that is not a markdown table, or to the end. It returns ok = false when the
// "# [markdown]" or the "# [[markdown.sources]]" header is missing.
//
// @created-by T006
func markdownBlock(lines []string) (start, end int, ok bool) {
	start, sources := -1, -1
	for i, line := range lines {
		switch line {
		case "# [markdown]":
			start = i
		case "# [[markdown.sources]]":
			if sources < 0 {
				sources = i
			}
		}
	}
	if start < 0 || sources < start {
		return 0, 0, false
	}
	end = len(lines)
	for i := start + 1; i < len(lines); i++ {
		if m := templateTableRe.FindStringSubmatch(lines[i]); m != nil && m[1] != "markdown" && !strings.HasPrefix(m[1], "markdown.") {
			end = i
			break
		}
	}
	return start, end, true
}

// TestTemplateMarkdownBlock checks that the template holds the commented
// [markdown] and [[markdown.sources]] blocks of the contract: the two limits
// with their defaults and allowed ranges, and the four source keys.
//
// @created-by T006
// @spec FR-007
func TestTemplateMarkdownBlock(t *testing.T) {
	for _, goos := range []string{"linux", "windows"} {
		lines := templateLines(goos)
		start, end, ok := markdownBlock(lines)
		if !ok {
			t.Fatalf("Template(%q) has no ordered %q and %q headers", goos, "# [markdown]", "# [[markdown.sources]]")
		}
		block := strings.Join(lines[start:end], "\n")
		for _, want := range []string{
			"# max_segment_chars = 8000",
			"Allowed: 1000..12000",
			"# max_file_bytes = 1048576",
			"Allowed: 1024..16777216",
			"# path = ",
			"# name = ",
			"# namespace = ",
			"# exclude = ",
		} {
			if !strings.Contains(block, want) {
				t.Errorf("Template(%q) markdown block has no %q", goos, want)
			}
		}
	}
}

// TestTemplateMarkdownBlockLoads uncomments the whole markdown block and checks
// that Load and Resolve accept the file with no markdown problem and at least
// one source.
//
// @created-by T006
// @spec FR-004
func TestTemplateMarkdownBlockLoads(t *testing.T) {
	lines := templateLines("linux")
	start, end, ok := markdownBlock(lines)
	if !ok {
		t.Fatal("template has no markdown block")
	}
	active := regexp.MustCompile(`^# (\[+[a-z_.]+\]+|[a-z_]+ = .*)$`)
	edited := append([]string(nil), lines...)
	for i := start; i < end; i++ {
		if active.MatchString(edited[i]) {
			edited[i] = strings.TrimPrefix(edited[i], "# ")
		}
	}
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte(strings.Join(edited, "\n")), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); err != nil {
		t.Fatalf("Load error = %v", err)
	}
	for _, goos := range []string{"windows", "linux"} {
		cfg, err := Resolve(Overrides{ConfigPath: path}, templateEnv(goos), goos, "/home/u")
		if err != nil {
			t.Fatalf("Resolve(%s) error = %v", goos, err)
		}
		if len(cfg.MarkdownProblems) != 0 {
			t.Errorf("Resolve(%s) MarkdownProblems = %v, want none", goos, cfg.MarkdownProblems)
		}
		if len(cfg.MarkdownSources) == 0 {
			t.Errorf("Resolve(%s) MarkdownSources is empty, want the example entries", goos)
		}
	}
}

// collectorsBlock returns the index range [start, end) of the commented
// [collectors] block: from the "# [collectors]" line to the next empty line, or
// to the end. It returns ok = false when the header is missing.
//
// @created-by T004
func collectorsBlock(lines []string) (start, end int, ok bool) {
	start = slices.Index(lines, "# [collectors]")
	if start < 0 {
		return 0, 0, false
	}
	end = len(lines)
	if n := slices.Index(lines[start:], ""); n >= 0 {
		end = start + n
	}
	return start, end, true
}

// TestTemplateCollectorsBlock checks that the commented [collectors] block of
// the template holds one line for each of the three switches, and that the
// uncommented block loads with all switches on and no problem. The raw field has
// no toml tag, so the struct key test does not cover these keys (research R2).
//
// @created-by T004
// @spec FR-001
// @spec FR-011
func TestTemplateCollectorsBlock(t *testing.T) {
	for _, goos := range []string{"linux", "windows"} {
		t.Run(goos, func(t *testing.T) {
			lines := templateLines(goos)
			start, end, ok := collectorsBlock(lines)
			if !ok {
				t.Fatalf("Template(%q) has no %q header", goos, "# [collectors]")
			}
			edited := slices.Clone(lines)
			edited[start] = strings.TrimPrefix(edited[start], "# ")
			for _, key := range []string{"claude_code", "codex", "cursor"} {
				want := "# " + key + " = true"
				i := slices.Index(lines[start:end], want)
				if i < 0 {
					t.Errorf("Template(%q) collectors block has no %q line", goos, want)
					continue
				}
				edited[start+i] = strings.TrimPrefix(want, "# ")
			}
			path := filepath.Join(t.TempDir(), "config.toml")
			if err := os.WriteFile(path, []byte(strings.Join(edited, "\n")), 0o600); err != nil {
				t.Fatal(err)
			}
			cfg, err := Resolve(Overrides{ConfigPath: path}, templateEnv(goos), goos, "/home/u")
			if err != nil {
				t.Fatalf("Resolve(%s) error = %v", goos, err)
			}
			if cfg.Collectors != (Collectors{}) {
				t.Errorf("Resolve(%s) Collectors = %+v, want all on", goos, cfg.Collectors)
			}
			if len(cfg.CollectorProblems) != 0 {
				t.Errorf("Resolve(%s) CollectorProblems = %v, want none", goos, cfg.CollectorProblems)
			}
		})
	}
}

// TestTemplateNoEnvValues checks that the text holds no value from the
// environment (FR-010).
//
// @created-by T004
// @spec FR-010
func TestTemplateNoEnvValues(t *testing.T) {
	const marker = "zz-marker-user-7431"
	t.Setenv("USERNAME", marker)
	t.Setenv("USER", marker)
	for _, goos := range []string{"windows", "linux"} {
		text := Template(goos)
		if strings.TrimSpace(text) == "" {
			t.Fatalf("Template(%q) is empty", goos)
		}
		if strings.Contains(text, marker) {
			t.Errorf("Template(%q) holds the user name from the environment", goos)
		}
	}
	// Compare whole words only: a short host name such as "home" or "sync" is
	// also a normal word of the template text.
	if host, err := os.Hostname(); err == nil && len(host) >= 6 {
		host = strings.ToLower(host)
		words := strings.FieldsFunc(strings.ToLower(Template("linux")), func(r rune) bool {
			return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '-' && r != '_'
		})
		for _, w := range words {
			if w == host {
				t.Errorf("Template holds the host name %q", host)
				break
			}
		}
	}
}

// assertNoTmp fails when a "*.tmp" file stays in dir (FR-006).
//
// @created-by T005
// @spec FR-006
func assertNoTmp(t *testing.T, dir string) {
	t.Helper()
	matches, err := filepath.Glob(filepath.Join(dir, "*.tmp"))
	if err != nil {
		t.Fatal(err)
	}
	if len(matches) > 0 {
		t.Errorf("temp files stay in %q: %v", dir, matches)
	}
}

// TestEnsureFileCreates checks that a missing folder and file are created with
// the template text.
//
// @created-by T005
// @spec FR-001
// @spec FR-006
func TestEnsureFileCreates(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "missing", "brain")
	path := filepath.Join(dir, "config.toml")
	created, err := EnsureFile(path, runtime.GOOS)
	if err != nil {
		t.Fatalf("EnsureFile error = %v", err)
	}
	if !created {
		t.Errorf("created = false, want true")
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("config file is not created: %v", err)
	}
	if want := Template(runtime.GOOS); string(got) != want || want == "" {
		t.Errorf("file content = %q, want the non-empty template %q", got, want)
	}
	assertNoTmp(t, dir)
}

// TestEnsureFileKeepsExisting checks that an existing file, with own text or
// empty, stays unchanged.
//
// @created-by T005
// @spec FR-005
func TestEnsureFileKeepsExisting(t *testing.T) {
	for name, content := range map[string]string{"own text": "api_port = 1234\n", "empty": ""} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "config.toml")
			if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
			created, err := EnsureFile(path, runtime.GOOS)
			if err != nil {
				t.Fatalf("EnsureFile error = %v", err)
			}
			if created {
				t.Errorf("created = true, want false")
			}
			got, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != content {
				t.Errorf("file content = %q, want %q", got, content)
			}
			assertNoTmp(t, dir)
		})
	}
}

// TestEnsureFileTargetIsFolder checks that a folder at the path gives an error.
//
// @created-by T005
// @spec FR-005
func TestEnsureFileTargetIsFolder(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
	created, err := EnsureFile(path, runtime.GOOS)
	if err == nil {
		t.Errorf("error = nil, want an error")
	}
	if created {
		t.Errorf("created = true, want false")
	}
	assertNoTmp(t, dir)
}

// TestEnsureFileReadOnlyFolder checks that a read-only folder gives an error
// and no file.
//
// @created-by T005
// @spec FR-006
func TestEnsureFileReadOnlyFolder(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("chmod does not make a folder read-only on Windows")
	}
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
	if f, err := os.Create(filepath.Join(dir, "probe")); err == nil {
		_ = f.Close()
		t.Skip("folder is still writable (running as root?)")
	}
	path := filepath.Join(dir, "config.toml")
	created, err := EnsureFile(path, runtime.GOOS)
	if err == nil {
		t.Errorf("error = nil, want an error")
	}
	if created {
		t.Errorf("created = true, want false")
	}
	if _, statErr := os.Stat(path); !errors.Is(statErr, os.ErrNotExist) {
		t.Errorf("file exists after a failed create: %v", statErr)
	}
	assertNoTmp(t, dir)
}

// TestEnsureFileLinkFailure checks that a link failure gives an error, no file
// at the path and no temp file.
//
// @created-by T005
// @spec FR-006
func TestEnsureFileLinkFailure(t *testing.T) {
	orig := link
	link = func(_, _ string) error { return errors.New("injected link failure") }
	t.Cleanup(func() { link = orig })

	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	created, err := EnsureFile(path, runtime.GOOS)
	if err == nil {
		t.Errorf("error = nil, want an error")
	}
	if created {
		t.Errorf("created = true, want false")
	}
	if _, statErr := os.Stat(path); !errors.Is(statErr, os.ErrNotExist) {
		t.Errorf("file exists after a link failure: %v", statErr)
	}
	assertNoTmp(t, dir)
}

// TestEnsureFileUnusualPath checks a path with spaces and non-Latin letters.
//
// @created-by T005
// @spec FR-001
func TestEnsureFileUnusualPath(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "my folder", "dossier de config é")
	path := filepath.Join(dir, "config fichier é.toml")
	created, err := EnsureFile(path, runtime.GOOS)
	if err != nil {
		t.Fatalf("EnsureFile error = %v", err)
	}
	if !created {
		t.Errorf("created = false, want true")
	}
	if _, err := os.Stat(path); err != nil {
		t.Errorf("config file is not created: %v", err)
	}
	assertNoTmp(t, dir)
}
