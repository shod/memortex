package brainsync

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// @created-by T005
func TestLoadOrCreateInstanceCreatesFile(t *testing.T) {
	dir := t.TempDir()
	inst, err := LoadOrCreateInstance(dir, "home-pc")
	if err != nil {
		t.Fatalf("LoadOrCreateInstance: %v", err)
	}
	if !ValidULID(inst.ID) {
		t.Fatalf("id %q is not a valid ULID", inst.ID)
	}
	if inst.Name != "home-pc" {
		t.Fatalf("Name = %q, want home-pc", inst.Name)
	}
	if _, err := time.Parse(time.RFC3339, inst.CreatedAt); err != nil {
		t.Fatalf("CreatedAt %q is not RFC 3339: %v", inst.CreatedAt, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "instance.json")); err != nil {
		t.Fatalf("instance.json was not created: %v", err)
	}
}

// @created-by T005
func TestLoadOrCreateInstanceLeavesNoTempFile(t *testing.T) {
	dir := t.TempDir()
	if _, err := LoadOrCreateInstance(dir, "x"); err != nil {
		t.Fatalf("LoadOrCreateInstance: %v", err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "instance.json" {
		var names []string
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Fatalf("data dir entries = %v, want only instance.json (temp file must be renamed)", names)
	}
}

// @created-by T005
func TestLoadOrCreateInstanceKeepsID(t *testing.T) {
	dir := t.TempDir()
	first, err := LoadOrCreateInstance(dir, "one")
	if err != nil {
		t.Fatalf("first call: %v", err)
	}
	second, err := LoadOrCreateInstance(dir, "two")
	if err != nil {
		t.Fatalf("second call: %v", err)
	}
	if first.ID == "" || second.ID != first.ID {
		t.Fatalf("ids differ: %q then %q", first.ID, second.ID)
	}
	if second.CreatedAt != first.CreatedAt {
		t.Fatalf("CreatedAt changed: %q then %q", first.CreatedAt, second.CreatedAt)
	}
	if second.Name != "two" {
		t.Fatalf("Name = %q, want the name given on the second call (two)", second.Name)
	}
}

// @created-by T005
func TestLoadOrCreateInstanceBadFileIsError(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "instance.json")
	const bad = "{not json"
	if err := os.WriteFile(path, []byte(bad), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadOrCreateInstance(dir, "x"); err == nil {
		t.Fatal("want an error for a file that does not parse, got nil")
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != bad {
		t.Fatalf("file was changed: %q", got)
	}
}

// @created-by T005
func TestFolderName(t *testing.T) {
	const id = "01JCX4ZK8Q2M7N3P5R6S8T9V0W"
	tests := []struct {
		name string
		want string
	}{
		{"home-pc", "home-pc--" + id},
		{"Home PC", "Home PC--" + id},
		{`a/b:c*d`, "a b c d--" + id},
		{"", "untitled--" + id},
		{"CON", "_CON--" + id},
	}
	for _, tc := range tests {
		got := FolderName(Instance{ID: id, Name: tc.name})
		if got != tc.want {
			t.Errorf("FolderName(%q) = %q, want %q", tc.name, got, tc.want)
		}
	}
}

// @created-by T005
func TestParseFolderName(t *testing.T) {
	const id = "01JCX4ZK8Q2M7N3P5R6S8T9V0W"
	tests := []struct {
		dir    string
		wantID string
		wantOK bool
	}{
		{"home-pc--" + id, id, true},
		{"a--b--" + id, id, true},
		{"home-pc", "", false},
		{"home-pc--", "", false},
		{"home-pc--NOTAULID", "", false},
		{"--" + id, id, true},
		{id, "", false},
	}
	for _, tc := range tests {
		gotID, gotOK := ParseFolderName(tc.dir)
		if gotID != tc.wantID || gotOK != tc.wantOK {
			t.Errorf("ParseFolderName(%q) = (%q, %v), want (%q, %v)", tc.dir, gotID, gotOK, tc.wantID, tc.wantOK)
		}
	}
}

// @created-by T005
func TestFolderNameRoundTrip(t *testing.T) {
	inst := Instance{ID: NewULID(time.Now()), Name: "work laptop"}
	id, ok := ParseFolderName(FolderName(inst))
	if !ok || id != inst.ID {
		t.Fatalf("round trip = (%q, %v), want (%q, true)", id, ok, inst.ID)
	}
}
