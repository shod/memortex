package markdown

import (
	"encoding/json"
	"fmt"
)

const (
	// DefaultMaxSegmentChars is the default split threshold in characters.
	//
	// @created-by T016
	DefaultMaxSegmentChars = 8000

	// DefaultMaxFileBytes is the default size limit of a file in bytes (1 MiB).
	//
	// @created-by T016
	DefaultMaxFileBytes int64 = 1048576
)

// Config is the decoded config_json of a markdown source.
//
// Root is the folder to read. Exclude holds glob patterns for paths that are
// skipped. MaxSegmentChars is the split threshold of a file body in
// characters; MaxFileBytes is the size above which a file is not read.
// ParseConfig fills the defaults.
//
// @created-by T015
// @modified-by T016
type Config struct {
	Root            string
	Exclude         []string
	MaxSegmentChars int
	MaxFileBytes    int64
}

// configJSON is the wire shape of config_json. A limit that is missing or not
// positive stays 0 and ParseConfig replaces it with the default.
//
// @created-by T016
type configJSON struct {
	Root            string   `json:"root"`
	Exclude         []string `json:"exclude"`
	MaxSegmentChars int      `json:"max_segment_chars"`
	MaxFileBytes    int64    `json:"max_file_bytes"`
}

// ParseConfig decodes the config_json of a markdown source and applies the
// defaults for the two limits (8000 characters and 1048576 bytes).
//
// @created-by T016
func ParseConfig(configJSONText string) (Config, error) {
	var raw configJSON

	err := json.Unmarshal([]byte(configJSONText), &raw)
	if err != nil {
		return Config{}, fmt.Errorf("markdown config: %w", err)
	}

	cfg := Config(raw)
	if cfg.MaxSegmentChars <= 0 {
		cfg.MaxSegmentChars = DefaultMaxSegmentChars
	}

	if cfg.MaxFileBytes <= 0 {
		cfg.MaxFileBytes = DefaultMaxFileBytes
	}

	return cfg, nil
}
