package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

// RunInfo is the content of run.json: who holds the run lock.
//
// @created-by T017
// @spec FR-004
type RunInfo struct {
	PID       int       `json:"pid"`
	StartedAt time.Time `json:"started_at"`
	Version   string    `json:"version"`
	Exe       string    `json:"exe"`
	DataDir   string    `json:"data_dir"`
	// APIAddr is the address the local API listens on, set after it listens.
	//
	// @created-by T016
	// @spec FR-001
	APIAddr string `json:"api_addr,omitempty"`
	// APIState is "failed" when the API could not start. It is empty otherwise,
	// so `status` (another process) can show the failure. The contract does not
	// say where a failed state is kept; run.json is the existing channel.
	//
	// @created-by T016
	// @spec FR-008
	APIState string `json:"api_state,omitempty"`
	// APIReason is the failure code: port_in_use, listen_error or token_error.
	//
	// @created-by T016
	// @spec FR-008
	APIReason string `json:"api_reason,omitempty"`
}

// WriteRunInfo writes ri to path by atomic replace: it writes a temp file in the
// same folder, then renames it over path. StartedAt is stored as RFC 3339 UTC.
//
// @created-by T017
// @modified-by T019
// @spec FR-004
func WriteRunInfo(path string, ri RunInfo) (err error) {
	ri.StartedAt = ri.StartedAt.UTC()
	data, err := json.MarshalIndent(ri, "", "  ")
	if err != nil {
		return fmt.Errorf("encode run info: %w", err)
	}
	data = append(data, '\n')

	tmp, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*.tmp")
	if err != nil {
		return fmt.Errorf("create temp run info: %w", err)
	}
	tmpName := tmp.Name()
	defer func() {
		if err != nil {
			_ = os.Remove(tmpName)
		}
	}()

	if _, err = tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write temp run info: %w", err)
	}
	if err = tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("flush temp run info: %w", err)
	}
	if err = tmp.Close(); err != nil {
		return fmt.Errorf("close temp run info: %w", err)
	}
	if err = os.Rename(tmpName, path); err != nil {
		return fmt.Errorf("replace run info: %w", err)
	}
	return nil
}

// ReadRunInfo reads the run.json file at path. A missing file gives an error
// that wraps fs.ErrNotExist.
//
// @created-by T017
// @modified-by T019
// @spec FR-004
func ReadRunInfo(path string) (RunInfo, error) {
	data, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		return RunInfo{}, fmt.Errorf("read run info: %w", err)
	}
	var ri RunInfo
	if err := json.Unmarshal(data, &ri); err != nil {
		return RunInfo{}, fmt.Errorf("parse run info %s: %w", path, err)
	}
	ri.StartedAt = ri.StartedAt.UTC()
	return ri, nil
}

// RemoveRunInfo removes the run.json file at path. A missing file is not an error.
//
// @created-by T017
// @modified-by T019
// @spec FR-004
func RemoveRunInfo(path string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("remove run info: %w", err)
	}
	return nil
}
