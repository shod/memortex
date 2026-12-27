package panel

import (
	"strings"
	"testing"

	"github.com/shod/memortex/internal/panel/web"
)

// TestLiveJSAddsProjectOptionAsText checks the embedded live.js: a project of
// a new card enters the filter as an option with textContent, never as HTML.
//
// @created-by T017
// @spec FR-007
func TestLiveJSAddsProjectOptionAsText(t *testing.T) {
	js, err := web.Files.ReadFile("static/live.js")
	if err != nil {
		t.Fatal(err)
	}
	src := string(js)
	mustContain(t, src,
		"select[name=project]",
		"option.value = project",
		"option.textContent = project",
		"createElement('option')",
	)
	if strings.Contains(src, "innerHTML") {
		t.Error("live.js contains innerHTML")
	}
}
