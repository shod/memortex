package brainsync

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/shod/memortex/internal/store/storetest"
)

// TestRunSkipsUnavailableSyncFolder checks that a missing or unreadable sync
// folder ends the run as skipped with one folder_unavailable warning and no
// error, and that the run writes nothing (it does not create the folder).
//
// @created-by T051
// @spec FR-022
func TestRunSkipsUnavailableSyncFolder(t *testing.T) {
	base := t.TempDir()
	notADir := filepath.Join(base, "file")
	if err := os.WriteFile(notADir, []byte("x"), 0o600); err != nil {
		t.Fatalf("write file: %v", err)
	}
	cases := map[string]string{
		"missing":      filepath.Join(base, "missing"),
		"not a folder": notADir,
	}
	for name, syncDir := range cases {
		t.Run(name, func(t *testing.T) {
			inst := Instance{ID: instanceAID, Name: "alpha"}
			s := storetest.NewWithInstance(t, inst.ID)
			seedInstanceA(t, s)

			rep, err := Run(t.Context(), exchangeDeps(s, inst, syncDir))
			if err != nil {
				t.Fatalf("Run error = %v, want nil: an unavailable folder is not a failure", err)
			}
			if !rep.Skipped {
				t.Errorf("Report.Skipped = false, want true")
			}
			if len(rep.Warnings) != 1 {
				t.Fatalf("warnings = %+v, want one folder_unavailable warning", rep.Warnings)
			}
			w := rep.Warnings[0]
			if w.Kind != WarnFolderUnavailable || w.Folder != "" || w.RelPath != "" || w.Message == "" {
				t.Errorf("warning = %+v, want kind folder_unavailable, folder and path empty, a message", w)
			}
			if rep.Export.Notes.Written != 0 || rep.Import.Created != 0 {
				t.Errorf("report = %+v, want no export and no import", rep)
			}
			if name == "missing" {
				if _, statErr := os.Stat(syncDir); !os.IsNotExist(statErr) {
					t.Errorf("sync folder was created (stat error = %v), want it left missing", statErr)
				}
			}
		})
	}
}

// TestRunWorksWhenSyncFolderReturns checks that the next run, with the folder
// present, exports and is not skipped.
//
// @created-by T051
// @spec FR-022
func TestRunWorksWhenSyncFolderReturns(t *testing.T) {
	syncDir := filepath.Join(t.TempDir(), "sync")
	inst := Instance{ID: instanceAID, Name: "alpha"}
	s := storetest.NewWithInstance(t, inst.ID)
	seedInstanceA(t, s)

	if rep, err := Run(t.Context(), exchangeDeps(s, inst, syncDir)); err != nil || !rep.Skipped {
		t.Fatalf("first run = skipped %v, err %v; want skipped, no error", rep.Skipped, err)
	}
	if err := os.MkdirAll(syncDir, 0o750); err != nil {
		t.Fatalf("create sync folder: %v", err)
	}
	rep, err := Run(t.Context(), exchangeDeps(s, inst, syncDir))
	if err != nil {
		t.Fatalf("second run: %v", err)
	}
	// Written counts the card notes and the project notes (three projects).
	const projectNotes = 3
	if rep.Skipped || len(rep.Warnings) != 0 || rep.Export.Notes.Written != exchangeCardCount+projectNotes {
		t.Errorf("second run = %+v, want not skipped, no warnings, %d notes written", rep, exchangeCardCount+projectNotes)
	}
}
