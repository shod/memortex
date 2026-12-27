package claudecode

import (
	"encoding/json"
	"errors"
	"runtime"
	"strings"
)

// errInvalidConfig is the only error ParseConfig returns. It never carries
// the JSON text, because the config may hold paths the user wants private.
var errInvalidConfig = errors.New("config: invalid claude_code source config")

// Config is the parsed source configuration of a claude_code source
// (contracts/source-config.md).
type Config struct {
	// Roots are Claude Code "projects" folders. Variables are not expanded yet.
	Roots []string
	// ExcludeCwd lists folders whose sessions are skipped as excluded.
	ExcludeCwd []string
	// ExcludeProjectsGlob holds path.Match patterns on project folder names.
	ExcludeProjectsGlob []string
	// ExcludeCwdGlob holds path.Match patterns on the last folder name of the
	// session cwd. The Claude Code ParseConfig never fills it.
	//
	// @created-by T008
	ExcludeCwdGlob []string
}

type configJSON struct {
	Roots               []string `json:"roots"`
	ExcludeCwd          []string `json:"exclude_cwd"`
	ExcludeProjectsGlob []string `json:"exclude_projects_glob"`
}

// ParseConfig parses sources.config_json. Missing keys get defaults, unknown
// keys are ignored and a value of a wrong type returns errInvalidConfig.
func ParseConfig(raw string) (Config, error) {
	var in configJSON
	if strings.TrimSpace(raw) != "" {
		if err := json.Unmarshal([]byte(raw), &in); err != nil {
			return Config{}, errInvalidConfig
		}
	}
	cfg := Config{
		Roots:               in.Roots,
		ExcludeCwd:          in.ExcludeCwd,
		ExcludeProjectsGlob: in.ExcludeProjectsGlob,
	}
	if cfg.Roots == nil {
		cfg.Roots = defaultRoots(runtime.GOOS)
	}
	return cfg, nil
}

// DefaultConfigJSON returns the config_json of the default source row for
// the given GOOS value (research R10).
func DefaultConfigJSON(goos string) string {
	b, err := json.Marshal(configJSON{
		Roots:               defaultRoots(goos),
		ExcludeCwd:          []string{},
		ExcludeProjectsGlob: []string{},
	})
	if err != nil {
		return "{}"
	}
	return string(b)
}

func defaultRoots(goos string) []string {
	if goos == "windows" {
		return []string{`%USERPROFILE%\.claude\projects`}
	}
	return []string{"$HOME/.claude/projects"}
}

// expandEnv expands %NAME%, $NAME and ${NAME} (research R11). It returns
// false when a variable is unknown (getenv returns an empty string). A lone
// '%' or '$' and an unclosed brace stay as they are.
func expandEnv(s string, getenv func(string) string) (string, bool) {
	var b strings.Builder
	for i := 0; i < len(s); {
		switch c := s[i]; {
		case c == '%':
			end := strings.IndexByte(s[i+1:], '%')
			if end <= 0 {
				b.WriteByte(c)
				i++
				continue
			}
			v := getenv(s[i+1 : i+1+end])
			if v == "" {
				return "", false
			}
			b.WriteString(v)
			i += end + 2
		case c == '$' && i+1 < len(s) && s[i+1] == '{':
			end := strings.IndexByte(s[i+2:], '}')
			if end < 0 {
				b.WriteString(s[i:])
				return b.String(), true
			}
			v := getenv(s[i+2 : i+2+end])
			if v == "" {
				return "", false
			}
			b.WriteString(v)
			i += end + 3
		case c == '$':
			j := i + 1
			for j < len(s) && isNameByte(s[j]) {
				j++
			}
			if j == i+1 {
				b.WriteByte(c)
				i++
				continue
			}
			v := getenv(s[i+1 : j])
			if v == "" {
				return "", false
			}
			b.WriteString(v)
			i = j
		default:
			b.WriteByte(c)
			i++
		}
	}
	return b.String(), true
}

func isNameByte(c byte) bool {
	return c == '_' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

// isWindowsPath reports whether p looks like a Windows path: it has a
// backslash or starts with a drive letter and a colon.
func isWindowsPath(p string) bool {
	if strings.Contains(p, `\`) {
		return true
	}
	return len(p) >= 2 && p[1] == ':' &&
		(p[0] >= 'a' && p[0] <= 'z' || p[0] >= 'A' && p[0] <= 'Z')
}

// normPath normalizes a path for comparison (research R12): slashes become
// backslashes for Windows-style paths, the trailing separator is removed and
// the text is lower-cased.
func normPath(p string) string {
	if isWindowsPath(p) {
		p = strings.ReplaceAll(p, "/", `\`)
		p = strings.TrimRight(p, `\`)
	} else {
		p = strings.TrimRight(p, "/")
	}
	return strings.ToLower(p)
}

// isUnder reports whether path equals dir or is inside it. A match must end
// at a separator, so C:\Projects\scribe2 is not under C:\Projects\scribe.
func isUnder(path, dir string) bool {
	if dir == "" || path == "" {
		return false
	}
	d := normPath(dir)
	p := normPath(path)
	if p == d {
		return true
	}
	sep := "/"
	if isWindowsPath(dir) {
		sep = `\`
	}
	return strings.HasPrefix(p, d+sep)
}
