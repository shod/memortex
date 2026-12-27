package example_test

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shod/memortex-example-module/example"
	"github.com/shod/memortex/ext"
	"github.com/shod/memortex/ext/exttest"
)

// cardsAnswerCount returns the number of cards that example_cards answers without an input limit.
func cardsAnswerCount(t *testing.T, kit *exttest.Kit) int {
	t.Helper()
	ans := kit.CallTool("example_cards", map[string]any{})
	if ans.IsError {
		t.Fatalf("example_cards: %s", ans.Text)
	}
	var out struct {
		Cards []json.RawMessage `json:"cards"`
	}
	if err := json.Unmarshal([]byte(ans.Text), &out); err != nil {
		t.Fatalf("example_cards answer is not JSON: %v\n%s", err, ans.Text)
	}
	return len(out.Cards)
}

// seedPlainCards stores n cards.
func seedPlainCards(kit *exttest.Kit, n int) {
	seeds := make([]exttest.SeedCard, n)
	for i := range seeds {
		seeds[i] = exttest.SeedCard{Title: "card"}
	}
	kit.SeedCards(seeds...)
}

// TestModuleReadsLimitFromConfig checks that the module reads `limit` from [modules.example]
// with r.Config().Decode: example_cards without an input limit answers that many cards.
//
// @created-by T030
// @spec FR-018
func TestModuleReadsLimitFromConfig(t *testing.T) {
	kit := exttest.Start(t, exttest.Options{
		Modules: []ext.Module{example.New()},
		Config:  "[modules.example]\nlimit = 5\n",
	})
	seedPlainCards(kit, 8)

	if got := cardsAnswerCount(t, kit); got != 5 {
		t.Fatalf("example_cards answered %d cards, want 5 (limit = 5)", got)
	}
	res := kit.CLI("example", "cards")
	if got := len(strings.Split(strings.TrimSpace(res.Stdout), "\n")); res.Code != 0 || got != 5 {
		t.Fatalf("example cards printed %d lines (exit %d), want 5; stderr: %s", got, res.Code, res.Stderr)
	}
}

// TestModuleWithoutConfigUsesDefaultLimit checks the default: with no table, 20 cards.
//
// @created-by T030
func TestModuleWithoutConfigUsesDefaultLimit(t *testing.T) {
	kit := exttest.Start(t, exttest.Options{Modules: []ext.Module{example.New()}})
	seedPlainCards(kit, 22)
	if got := cardsAnswerCount(t, kit); got != 20 {
		t.Fatalf("example_cards answered %d cards, want 20", got)
	}
}

// writeConfig writes a config file with the given text and returns its path.
func writeConfig(t *testing.T, text string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	return path
}

// TestUnknownKeyIsConfigError checks that an unknown key in [modules.example] makes the CLI
// exit 3 with a message that names the key and does not print its value.
//
// @created-by T030
// @spec FR-018
func TestUnknownKeyIsConfigError(t *testing.T) {
	kit := exttest.Start(t, exttest.Options{Modules: []ext.Module{example.New()}})
	kit.Stop()
	bad := writeConfig(t, "[modules.example]\nlimit = 5\nfoo = \"hunter2-secret\"\n")

	res := kit.CLI("status", "--config", bad)
	if res.Code != 3 {
		t.Fatalf("status exit code = %d, want 3; stdout: %s stderr: %s", res.Code, res.Stdout, res.Stderr)
	}
	if !strings.Contains(res.Stderr, "foo") {
		t.Fatalf("stderr does not name the key foo: %s", res.Stderr)
	}
	if strings.Contains(res.Stdout+res.Stderr, "hunter2") {
		t.Fatalf("output has the config value: %s %s", res.Stdout, res.Stderr)
	}

	// The daemon start stops with the same error.
	if _, err := exttest.TryStart(t, exttest.Options{
		Modules: []ext.Module{example.New()},
		Config:  "[modules.example]\nfoo = 1\n",
	}); err == nil || !strings.Contains(err.Error(), "foo") {
		t.Fatalf("TryStart error = %v, want one that names foo", err)
	}
}

// TestLimitOutOfRangeIsConfigError checks that a limit out of range names the key.
//
// @created-by T030
func TestLimitOutOfRangeIsConfigError(t *testing.T) {
	_, err := exttest.TryStart(t, exttest.Options{
		Modules: []ext.Module{example.New()},
		Config:  "[modules.example]\nlimit = 500\n",
	})
	if err == nil || !strings.Contains(err.Error(), "limit") {
		t.Fatalf("TryStart error = %v, want one that names limit", err)
	}
}

// TestDisabledModuleIsNotBuilt checks that `enabled = false` gives a daemon with no tool,
// route, table or status line of the module, and a command that exits 2 as unknown.
//
// @created-by T030
// @spec FR-018
func TestDisabledModuleIsNotBuilt(t *testing.T) {
	kit := exttest.Start(t, exttest.Options{
		Modules: []ext.Module{example.New()},
		Config:  "[modules.example]\nenabled = false\n",
	})

	for _, name := range kit.ToolNames() {
		if strings.HasPrefix(name, "example_") {
			t.Fatalf("tool %q is listed for a disabled module", name)
		}
	}
	if rows := kit.Query(`SELECT name FROM sqlite_master WHERE name LIKE 'example%'`); len(rows) != 0 {
		t.Fatalf("an example object exists in the database: %v", rows)
	}

	if err := kit.TryRunJob("example", "sweep"); err == nil {
		t.Fatal("RunJob found the job sweep of a disabled module")
	}
	help := kit.CLI("--help")
	if help.Code != 0 || strings.Contains(help.Stdout, "example") {
		t.Fatalf("--help: exit %d, stdout %q; want no command of the disabled module", help.Code, help.Stdout)
	}

	res := kit.CLI("example", "list")
	if res.Code != 2 || !strings.Contains(res.Stderr, "unknown") {
		t.Fatalf("example list: exit %d, stderr %q; want exit 2 and unknown command", res.Code, res.Stderr)
	}
	res = kit.CLI("status")
	if strings.Contains(res.Stdout, "example:") || strings.Contains(res.Stdout, "no module") {
		t.Fatalf("status shows the disabled module:\n%s", res.Stdout)
	}
	st, err := kit.API().Status(t.Context())
	if err != nil {
		t.Fatalf("GET /status: %v", err)
	}
	if _, ok := st.Modules["example"]; ok {
		t.Fatalf("GET /status has modules.example: %s", st.Modules["example"])
	}

	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, kit.URL()+"/example/notes", http.NoBody)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET /example/notes: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode == http.StatusOK {
		t.Fatal("GET /example/notes answered 200 for a disabled module")
	}
}

// TestUnknownModuleTableWarns checks that a table of a module that the build lacks gives one
// line in status under the config path, one log record, and the daemon still starts.
//
// @created-by T030
// @spec FR-018
func TestUnknownModuleTableWarns(t *testing.T) {
	kit := exttest.Start(t, exttest.Options{
		Modules: []ext.Module{example.New()},
		Config:  "[modules.other]\nanything = \"secret-value\"\n",
	})

	res := kit.CLI("status")
	const want = `modules.other: this build has no module "other"; the table is skipped`
	lines := strings.Split(res.Stdout, "\n")
	at := -1
	for i, l := range lines {
		if strings.HasPrefix(l, "config_path:") {
			at = i
		}
	}
	if at < 0 || at+1 >= len(lines) || !strings.Contains(lines[at+1], want) {
		t.Fatalf("the line after config_path is not the warning:\n%s", res.Stdout)
	}
	if strings.Count(res.Stdout, want) != 1 {
		t.Fatalf("the warning is not shown once:\n%s", res.Stdout)
	}
	if strings.Contains(res.Stdout+kit.Log(), "secret-value") {
		t.Fatal("a config value is shown")
	}
	if got := strings.Count(kit.Log(), "module config problem"); got != 1 {
		t.Fatalf("the log has the warning %d times, want 1:\n%s", got, kit.Log())
	}
	if _, err := kit.API().Status(t.Context()); err != nil {
		t.Fatalf("the daemon does not answer: %v", err)
	}
}
