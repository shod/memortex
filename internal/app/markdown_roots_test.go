package app

import (
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/shod/memortex/internal/store"
)

// TestUpsertMarkdownFoldersKeepsLongFolderName checks that the production start path stores one
// scope_folders row for each markdown source, and that a long plain folder name (the default
// redactor masks it with high_entropy) is stored as the raw path.
//
// @created-by phase-6-review
// @spec FR-026
func TestUpsertMarkdownFoldersKeepsLongFolderName(t *testing.T) {
	env := newMdLifeEnv(t)
	long, short := mdControlLongDir(t), mdLifeRoot(t)
	cfg := mdLifeConfig(t, map[string]string{"long": long, "short": short})
	rows := env.start(t, cfg)

	folders, err := env.st.ListScopeFolders(t.Context())
	if err != nil {
		t.Fatalf("ListScopeFolders: %v", err)
	}
	if len(folders) != 2 {
		t.Fatalf("scope folders = %d, want one for each markdown source (2)", len(folders))
	}
	got := map[int64]string{}
	for _, f := range folders {
		got[f.SourceID] = f.RootPath
	}
	if got[rows["long"].ID] != long {
		t.Errorf("stored root of the long folder = %q, want the raw path %q", got[rows["long"].ID], long)
	}
	if got[rows["short"].ID] != short {
		t.Errorf("stored root of the short folder = %q, want the raw path %q", got[rows["short"].ID], short)
	}
}

// TestScopeFolderMaskedRootIsPersonal checks the fail-closed reason: a folder whose path holds a
// real secret is stored masked, cannot be compared and is personal with the reason "root masked",
// also when the allowlist maps that same raw path.
//
// @created-by phase-6-review
// @spec FR-026
func TestScopeFolderMaskedRootIsPersonal(t *testing.T) {
	env := newMdLifeEnv(t)
	secretDir := filepath.Join(t.TempDir(), "AKIAIOSFODNN7EXAMPLE", "notes")
	if err := os.MkdirAll(secretDir, 0o750); err != nil {
		t.Fatal(err)
	}
	cfg := mdLifeConfig(t, map[string]string{"secret": secretDir})
	env.start(t, cfg)

	runner := newScopeRunner(newFakeExportClock(), env.st, writeFolderBundle(t),
		map[string]string{folderTeamName: secretDir}, discardLog())
	runner.recompute(t.Context())

	folders, err := env.st.ListScopeFolders(t.Context())
	if err != nil || len(folders) != 1 {
		t.Fatalf("ListScopeFolders = %v, %v; want one row", folders, err)
	}
	f := folders[0]
	if !strings.Contains(f.RootPath, redactedMark) {
		t.Fatalf("stored root %q holds no mask; the test needs a masked secret", f.RootPath)
	}
	if f.Scope != scopePersonal || f.Reason != scopeReasonRootMasked {
		t.Errorf("folder scope/reason = %q/%q, want personal/%q", f.Scope, f.Reason, scopeReasonRootMasked)
	}
}

// TestWakingStoreWakesOnNewRepoFactOnly checks that two files of one repository wake the scope
// runner once (the first file inserts the repository row), and that a second write of a known
// repository, or a file without a repository, does not wake it.
//
// @created-by phase-6-review
// @spec FR-026
func TestWakingStoreWakesOnNewRepoFactOnly(t *testing.T) {
	env := newMdLifeEnv(t)
	cfg := mdLifeConfig(t, map[string]string{"notes": mdLifeRoot(t)})
	row := env.start(t, cfg)["notes"]

	var wakes atomic.Int32
	w := wakingStore{Store: env.st, wake: func() { wakes.Add(1) }}
	apply := func(path, repoRoot string) {
		t.Helper()
		u := store.DocUpdate{
			SourceID: row.ID, Path: path, Title: path, OccurredAt: env.clk.Now(),
			File: store.SourceFile{
				SourceID: row.ID, Path: path, SizeBytes: 10, State: "active",
				FileHash: "sha256:" + strings.Repeat(path[:1]+"1", 32),
			},
			RepoRoot: repoRoot, Origin: "github.com/acme/kb",
			Parts: []store.DocPart{{Text: "File: " + path + "\n\nbody of " + path, Heading: "H", Part: 1, Parts: 1}},
		}
		if _, err := w.ApplyDocUpdate(t.Context(), u); err != nil {
			t.Fatalf("ApplyDocUpdate %s: %v", path, err)
		}
	}

	apply("a.md", "/work/kb")
	apply("b.md", "/work/kb")
	if got := wakes.Load(); got != 1 {
		t.Errorf("wakes after two files of one repository = %d, want 1", got)
	}
	// A second sync of the same files finds the repository known.
	apply("a.md", "/work/kb")
	apply("b.md", "/work/kb")
	apply("c.md", "")
	if got := wakes.Load(); got != 1 {
		t.Errorf("wakes after a second sync and a file without a repository = %d, want 1", got)
	}
	apply("d.md", "/work/other")
	if got := wakes.Load(); got != 2 {
		t.Errorf("wakes after a second repository = %d, want 2", got)
	}
}
