package bundle

import "testing"

// @created-by T016
// @spec FR-008
func TestGlobMatch(t *testing.T) {
	tests := []struct {
		name string
		glob string
		path string
		want bool
	}{
		// `*` stays inside one segment.
		{"star matches a file name", "notes/*.md", "notes/a.md", true},
		{"star does not cross a slash", "notes/*.md", "notes/x/a.md", false},
		{"star matches an empty run", "notes/*.md", "notes/.md", true},
		{"star in the middle of a name", "notes/a*z.md", "notes/abcz.md", true},
		{"star needs the literal suffix", "notes/*.md", "notes/a.txt", false},
		{"lone star is one segment", "*", "a.md", true},
		{"lone star does not cross a slash", "*", "a/b.md", false},
		{"star segment needs a segment", "a/*/c.md", "a/c.md", false},
		{"star segment matches one folder", "a/*/c.md", "a/b/c.md", true},

		// `?` matches one character but not `/`.
		{"question matches one char", "notes/?.md", "notes/a.md", true},
		{"question does not match two chars", "notes/?.md", "notes/ab.md", false},
		{"question does not match zero chars", "notes/?.md", "notes/.md", false},
		{"question does not match a slash", "notes?a.md", "notes/a.md", false},
		{"question matches one unicode char", "notes/?.md", "notes/é.md", true},

		// `**` matches zero or more segments.
		{"double star in the middle, zero segments", "notes/**/*.md", "notes/a.md", true},
		{"double star in the middle, many segments", "notes/**/*.md", "notes/x/y/a.md", true},
		{"double star in the middle, wrong suffix", "notes/**/*.md", "notes/x/y/a.txt", false},
		{"double star in the middle, wrong prefix", "notes/**/*.md", "other/x/a.md", false},
		{"double star at the start, zero segments", "**/x.md", "x.md", true},
		{"double star at the start, many segments", "**/x.md", "a/b/x.md", true},
		{"double star at the start, wrong name", "**/x.md", "a/b/y.md", false},
		{"double star at the start does not match a longer name", "**/x.md", "a/b/ax.md", false},
		{"double star at the end", "a/**", "a/b/c", true},
		{"double star at the end, one segment", "a/**", "a/b", true},
		{"double star at the end, wrong prefix", "a/**", "b/a/c", false},
		{"double star alone matches a path", "**", "a/b/c.md", true},
		{"double star alone matches a file", "**", "a.md", true},
		{"two double stars", "a/**/b/**/c.md", "a/x/b/y/z/c.md", true},
		{"two double stars, zero segments", "a/**/b/**/c.md", "a/b/c.md", true},
		{"two double stars, missing middle", "a/**/b/**/c.md", "a/x/y/c.md", false},

		// The match ignores case.
		{"glob in upper case", "NOTES/*.MD", "notes/a.md", true},
		{"path in upper case", "notes/*.md", "Notes/A.MD", true},
		{"unicode case folding", "заметки/*.md", "ЗАМЕТКИ/Файл.md", true},

		// Literal globs.
		{"literal match", "a/b.md", "a/b.md", true},
		{"literal mismatch", "a/b.md", "a/c.md", false},
		{"literal is not a prefix match", "a/b", "a/b/c.md", false},
		{"literal is not a suffix match", "b.md", "a/b.md", false},

		// Edge cases of the path.
		{"empty path never matches", "**", "", false},
		{"empty path never matches a star", "*", "", false},
		{"trailing slash in the path", "notes/*.md", "notes/a.md/", false},
		{"unicode segments", "заметки/**/*.md", "заметки/2026/запись.md", true},
		{"unicode segment mismatch", "заметки/*.md", "записи/a.md", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Match(tt.glob, tt.path); got != tt.want {
				t.Errorf("Match(%q, %q) = %v, want %v", tt.glob, tt.path, got, tt.want)
			}
		})
	}
}

// @created-by T016
// @spec FR-008
func TestValidGlob(t *testing.T) {
	tests := []struct {
		name    string
		glob    string
		wantErr bool
	}{
		{"plain glob", "notes/**/*.md", false},
		{"single star", "*.md", false},
		{"question mark", "notes/?.md", false},
		{"double star only", "**", false},
		{"unicode glob", "заметки/*.md", false},
		{"dots inside a name", "notes/a..b.md", false},
		{"leading slash", "/notes/*.md", true},
		{"dot dot segment at the start", "../notes/*.md", true},
		{"dot dot segment in the middle", "notes/../secret/*.md", true},
		{"dot dot segment at the end", "notes/..", true},
		{"backslash separator", `notes\*.md`, true},
		{"backslash alone", `\`, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := ValidGlob(tt.glob)
			if (err != nil) != tt.wantErr {
				t.Errorf("ValidGlob(%q) error = %v, wantErr %v", tt.glob, err, tt.wantErr)
			}
		})
	}
}
