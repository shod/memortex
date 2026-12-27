package obsidian

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

// ManifestFile is the name of the manifest file in the export folder.
//
// @created-by T012
// @spec FR-012
const ManifestFile = ".memortex-export.json"

// ManifestVersion is the manifest format version this package reads and writes.
//
// @created-by T012
const ManifestVersion = 1

// Manifest entry states (research R4).
//
// @created-by T012
const (
	StatePending = "pending"
	StateDone    = "done"
)

// ManifestEntry is the manifest record of one exported note.
//
// @created-by T012
// @spec FR-012
type ManifestEntry struct {
	Kind  string `json:"kind"`
	Key   string `json:"key"`
	Hash  string `json:"hash"`
	State string `json:"state"`
}

// Manifest lists every file the export owns. Only these files may be removed.
//
// @created-by T012
// @spec FR-012
type Manifest struct {
	Version int                      `json:"version"`
	Notes   map[string]ManifestEntry `json:"notes"`
}

// LoadManifest reads the manifest from the export folder dir. A missing file,
// a file that does not parse, or another version gives an empty manifest, so
// the next run writes every note (FR-019). It never returns an error and
// never logs.
//
// @created-by T013
// @spec FR-012
// @spec FR-019
func LoadManifest(dir string) Manifest {
	raw, err := os.ReadFile(filepath.Clean(filepath.Join(dir, ManifestFile)))
	if err != nil {
		return newManifest()
	}
	var m Manifest
	if err := json.Unmarshal(raw, &m); err != nil || m.Version != ManifestVersion {
		return newManifest()
	}
	if m.Notes == nil {
		m.Notes = map[string]ManifestEntry{}
	}
	return m
}

// SaveManifest writes the manifest into the export folder dir. It writes a
// temp file, syncs it and renames it over the old manifest (research R6).
//
// @created-by T013
// @modified-by T025
// @spec FR-012
func SaveManifest(dir string, m Manifest) error {
	m.Version = ManifestVersion
	if m.Notes == nil {
		m.Notes = map[string]ManifestEntry{}
	}
	raw, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return fmt.Errorf("obsidian: encode manifest: %w", err)
	}
	raw = append(raw, '\n')
	target := filepath.Join(dir, ManifestFile)
	// An unchanged manifest is not rewritten, so its change time stays.
	if old, err := os.ReadFile(filepath.Clean(target)); err == nil && bytes.Equal(old, raw) {
		return nil
	}
	if err := writeAtomic(target, raw, os.Rename); err != nil {
		return fmt.Errorf("obsidian: save manifest: %w", err)
	}
	return nil
}

// newManifest returns an empty manifest of the current version.
//
// @created-by T013
func newManifest() Manifest {
	return Manifest{Version: ManifestVersion, Notes: map[string]ManifestEntry{}}
}
