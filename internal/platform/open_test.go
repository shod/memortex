package platform

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// @created-by T026
// @spec FR-024
func TestNearestExistingDir(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "file.txt")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name string
		path string
		want string
	}{
		{"existing folder", root, root},
		{"one level missing", filepath.Join(root, "logs"), root},
		{"several levels missing", filepath.Join(root, "a", "b", "c"), root},
		{"parent is a file", filepath.Join(file, "logs"), root},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := NearestExistingDir(tc.path); got != tc.want {
				t.Fatalf("NearestExistingDir(%q) = %q, want %q", tc.path, got, tc.want)
			}
		})
	}

	t.Run("empty path", func(t *testing.T) {
		if got := NearestExistingDir(""); got != "" {
			t.Fatalf("NearestExistingDir(\"\") = %q, want empty", got)
		}
	})
}

// @created-by T026
// @spec FR-024
func TestOpenFolderCommand(t *testing.T) {
	tests := []struct {
		name string
		goos string
		dir  string
		want []string
	}{
		{"windows", "windows", `C:\Users\me\AppData\Roaming\memortex\logs`, []string{"explorer.exe", `C:\Users\me\AppData\Roaming\memortex\logs`}},
		{"linux", "linux", "/home/me/.local/share/memortex/logs", []string{"xdg-open", "/home/me/.local/share/memortex/logs"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := OpenFolderCommand(tc.goos, tc.dir); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("OpenFolderCommand(%q, %q) = %v, want %v", tc.goos, tc.dir, got, tc.want)
			}
		})
	}
}

// @created-by T018
// @spec FR-004
func TestOpenURLCommand(t *testing.T) {
	const url = "http://127.0.0.1:47822/open?code=abc&next=%2Fsummary"
	tests := []struct {
		name string
		goos string
		url  string
		want []string
	}{
		{"windows", "windows", "http://127.0.0.1:47822/", []string{"rundll32.exe", "url.dll,FileProtocolHandler", "http://127.0.0.1:47822/"}},
		{"linux", "linux", "http://127.0.0.1:47822/", []string{"xdg-open", "http://127.0.0.1:47822/"}},
		{"windows url with ampersand is one argument", "windows", url, []string{"rundll32.exe", "url.dll,FileProtocolHandler", url}},
		{"linux url with ampersand is one argument", "linux", url, []string{"xdg-open", url}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := OpenURLCommand(tc.goos, tc.url); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("OpenURLCommand(%q, %q) = %v, want %v", tc.goos, tc.url, got, tc.want)
			}
		})
	}
}
