package markdown

import (
	"slices"
	"testing"
)

// @created-by T016
func TestParseConfigDefaults(t *testing.T) {
	cfg, err := ParseConfig(`{"root": "C:\\Notes"}`)
	if err != nil {
		t.Fatalf("ParseConfig: %v", err)
	}

	if cfg.Root != `C:\Notes` || len(cfg.Exclude) != 0 {
		t.Errorf("unexpected config %+v", cfg)
	}

	if cfg.MaxSegmentChars != 8000 || cfg.MaxFileBytes != 1048576 {
		t.Errorf("limits = %d and %d, want the defaults 8000 and 1048576", cfg.MaxSegmentChars, cfg.MaxFileBytes)
	}
}

// @created-by T016
func TestParseConfigLimitsAndExclude(t *testing.T) {
	cfg, err := ParseConfig(`{"root":"/n","exclude":["drafts/**","*.tmp.md"],"max_segment_chars":500,"max_file_bytes":2048}`)
	if err != nil {
		t.Fatalf("ParseConfig: %v", err)
	}

	if !slices.Equal(cfg.Exclude, []string{"drafts/**", "*.tmp.md"}) {
		t.Errorf("Exclude = %q", cfg.Exclude)
	}

	if cfg.MaxSegmentChars != 500 || cfg.MaxFileBytes != 2048 {
		t.Errorf("limits = %d and %d, want 500 and 2048", cfg.MaxSegmentChars, cfg.MaxFileBytes)
	}
}

// @created-by T016
func TestParseConfigNonPositiveLimitUsesDefault(t *testing.T) {
	cfg, err := ParseConfig(`{"root":"/n","max_segment_chars":-5,"max_file_bytes":0}`)
	if err != nil {
		t.Fatalf("ParseConfig: %v", err)
	}

	if cfg.MaxSegmentChars != DefaultMaxSegmentChars || cfg.MaxFileBytes != DefaultMaxFileBytes {
		t.Errorf("limits = %d and %d, want the defaults", cfg.MaxSegmentChars, cfg.MaxFileBytes)
	}
}

// @created-by T016
func TestParseConfigBadJSON(t *testing.T) {
	for _, in := range []string{"", "{", `{"root": 5}`, `{"exclude": "x"}`} {
		if _, err := ParseConfig(in); err == nil {
			t.Errorf("ParseConfig(%q) returned no error", in)
		}
	}
}
