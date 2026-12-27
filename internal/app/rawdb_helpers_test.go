package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// rawStoreDSN returns the data source name of a raw test connection to a store file. The busy
// timeout matches the store: a write on the raw connection waits while a daemon job holds the
// write lock, and does not fail at once with SQLITE_BUSY. Use it for every raw connection in
// this package, because many tests run a daemon in the same process.
func rawStoreDSN(path string) string {
	return path + "?_pragma=busy_timeout(5000)"
}

// TestRawConnectionsUseBusyTimeout fails when a test file of this package opens a raw SQLite
// connection without rawStoreDSN. Without the busy timeout, a write on that connection failed
// with SQLITE_BUSY when a daemon job wrote at the same time (TestCaseMoveTeamOnly, 2026-12-09).
func TestRawConnectionsUseBusyTimeout(t *testing.T) {
	files, err := filepath.Glob("*_test.go")
	if err != nil {
		t.Fatalf("list test files: %v", err)
	}
	for _, name := range files {
		if name == "rawdb_helpers_test.go" {
			continue
		}
		data, err := os.ReadFile(name)
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		for i, line := range strings.Split(string(data), "\n") {
			if strings.Contains(line, `sql.Open("sqlite",`) && !strings.Contains(line, "rawStoreDSN(") {
				t.Errorf("%s:%d opens SQLite without rawStoreDSN: %s", name, i+1, strings.TrimSpace(line))
			}
		}
	}
}
