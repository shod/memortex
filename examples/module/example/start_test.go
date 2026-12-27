package example_test

import (
	"strings"
	"testing"

	"github.com/shod/memortex-example-module/example"
	"github.com/shod/memortex/ext"
	"github.com/shod/memortex/ext/exttest"
)

// TestKitStartsDaemonWithModule checks that the kit starts the daemon with the module.
//
// @created-by T018
func TestKitStartsDaemonWithModule(t *testing.T) {
	kit := exttest.Start(t, exttest.Options{Modules: []ext.Module{example.New()}})

	res := kit.CLI("version")
	if res.Code != 0 {
		t.Fatalf("version exit code = %d, stderr: %s", res.Code, res.Stderr)
	}
	if !strings.Contains(res.Stdout, "edition: enterprise (example)") {
		t.Fatalf("version output = %q, want edition: enterprise (example)", res.Stdout)
	}

	if _, err := kit.API().Status(t.Context()); err != nil {
		t.Fatalf("status: %v", err)
	}
}
