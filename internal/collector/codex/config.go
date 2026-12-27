package codex

import (
	"encoding/json"
	"errors"
	"strings"

	"github.com/shod/memortex/internal/collector/claudecode"
)

// DefaultConfigJSON is the config_json of the default codex source row.
//
// @created-by T009
const DefaultConfigJSON = "{}"

// errInvalidConfig is the only error ParseConfig returns. It never carries
// the JSON text, because the config may hold paths the user wants private.
var errInvalidConfig = errors.New("config: invalid codex source config")

type configJSON struct {
	Roots               []string `json:"roots"`
	ExcludeCwd          []string `json:"exclude_cwd"`
	ExcludeProjectsGlob []string `json:"exclude_projects_glob"`
}

// ParseConfig parses sources.config_json of a codex source
// (contracts/source-config.md). Missing roots give the default roots and
// defaultRoots = true. Variables in roots are not expanded here; the
// collector expands them at run time. A root is kept as written, also a WSL
// path. exclude_projects_glob maps to Config.ExcludeCwdGlob. Unknown keys are
// ignored; a value of a wrong type returns a safe error without input text.
//
// @created-by T009
func ParseConfig(raw, goos string) (cfg claudecode.Config, defaultRoots bool, err error) {
	var in configJSON
	if strings.TrimSpace(raw) != "" {
		if jerr := json.Unmarshal([]byte(raw), &in); jerr != nil {
			return claudecode.Config{}, false, errInvalidConfig
		}
	}
	cfg = claudecode.Config{
		Roots:          in.Roots,
		ExcludeCwd:     in.ExcludeCwd,
		ExcludeCwdGlob: in.ExcludeProjectsGlob,
	}
	if cfg.Roots == nil {
		cfg.Roots = defaultRootList(goos)
		defaultRoots = true
	}
	return cfg, defaultRoots, nil
}

// defaultRootList returns the default Codex roots (research R8).
func defaultRootList(goos string) []string {
	if goos == "windows" {
		return []string{
			`%CODEX_HOME%\sessions`,
			`%CODEX_HOME%\archived_sessions`,
			`%USERPROFILE%\.codex\sessions`,
			`%USERPROFILE%\.codex\archived_sessions`,
		}
	}
	return []string{
		"$CODEX_HOME/sessions",
		"$CODEX_HOME/archived_sessions",
		"$HOME/.codex/sessions",
		"$HOME/.codex/archived_sessions",
	}
}
