package panel

import (
	"bytes"
	"context"
	"io/fs"
	"net/http"
	"os/exec"
	"regexp"
	"strings"
	"testing"

	"github.com/shod/memortex/internal/panel/web"
)

// Architecture tests of the panel (FR-002, FR-081, FR-084): memortex-panel has
// no database, no model client and no UI toolkit in its build, and the web
// files load nothing from the network.
//
// @created-by T038
// @spec FR-002, FR-081, FR-084

const ownModule = "github.com/shod/memortex"

// forbiddenPackages are packages of this module that memortex-panel must never
// link, directly or through another package.
var forbiddenPackages = []string{
	"modernc.org/sqlite",
	ownModule + "/internal/store",
	ownModule + "/internal/app",
	ownModule + "/pkg/redact",
	ownModule + "/internal/tui",
	ownModule + "/internal/tray",
}

// allowedModules is the third-party part of the build of memortex-panel. It is
// hard-coded from go.mod as it stood before this feature (the 008-tray-app
// state, where go.mod already held every module below): the panel needs only
// the TOML reader of internal/config and golang.org/x/sys for internal/platform.
// The list is narrower than go.mod on purpose: the other modules of go.mod
// (sqlite, the model SDK, the MCP SDK, the TUI libraries, systray, fsnotify)
// have no place in the panel. A new module is a decision for a human: add it
// here with a reason. The test does not call git, so it works in a source
// archive and in CI without history.
var allowedModules = []string{
	"github.com/pelletier/go-toml/v2",
	"golang.org/x/sys",
}

// goListDeps returns the import paths in the build of ./cmd/memortex-panel, or
// skips the test when go is not on PATH.
func goListDeps(t *testing.T) []string {
	t.Helper()
	goBin, err := exec.LookPath("go")
	if err != nil {
		t.Skip("go is not on PATH")
	}
	cmd := exec.CommandContext(context.Background(), goBin, "list", "-deps", "-f", "{{.ImportPath}}", "./cmd/memortex-panel")
	cmd.Dir = "../.." // the module root: this package is internal/panel
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("go list -deps ./cmd/memortex-panel: %v\n%s", err, stderr.String())
	}
	return strings.Fields(string(out))
}

// underModule tells that pkg is mod or a package inside mod.
func underModule(pkg, mod string) bool {
	return pkg == mod || strings.HasPrefix(pkg, mod+"/")
}

func TestBrainPanelBuildHasNoForbiddenDependency(t *testing.T) {
	deps := goListDeps(t)
	if len(deps) < 10 {
		t.Fatalf("go list returned %d packages; the list is not trusted", len(deps))
	}
	var sawPanel bool
	for _, pkg := range deps {
		if pkg == ownModule+"/internal/panel" {
			sawPanel = true
		}
		for _, bad := range forbiddenPackages {
			if underModule(pkg, bad) {
				t.Errorf("memortex-panel links %s (forbidden: %s)", pkg, bad)
			}
		}
		// Third-party packages have a dot in the first path element. The
		// standard library has none; its own vendor/ copies are part of it.
		first, _, _ := strings.Cut(pkg, "/")
		if !strings.Contains(first, ".") || underModule(pkg, ownModule) {
			continue
		}
		allowed := false
		for _, mod := range allowedModules {
			if underModule(pkg, mod) {
				allowed = true
				break
			}
		}
		if !allowed {
			t.Errorf("memortex-panel links %s, a module that is not in the allowed set", pkg)
		}
	}
	if !sawPanel {
		t.Error("go list did not report internal/panel; the check looked at the wrong build")
	}
}

// urlRe finds an absolute http or https address, a protocol-relative address
// in an src, href, action or hx-* attribute, and a protocol-relative address in
// a CSS url() or @import.
var urlRe = regexp.MustCompile(`https?://[^\s"'<>)]*` +
	`|(?:src|href|action|hx-[a-z]+)\s*=\s*["']//[^\s"'<>]*` +
	`|url\(\s*["']?//[^\s"'<>)]*` +
	`|@import\s+["']//[^\s"'<>]*`)

// ownOrigins are the origins the panel itself may name in an example.
var ownOrigins = []string{"http://127.0.0.1", "http://localhost"}

// embeddedURLNotes lists the embedded files that may hold an address, each
// with the reason. An entry names one file, never a folder or a type.
var embeddedURLNotes = map[string]string{
	// The note about the vendored htmx names the npm tarball it came from.
	// It is documentation. It is embedded because embed takes the whole
	// static folder, but it is never served: TestVendorNoteIsNotServed pins it.
	"static/VENDOR.md": "documentation of the vendored htmx; embedded, not served",
	// The SIL OFL 1.1 text of the vendored IBM Plex fonts, kept verbatim. It
	// names the license address. It is embedded with the static folder but
	// never served: TestStaticFonts pins that the handler answers 404 for it.
	"static/fonts/OFL.txt": "license text of the vendored IBM Plex fonts; embedded, not served",
}

// isOwnOrigin reports whether the address m names one of ownOrigins. The
// origin must end at a port, a path, a quote or the end of the address, so
// http://localhost.evil.example is not own.
func isOwnOrigin(m string) bool {
	for _, o := range ownOrigins {
		rest, ok := strings.CutPrefix(m, o)
		if !ok {
			continue
		}
		if rest == "" || strings.ContainsRune(":/\"'", rune(rest[0])) {
			return true
		}
	}
	return false
}

// TestOwnOriginAndURLPatterns pins the own-origin match and the address forms
// that urlRe must find (FR-084).
func TestOwnOriginAndURLPatterns(t *testing.T) {
	own := map[string]bool{
		"http://127.0.0.1":              true,
		"http://127.0.0.1:47822/x":      true,
		"http://localhost/":             true,
		"http://localhost":              true,
		"http://localhost.evil.example": false,
		"http://localhostx:80":          false,
		"http://127.0.0.10":             false,
		"https://localhost":             false,
	}
	for m, want := range own {
		if got := isOwnOrigin(m); got != want {
			t.Errorf("isOwnOrigin(%q) = %v, want %v", m, got, want)
		}
	}
	found := []string{
		`<script src="//cdn.example/x.js">`,
		`<form action="//evil.example/post">`,
		`<a hx-get='//evil.example/part'>`,
		`body { background: url(//cdn.example/bg.png) }`,
		`body { background: url( "//cdn.example/bg.png") }`,
		`@import "//cdn.example/font.css";`,
		`@import url(//cdn.example/font.css);`,
		`<link href="https://cdn.example/x.css">`,
	}
	for _, text := range found {
		if !urlRe.MatchString(text) {
			t.Errorf("urlRe misses the address in %q", text)
		}
	}
	for _, text := range []string{`<a href="/search">`, `url(/static/x.png)`, `@import "/static/a.css";`} {
		if urlRe.MatchString(text) {
			t.Errorf("urlRe matches the local path in %q", text)
		}
	}
}

func TestWebFilesLoadNothingFromTheNetwork(t *testing.T) {
	files := 0
	err := fs.WalkDir(web.Files, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		files++
		data, err := fs.ReadFile(web.Files, path)
		if err != nil {
			return err
		}
		_, noted := embeddedURLNotes[path]
		for _, m := range urlRe.FindAllString(string(data), -1) {
			if isOwnOrigin(m) || noted {
				continue
			}
			t.Errorf("%s holds the address %q (no CDN, no external file; FR-084)", path, m)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if files < 5 {
		t.Errorf("walked %d embedded files; the embed looks empty", files)
	}
	for path := range embeddedURLNotes {
		if _, err := fs.Stat(web.Files, path); err != nil {
			t.Errorf("embeddedURLNotes names %s, which is not embedded: %v", path, err)
		}
	}
}

// TestVendorNoteIsNotServed pins the reason of the VENDOR.md exception: the
// file is embedded but the static handler answers 404 for it.
func TestVendorNoteIsNotServed(t *testing.T) {
	srv, client := newTestPanel(t, newFakeBackend())
	login(t, srv, client)
	status, body := getBody(t, srv, client, "/static/VENDOR.md")
	if status != http.StatusNotFound {
		t.Errorf("GET /static/VENDOR.md: status %d, want 404", status)
	}
	if strings.Contains(body, "registry.npmjs.org") {
		t.Error("the vendor note is served")
	}
}
