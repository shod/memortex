package app_test

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/shod/memortex/ext/exttest"
	"github.com/shod/memortex/pkg/apiproto"
)

// @created-by T070
// @spec SC-002

// ossStatusLines returns the lines of the text status that contain want.
//
// @created-by T070
func ossStatusLines(t *testing.T, k *exttest.Kit, want string) []string {
	t.Helper()
	res := k.CLI("status")
	if res.Code != 0 {
		t.Fatalf("status exit code = %d, stderr %q", res.Code, res.Stderr)
	}
	var lines []string
	for _, line := range strings.Split(res.Stdout, "\n") {
		if strings.Contains(line, want) {
			lines = append(lines, line)
		}
	}
	return lines
}

// TestOSSMissingCommand checks that the open-source build answers the case command as an
// unknown command with exit code 2.
//
// @created-by T070
// @spec SC-002
func TestOSSMissingCommand(t *testing.T) {
	k := exttest.Start(t, exttest.Options{})
	res := k.CLI("case", "status", "1")
	if res.Code != 2 || !strings.Contains(res.Stderr, "unknown command") {
		t.Fatalf("case status 1: code %d, stderr %q; want the unknown command text and code 2", res.Code, res.Stderr)
	}
}

// TestOSSMissingRoute checks that GET /cases with a valid token gives the same 404 body as
// an unknown route.
//
// @created-by T070
// @spec SC-002
func TestOSSMissingRoute(t *testing.T) {
	k := exttest.Start(t, exttest.Options{})
	body := func(path string) string {
		var apiErr *apiproto.APIError
		err := k.API().Do(t.Context(), "GET", path, nil, nil, nil)
		if !errors.As(err, &apiErr) || apiErr.Status != 404 {
			t.Fatalf("GET %s = %v, want a 404 answer", path, err)
		}
		return apiErr.Code + "|" + apiErr.Message
	}
	got, want := body("/cases"), body("/nope")
	if got != want {
		t.Errorf("GET /cases body = %q, GET /nope body = %q; want the same body", got, want)
	}
	if !strings.HasPrefix(got, apiproto.CodeNotFound+"|") {
		t.Errorf("body = %q, want the code %s", got, apiproto.CodeNotFound)
	}
}

// TestOSSMissingBundleFolder checks that a bundle with a workflows folder loads in the
// open-source build and that bundle check reports the folder as skipped with exit 0.
//
// @created-by T070
// @spec SC-002
func TestOSSMissingBundleFolder(t *testing.T) {
	k := exttest.Start(t, exttest.Options{Bundle: map[string]string{
		"bundle.yaml":            "version: 1\nid: team\n",
		"sources.yaml":           "version: 1\nrepos: []\nfolders: []\n",
		"workflows/release.yaml": "name: release\n",
	}})
	res := k.CLI("bundle", "check")
	if res.Code != 0 {
		t.Fatalf("bundle check exit code = %d, stdout %q, stderr %q", res.Code, res.Stdout, res.Stderr)
	}
	const want = "skipped: workflows/ (no module in this build reads it)\n"
	if res.Stdout != want {
		t.Errorf("bundle check stdout = %q, want %q", res.Stdout, want)
	}
	if bytes.Contains([]byte(k.Log()), []byte("workflows/release.yaml")) {
		t.Error("the log names a file of the skipped folder")
	}
}

// TestOSSMissingConfigTables checks that a module table or a cases table of a build with no
// workflows module starts the daemon and gives exactly one status line.
//
// @created-by T070
// @spec SC-002
func TestOSSMissingConfigTables(t *testing.T) {
	cases := []struct {
		name   string
		config string
		line   string
	}{
		{
			"modules table", "[modules.workflows]\ntimer_interval = \"2m\"\n",
			`modules.workflows: this build has no module "workflows"; the table is skipped`,
		},
		{
			"cases table", "[cases]\ntimer_interval = \"2m\"\n",
			`cases: this build has no module "workflows"; the table is skipped`,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			k := exttest.Start(t, exttest.Options{Config: c.config})
			got := ossStatusLines(t, k, c.line)
			if len(got) != 1 {
				t.Errorf("status has %d lines with %q, want 1: %q", len(got), c.line, got)
			}
		})
	}
}
