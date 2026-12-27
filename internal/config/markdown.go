package config

import (
	"fmt"
	"path"
	"strings"
)

// Default and allowed values of the [markdown] limits.
//
// @created-by T007
// @spec FR-007
const (
	// DefaultMarkdownMaxSegmentChars is the default markdown.max_segment_chars.
	DefaultMarkdownMaxSegmentChars = 8000
	// DefaultMarkdownMaxFileBytes is the default markdown.max_file_bytes.
	DefaultMarkdownMaxFileBytes = 1048576

	minMarkdownSegmentChars = 1000
	maxMarkdownSegmentChars = 12000
	minMarkdownFileBytes    = 1024
	maxMarkdownFileBytes    = 16777216

	markdownNamespacePersonal = "personal"
	markdownNamespaceWork     = "work"
)

// rawMarkdown is the [markdown] table.
//
// @created-by T007
// @spec FR-007
type rawMarkdown struct {
	MaxSegmentChars *int                `toml:"max_segment_chars"`
	MaxFileBytes    *int                `toml:"max_file_bytes"`
	Sources         []rawMarkdownSource `toml:"sources"`
}

// rawMarkdownSource is one [[markdown.sources]] entry.
//
// @created-by T007
// @modified-by T001
// @spec FR-007
type rawMarkdownSource struct {
	Path      *string  `toml:"path"`
	Name      *string  `toml:"name"`
	Namespace *string  `toml:"namespace"`
	Exclude   []string `toml:"exclude"`
	// Sync is read as a free value, so a wrong type is a config problem of the entry
	// and does not fail the whole file.
	//
	// @created-by T001
	Sync any `toml:"sync"`
}

// textPos is a 1-based line and column in the config file. The zero value means
// the position is unknown.
//
// @created-by T007
type textPos struct{ line, col int }

// markdownEntry is a raw source entry with the positions of its keys.
//
// @created-by T007
type markdownEntry struct {
	raw                       rawMarkdownSource
	header, path, name, nsPos textPos
	// syncPos is the position of the key sync.
	//
	// @created-by T001
	syncPos textPos
}

// markdownFile is the decoded [markdown] table with key positions. Resolve
// checks it, because the checks need the data folder, the environment and the
// operating system.
//
// @created-by T007
// @spec FR-007
type markdownFile struct {
	maxSegment, maxFile *int
	segmentPos, filePos textPos
	sources             []markdownEntry
}

// newMarkdownFile pairs the decoded [markdown] table with the key positions
// found in the file text.
//
// @created-by T007
// @modified-by T001
// @spec FR-007
func newMarkdownFile(data []byte, raw *rawMarkdown) markdownFile {
	if raw == nil {
		return markdownFile{}
	}
	mf := markdownFile{maxSegment: raw.MaxSegmentChars, maxFile: raw.MaxFileBytes}
	mf.sources = make([]markdownEntry, len(raw.Sources))
	for i, s := range raw.Sources {
		mf.sources[i].raw = s
	}

	table, entry := "", -1
	for i, l := range strings.Split(string(data), "\n") {
		trimmed := strings.TrimSpace(l)
		pos := textPos{line: i + 1, col: len(l) - len(strings.TrimLeft(l, " \t")) + 1}
		if name, array, ok := tableHeader(trimmed); ok {
			table = name
			if array && name == "markdown.sources" {
				entry++
				if entry < len(mf.sources) {
					mf.sources[entry].header = pos
				}
			}
			continue
		}
		key := leadingKey(trimmed)
		switch {
		case table == "markdown" && key == "max_segment_chars":
			mf.segmentPos = pos
		case table == "markdown" && key == "max_file_bytes":
			mf.filePos = pos
		case table == "markdown.sources" && entry >= 0 && entry < len(mf.sources):
			e := &mf.sources[entry]
			switch key {
			case "path":
				e.path = pos
			case "name":
				e.name = pos
			case "namespace":
				e.nsPos = pos
			case "sync":
				e.syncPos = pos
			}
		}
	}
	return mf
}

// tableHeader parses a TOML table header line such as "[markdown]" or
// "[[markdown.sources]]". It returns the table name without blanks.
//
// @created-by T007
func tableHeader(trimmed string) (name string, array, ok bool) {
	switch {
	case strings.HasPrefix(trimmed, "[["):
		end := strings.Index(trimmed, "]]")
		if end < 0 {
			return "", false, false
		}
		return strings.Join(strings.Fields(trimmed[2:end]), ""), true, true
	case strings.HasPrefix(trimmed, "["):
		end := strings.Index(trimmed, "]")
		if end < 0 {
			return "", false, false
		}
		return strings.Join(strings.Fields(trimmed[1:end]), ""), false, true
	}
	return "", false, false
}

// leadingKey returns the key of a "key = value" line (bare or quoted), or "".
//
// @created-by T007
func leadingKey(trimmed string) string {
	var key, rest string
	if trimmed != "" && (trimmed[0] == '"' || trimmed[0] == '\'') {
		end := strings.IndexByte(trimmed[1:], trimmed[0])
		if end < 0 {
			return ""
		}
		key, rest = trimmed[1:1+end], trimmed[end+2:]
	} else {
		end := strings.IndexFunc(trimmed, func(r rune) bool {
			return r != '_' && r != '-' && (r < '0' || r > '9') && (r < 'a' || r > 'z') && (r < 'A' || r > 'Z')
		})
		if end < 0 {
			return ""
		}
		key, rest = trimmed[:end], trimmed[end:]
	}
	if strings.HasPrefix(strings.TrimLeft(rest, " \t"), "=") {
		return key
	}
	return ""
}

// resolveMarkdown applies defaults and checks the markdown settings. It fills
// the Markdown fields of cfg; every problem goes to cfg.MarkdownProblems and
// never stops the start (spec FR-007).
//
// @created-by T007
// @modified-by T001
// @modified-by phase-1-review
// @spec FR-007
func resolveMarkdown(cfg *Config, mf markdownFile, env func(string) string, goos, home string) {
	cfg.MarkdownMaxSegmentChars = DefaultMarkdownMaxSegmentChars
	cfg.MarkdownMaxFileBytes = DefaultMarkdownMaxFileBytes
	problem := func(pos textPos, format string, args ...any) {
		cfg.MarkdownProblems = append(cfg.MarkdownProblems, &Error{
			Path: cfg.ConfigPath, Line: pos.line, Column: pos.col, Msg: fmt.Sprintf(format, args...),
		})
	}

	if v := mf.maxSegment; v != nil {
		if *v < minMarkdownSegmentChars || *v > maxMarkdownSegmentChars {
			problem(mf.segmentPos, "markdown.max_segment_chars: must be %d..%d, got %d", minMarkdownSegmentChars, maxMarkdownSegmentChars, *v)
		} else {
			cfg.MarkdownMaxSegmentChars = *v
		}
	}
	if v := mf.maxFile; v != nil {
		if *v < minMarkdownFileBytes || *v > maxMarkdownFileBytes {
			problem(mf.filePos, "markdown.max_file_bytes: must be %d..%d, got %d", minMarkdownFileBytes, maxMarkdownFileBytes, *v)
		} else {
			cfg.MarkdownMaxFileBytes = *v
		}
	}

	type accepted struct {
		index int
		key   string // path key for the duplicate check
		name  string
	}
	var kept []accepted
	for i, e := range mf.sources {
		label := fmt.Sprintf("markdown.sources[%d]", i)
		bad := false
		fail := func(pos textPos, field, format string, args ...any) {
			bad = true
			if pos == (textPos{}) {
				pos = e.header
			}
			problem(pos, "%s.%s: %s", label, field, fmt.Sprintf(format, args...))
		}

		src := MarkdownSource{Namespace: markdownNamespacePersonal}
		raw := ""
		if e.raw.Path != nil {
			raw = strings.TrimSpace(*e.raw.Path)
		}
		pathPos := e.path
		if pathPos == (textPos{}) {
			pathPos = e.header
		}
		switch raw {
		case "":
			fail(pathPos, "path", "required")
		default:
			clean := cleanSourcePath(expandSourcePath(raw, env, home))
			if abs, _ := classifyRoot(clean); !abs {
				fail(pathPos, "path", "must be absolute")
			} else if cfg.DataDir != "" && insideDir(clean, cfg.DataDir) {
				fail(pathPos, "path", "must not be inside the data folder")
			} else {
				src.Path = clean
			}
		}

		if e.raw.Name != nil {
			src.Name = *e.raw.Name
			if !validSourceName(src.Name) {
				fail(e.name, "name", "use a-z, 0-9, - and _")
			}
		} else if src.Path != "" {
			src.Name = lastSegment(src.Path)
			if src.Name == "" || strings.HasSuffix(src.Name, ":") {
				fail(pathPos, "name", "required for this path")
			}
		}

		if e.raw.Namespace != nil {
			src.Namespace = *e.raw.Namespace
			if src.Namespace != markdownNamespacePersonal && src.Namespace != markdownNamespaceWork {
				fail(e.nsPos, "namespace", "must be personal or work")
			}
		}
		src.Sync = true
		syncOff := false
		if e.raw.Sync != nil {
			if v, ok := e.raw.Sync.(bool); ok {
				src.Sync = v
				syncOff = !v
			} else {
				syncOff = true
				fail(e.syncPos, "sync", "must be true or false")
			}
		}
		// Fail closed: an entry that is dropped below keeps its sync intent. A sync key that
		// is not the boolean true counts as off (a false or a wrong type).
		noteSyncOff := func() {
			if syncOff && src.Name != "" {
				cfg.MarkdownSyncOffNames = append(cfg.MarkdownSyncOffNames, src.Name)
			}
		}
		if bad {
			noteSyncOff()
			continue
		}

		key := src.Path
		if goos == "windows" {
			key = strings.ToLower(key)
		}
		dup := false
		for _, k := range kept {
			if k.key == key {
				fail(pathPos, "path", "duplicate of markdown.sources[%d]", k.index)
				dup = true
				break
			}
			if k.name == src.Name {
				namePos := e.name
				if namePos == (textPos{}) {
					namePos = pathPos
				}
				fail(namePos, "name", "duplicate of markdown.sources[%d]", k.index)
				dup = true
				break
			}
		}
		if dup {
			noteSyncOff()
			continue
		}

		if len(e.raw.Exclude) > 0 {
			src.Exclude = append([]string(nil), e.raw.Exclude...)
		}
		kept = append(kept, accepted{index: i, key: key, name: src.Name})
		cfg.MarkdownSources = append(cfg.MarkdownSources, src)
	}
}

// validSourceName reports whether name is non-empty and holds only a-z, 0-9,
// "-" and "_".
//
// @created-by T007
func validSourceName(name string) bool {
	if name == "" {
		return false
	}
	for _, r := range name {
		if r != '-' && r != '_' && (r < '0' || r > '9') && (r < 'a' || r > 'z') {
			return false
		}
	}
	return true
}

// lastSegment returns the last folder name of p, with either separator.
//
// @created-by T007
func lastSegment(p string) string {
	p = strings.TrimRight(p, `/\`)
	if i := strings.LastIndexAny(p, `/\`); i >= 0 {
		return p[i+1:]
	}
	return p
}

// cleanSourcePath cleans a path the same way on every OS. A drive or UNC path
// keeps its backslashes; any other path keeps its form.
//
// @created-by T007
func cleanSourcePath(s string) string {
	drive := len(s) >= 2 && s[1] == ':' && (s[0]|0x20 >= 'a' && s[0]|0x20 <= 'z')
	unc := strings.HasPrefix(s, `\\`)
	if !drive && !unc {
		return path.Clean(s)
	}
	t := strings.ReplaceAll(s, `\`, "/")
	if unc {
		t = "/" + path.Clean(t)
	} else {
		t = path.Clean(t)
	}
	return strings.ReplaceAll(t, "/", `\`)
}

// expandSourcePath expands a leading "~" and the variables $VAR, ${VAR} and
// %VAR%. A variable that is not set stays as written, so the path is rejected
// later instead of pointing at a wrong folder.
//
// @created-by T007
func expandSourcePath(s string, env func(string) string, home string) string {
	if home != "" && (s == "~" || strings.HasPrefix(s, "~/") || strings.HasPrefix(s, `~\`)) {
		s = home + s[1:]
	}
	isName := func(r byte) bool {
		return r == '_' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z'
	}
	var b strings.Builder
	for i := 0; i < len(s); {
		c := s[i]
		name, end := "", 0
		switch {
		case c == '%':
			if j := strings.IndexByte(s[i+1:], '%'); j > 0 {
				name, end = s[i+1:i+1+j], i+j+2
			}
		case c == '$' && i+1 < len(s) && s[i+1] == '{':
			if j := strings.IndexByte(s[i+2:], '}'); j > 0 {
				name, end = s[i+2:i+2+j], i+j+3
			}
		case c == '$':
			j := i + 1
			for j < len(s) && isName(s[j]) {
				j++
			}
			if j > i+1 {
				name, end = s[i+1:j], j
			}
		}
		valid := name != ""
		for k := 0; valid && k < len(name); k++ {
			valid = isName(name[k])
		}
		if valid {
			if v := env(name); v != "" {
				b.WriteString(v)
				i = end
				continue
			}
		}
		b.WriteByte(c)
		i++
	}
	return b.String()
}
