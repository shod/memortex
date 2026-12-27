package codex

import (
	"runtime"

	"github.com/shod/memortex/internal/collector/claudecode"
)

// New builds the Codex collector: the Claude Code collector with the Codex
// dialect and the config of the codex source (contracts/collector-api.md).
// The config in opts is replaced by the parsed rawConfig. When the user gave
// no roots, the default roots may be missing without a root_missing warning
// (FR-004).
//
// @created-by T013
// @spec FR-004
func New(opts claudecode.Options, rawConfig string) (*claudecode.Collector, error) {
	cfg, defaultRoots, err := ParseConfig(rawConfig, runtime.GOOS)
	if err != nil {
		return nil, err
	}
	opts.Config = cfg
	opts.Dialect = NewDialect()
	opts.QuietMissingRoots = defaultRoots
	return claudecode.New(opts)
}
