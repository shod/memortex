package brainsync

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/shod/memortex/internal/export/obsidian"
)

// instanceFileName is the identity file inside the data directory.
const instanceFileName = "instance.json"

// folderSeparator joins the sanitized name and the instance id in a folder name.
const folderSeparator = "--"

// Instance is the identity of this memortex installation. The id is stored in
// <data_dir>/instance.json; the name comes from the configuration.
//
// @created-by T005
// @modified-by T006
type Instance struct {
	// ID is a 26-character ULID, created once and never changed.
	ID string `json:"id"`
	// Name is the human name of the instance (not stored in the file).
	Name string `json:"-"`
	// CreatedAt is the creation time in RFC 3339 UTC.
	CreatedAt string `json:"created_at"`
}

// LoadInstance reads <dataDir>/instance.json and never creates it. It returns
// an error that matches fs.ErrNotExist when the file is missing, so a
// read-only caller can go on without an identity. The given name is returned.
//
// @created-by phase-4-review
// @spec FR-017
func LoadInstance(dataDir, name string) (Instance, error) {
	path := filepath.Join(dataDir, instanceFileName)
	data, err := os.ReadFile(path) //nolint:gosec // the path is the fixed instance file under the daemon data dir
	if err != nil {
		return Instance{}, fmt.Errorf("read %s: %w", path, err)
	}
	var inst Instance
	if err := json.Unmarshal(data, &inst); err != nil {
		return Instance{}, fmt.Errorf("parse %s: %w", path, err)
	}
	if !ValidULID(inst.ID) {
		return Instance{}, fmt.Errorf("parse %s: invalid instance id %q", path, inst.ID)
	}
	inst.Name = name
	return inst, nil
}

// LoadOrCreateInstance reads <dataDir>/instance.json, or creates it with a new
// ULID when it is missing. A file that does not parse is an error; a new id is
// never made silently. The name is never stored; the given name is returned.
//
// @created-by T005
// @modified-by T006
func LoadOrCreateInstance(dataDir, name string) (Instance, error) {
	path := filepath.Join(dataDir, instanceFileName)
	data, err := os.ReadFile(path) //nolint:gosec // the path is the fixed instance file under the daemon data dir
	switch {
	case err == nil:
		var inst Instance
		if err := json.Unmarshal(data, &inst); err != nil {
			return Instance{}, fmt.Errorf("parse %s: %w", path, err)
		}
		if !ValidULID(inst.ID) {
			return Instance{}, fmt.Errorf("parse %s: invalid instance id %q", path, inst.ID)
		}
		inst.Name = name
		return inst, nil
	case errors.Is(err, fs.ErrNotExist):
		now := time.Now().UTC()
		inst := Instance{
			ID:        NewULID(now),
			Name:      name,
			CreatedAt: now.Format(time.RFC3339),
		}
		if err := writeInstanceFile(dataDir, inst); err != nil {
			return Instance{}, err
		}
		return inst, nil
	default:
		return Instance{}, fmt.Errorf("read %s: %w", path, err)
	}
}

// writeInstanceFile writes instance.json atomically: a temp file in the same
// directory, synced, then renamed.
//
// @created-by T006
// @modified-by T030
func writeInstanceFile(dataDir string, inst Instance) error {
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return fmt.Errorf("create data dir: %w", err)
	}
	data, err := json.MarshalIndent(inst, "", "  ")
	if err != nil {
		return fmt.Errorf("encode instance: %w", err)
	}
	data = append(data, '\n')

	return writeFileAtomic(dataDir, instanceFileName, ".instance-*.tmp", data)
}

// FolderName returns the instance folder name: "<sanitized name>--<id>".
//
// @created-by T005
// @modified-by T006
func FolderName(inst Instance) string {
	return obsidian.FolderName(inst.Name) + folderSeparator + inst.ID
}

// ParseFolderName returns the instance id from a folder name that ends with
// "--<id>" where the id is a valid ULID.
//
// @created-by T005
// @modified-by T006
func ParseFolderName(dir string) (id string, ok bool) {
	i := strings.LastIndex(dir, folderSeparator)
	if i < 0 {
		return "", false
	}
	id = dir[i+len(folderSeparator):]
	if !ValidULID(id) {
		return "", false
	}
	return id, true
}
