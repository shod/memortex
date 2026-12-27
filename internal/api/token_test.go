package api

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
)

// tokenPattern matches 32 random bytes as base64url without padding.
var tokenPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)

// tokenFromParts builds a sample token at run time, never as one literal,
// so the secret scanner stays quiet.
func tokenFromParts(t *testing.T) string {
	t.Helper()
	raw := make([]byte, 32)
	for i := range raw {
		raw[i] = byte(i*7 + 3)
	}
	return base64.RawURLEncoding.EncodeToString(raw)
}

// readTokenFile returns the file content as text.
func readTokenFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read token file: %v", err)
	}
	return string(data)
}

// assertNewToken checks the token format and that the file holds it on one line.
func assertNewToken(t *testing.T, path, token string) {
	t.Helper()
	if !tokenPattern.MatchString(token) {
		t.Fatalf("token %d chars, want 43 base64url chars", len(token))
	}
	content := readTokenFile(t, path)
	if strings.TrimRight(content, "\r\n") != token {
		t.Fatalf("file content does not hold the returned token")
	}
	if strings.Contains(strings.TrimRight(content, "\r\n"), "\n") {
		t.Fatalf("token file has more than one line")
	}
}

// @created-by T007
// @spec FR-003
func TestLoadOrCreateToken_MissingFileCreatesToken(t *testing.T) {
	path := filepath.Join(t.TempDir(), "api.token")

	token, err := LoadOrCreateToken(path)
	if err != nil {
		t.Fatalf("LoadOrCreateToken: %v", err)
	}
	assertNewToken(t, path, token)
}

// @created-by T007
// @spec FR-003
func TestLoadOrCreateToken_EmptyOrBlankFileCreatesToken(t *testing.T) {
	for name, content := range map[string]string{
		"empty":      "",
		"whitespace": " \t\r\n\n",
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "api.token")
			if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}

			token, err := LoadOrCreateToken(path)
			if err != nil {
				t.Fatalf("LoadOrCreateToken: %v", err)
			}
			assertNewToken(t, path, token)
		})
	}
}

// @created-by T007
// @spec FR-003
func TestLoadOrCreateToken_KeepsExistingToken(t *testing.T) {
	existing := tokenFromParts(t)
	for name, content := range map[string]string{
		"no newline":       existing,
		"trailing newline": existing + "\n",
		"crlf":             existing + "\r\n",
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "api.token")
			if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}

			token, err := LoadOrCreateToken(path)
			if err != nil {
				t.Fatalf("LoadOrCreateToken: %v", err)
			}
			if token != existing {
				t.Fatalf("existing token changed or not trimmed")
			}
			if got := readTokenFile(t, path); got != content {
				t.Fatalf("existing file was rewritten")
			}
		})
	}
}

// @created-by T007
// @spec FR-003
func TestLoadOrCreateToken_SecondCallReturnsSameToken(t *testing.T) {
	path := filepath.Join(t.TempDir(), "api.token")

	first, err := LoadOrCreateToken(path)
	if err != nil {
		t.Fatalf("first call: %v", err)
	}
	second, err := LoadOrCreateToken(path)
	if err != nil {
		t.Fatalf("second call: %v", err)
	}
	if first == "" || first != second {
		t.Fatalf("tokens differ between calls")
	}
}

// @created-by T007
// @spec FR-003
func TestLoadOrCreateToken_FileMode0600(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("file modes are not enforced on Windows; the profile ACL applies")
	}
	path := filepath.Join(t.TempDir(), "api.token")

	if _, err := LoadOrCreateToken(path); err != nil {
		t.Fatalf("LoadOrCreateToken: %v", err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("file mode %o, want 600", perm)
	}
}

// @created-by T007
// @spec FR-008
func TestLoadOrCreateToken_UnreadablePathReturnsError(t *testing.T) {
	// A directory cannot be read as a file. Put a secret-like file inside to
	// prove the error text never carries file content.
	dir := filepath.Join(t.TempDir(), "api.token")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	secret := tokenFromParts(t)
	if err := os.WriteFile(filepath.Join(dir, "inner"), []byte(secret), 0o600); err != nil {
		t.Fatal(err)
	}

	token, err := LoadOrCreateToken(dir)
	if err == nil {
		t.Fatalf("want an error for a directory path")
	}
	if token != "" {
		t.Fatalf("token must be empty on error")
	}
	if strings.Contains(err.Error(), secret) {
		t.Fatalf("error text contains file content")
	}
	if err.Error() == "not implemented" {
		t.Fatalf("error must come from the read, not from the stub")
	}
}
