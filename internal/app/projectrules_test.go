package app

import (
	"reflect"
	"strings"
	"testing"

	"github.com/shod/memortex/internal/config"
)

// TestProjectRulesSetsHome checks that the home folder goes into the rules.
//
// @created-by T003
// @spec FR-009
func TestProjectRulesSetsHome(t *testing.T) {
	got := projectRules(config.Config{}, "/home/user")
	if got.Home != "/home/user" {
		t.Fatalf("Home = %q, want %q", got.Home, "/home/user")
	}
}

// TestProjectRulesEmptyHome checks that an unknown home stays empty.
//
// @created-by T003
// @spec FR-009
func TestProjectRulesEmptyHome(t *testing.T) {
	got := projectRules(config.Config{}, "")
	if got.Home != "" {
		t.Fatalf("Home = %q, want empty", got.Home)
	}
}

// testAWSKey builds a sample access key at run time, so no token-like
// literal sits in the source file.
func testAWSKey() string {
	return "AKI" + "A" + strings.Repeat("QWERTYUIOP", 2)[:16]
}

// TestProjectRulesCopiesWorktreeRoots checks that the roots reach the rules.
//
// @created-by T011
// @spec FR-006
func TestProjectRulesCopiesWorktreeRoots(t *testing.T) {
	cfg := config.Config{WorktreeRoots: []string{"/data/wt", "/other/trees"}}
	got := projectRules(cfg, "/home/user")
	want := []string{"/data/wt", "/other/trees"}
	if !reflect.DeepEqual(got.WorktreeRoots, want) {
		t.Fatalf("WorktreeRoots = %v, want %v", got.WorktreeRoots, want)
	}
}

// TestProjectRulesRedactsWorktreeRoots checks that a secret part of a root is masked.
//
// @created-by T011
// @spec FR-006
func TestProjectRulesRedactsWorktreeRoots(t *testing.T) {
	key := testAWSKey()
	cfg := config.Config{WorktreeRoots: []string{"/data/" + key + "/wt"}}
	got := projectRules(cfg, "")
	if len(got.WorktreeRoots) != 1 {
		t.Fatalf("WorktreeRoots = %v, want one root", got.WorktreeRoots)
	}
	if strings.Contains(got.WorktreeRoots[0], key) {
		t.Fatalf("root still holds the secret: %q", got.WorktreeRoots[0])
	}
	if !strings.Contains(got.WorktreeRoots[0], "[REDACTED") {
		t.Fatalf("root has no redaction marker: %q", got.WorktreeRoots[0])
	}
}

// TestProjectRulesNoWorktreeRoots checks that no roots give an empty list.
//
// @created-by T011
// @spec FR-006
func TestProjectRulesNoWorktreeRoots(t *testing.T) {
	got := projectRules(config.Config{}, "/home/user")
	if len(got.WorktreeRoots) != 0 {
		t.Fatalf("WorktreeRoots = %v, want empty", got.WorktreeRoots)
	}
}
