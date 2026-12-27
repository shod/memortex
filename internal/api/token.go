package api

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// tokenBytes is the number of random bytes in a new token (43 base64url chars).
const tokenBytes = 32

// LoadOrCreateToken returns the bearer token stored in the file at path. When the
// file is missing or empty after trim, it writes a new token first (see
// contracts/access.md, section Token). A non-empty token is never changed.
//
// The parent folder is created (mode 0700) when it does not exist, so a first
// start works before the config folder exists. Errors never carry the token or
// the file content.
//
// @created-by T007
// @modified-by T012
// @spec FR-003
// @spec FR-008
func LoadOrCreateToken(path string) (string, error) {
	data, err := os.ReadFile(path) //nolint:gosec // the path is the daemon token file under the config folder
	switch {
	case err == nil:
		if token := strings.TrimSpace(string(data)); token != "" {
			return token, nil
		}
	case !errors.Is(err, os.ErrNotExist):
		return "", fmt.Errorf("read token file: %w", err)
	}

	token, err := newToken()
	if err != nil {
		return "", err
	}
	if err := writeTokenFile(path, token); err != nil {
		return "", err
	}
	return token, nil
}

// newToken returns 32 random bytes encoded as base64url without padding.
//
// @created-by T012
// @spec FR-003
func newToken() (string, error) {
	raw := make([]byte, tokenBytes)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("generate token: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(raw), nil
}

// writeTokenFile stores the token with mode 0600. It writes a temp file in the
// same folder and renames it over path, so a reader never sees a partial file.
//
// @created-by T012
// @spec FR-003
// @spec FR-008
func writeTokenFile(path, token string) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create token folder: %w", err)
	}
	tmp, err := os.CreateTemp(dir, ".api.token-*")
	if err != nil {
		return fmt.Errorf("create temp token file: %w", err)
	}
	tmpName := tmp.Name()
	// The rename below removes the temp file on success; this covers the errors.
	cleanup := func() { _ = os.Remove(tmpName) }

	if err := tmp.Chmod(0o600); err != nil && !isUnsupportedChmod(err) {
		_ = tmp.Close()
		cleanup()
		return fmt.Errorf("set token file mode: %w", err)
	}
	if _, err := tmp.WriteString(token + "\n"); err != nil {
		_ = tmp.Close()
		cleanup()
		return fmt.Errorf("write token file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		cleanup()
		return fmt.Errorf("close token file: %w", err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		cleanup()
		return fmt.Errorf("replace token file: %w", err)
	}
	return nil
}

// isUnsupportedChmod reports whether the platform cannot set file modes.
// On Windows the profile ACL applies instead (contracts/access.md).
//
// @created-by T012
func isUnsupportedChmod(err error) bool {
	return errors.Is(err, errors.ErrUnsupported)
}
