package panel

import (
	"html"
	"net/http"
	"regexp"
	"strings"
	"testing"

	"github.com/shod/memortex/pkg/apiclient"
	"github.com/shod/memortex/pkg/apiproto"
)

// Tests of the "Files and locations" block on the settings page (spec US2,
// FR-013 to FR-016, contracts/ui-info.md).
//
// The tests rely on this markup:
//   - A heading with the text "Files and locations" opens the block.
//   - The lines sit in one definition list. Each line is a <dt> with the label
//     (config, data, log, token, api port, instance, exchange; a trailing
//     colon is allowed) followed by a <dd> with the value.
//   - A path value is wrapped in <code>. The exchange hint is plain text.
//   - Without the info object the block shows "info: not available (update
//     the daemon)". When the daemon does not run, the block is not shown.
//
// @created-by T013
// @spec FR-013
// @spec FR-014
// @spec FR-016

// infoStatus is a status answer of a daemon that runs with the exchange on.
//
// @created-by T013
func infoStatus() apiproto.Status {
	return apiproto.Status{
		State: "running",
		API:   apiproto.APIStatus{State: apiproto.APIOn},
		Info: &apiproto.DaemonInfo{
			ConfigPath:   "/home/u/.config/memortex/config.toml",
			ConfigExists: true,
			DataDir:      "/home/u/.local/share/memortex",
			LogPath:      "/home/u/.local/share/memortex/daemon.log",
			TokenPath:    "/home/u/.local/share/memortex/api.token",
			APIPort:      47821,
			InstanceName: "laptop",
			SyncDir:      "/home/u/sync",
		},
	}
}

// getInfoPage reads the settings page of a panel whose daemon answers st.
//
// @created-by T013
func getInfoPage(t *testing.T, st apiproto.Status) string {
	t.Helper()
	fb := settingsBackend()
	fb.OnStatus.V = st
	srv, client := newTestPanel(t, fb)
	login(t, srv, client)
	code, body := getBody(t, srv, client, "/settings")
	if code != http.StatusOK {
		t.Fatalf("status = %d, want 200", code)
	}
	return body
}

// infoValue returns the inner HTML of the <dd> that follows the <dt> of label.
//
// @created-by T013
func infoValue(t *testing.T, body, label string) string {
	t.Helper()
	re := regexp.MustCompile(`(?is)<dt[^>]*>\s*` + regexp.QuoteMeta(label) + `\s*:?\s*</dt>\s*<dd[^>]*>(.*?)</dd>`)
	m := re.FindStringSubmatch(body)
	if m == nil {
		t.Fatalf("page has no definition line %q in:\n%s", label, body)
	}
	return m[1]
}

// codeText returns the text of the <code> element inside v, with tags removed.
//
// @created-by T013
func codeText(t *testing.T, v string) string {
	t.Helper()
	m := regexp.MustCompile(`(?is)<code[^>]*>(.*?)</code>`).FindStringSubmatch(v)
	if m == nil {
		t.Fatalf("value has no <code> element: %q", v)
	}
	return m[1]
}

// TestSettingsInfoBlockShowsTheLines checks every line with the exchange on.
//
// @spec FR-013
// @spec FR-014
func TestSettingsInfoBlockShowsTheLines(t *testing.T) {
	body := getInfoPage(t, infoStatus())
	mustContain(t, body, "Files and locations")
	for label, want := range map[string]string{
		"config":   "/home/u/.config/memortex/config.toml",
		"data":     "/home/u/.local/share/memortex",
		"log":      "/home/u/.local/share/memortex/daemon.log",
		"token":    "/home/u/.local/share/memortex/api.token",
		"exchange": "/home/u/sync",
	} {
		if got := codeText(t, infoValue(t, body, label)); got != want {
			t.Errorf("%s: <code> = %q, want %q", label, got, want)
		}
	}
	if got := infoValue(t, body, "api port"); !strings.Contains(got, "47821") || !strings.Contains(got, "on") {
		t.Errorf("api port line = %q, want the port and the state", got)
	}
	if got := infoValue(t, body, "instance"); !strings.Contains(got, "laptop") {
		t.Errorf("instance line = %q, want laptop", got)
	}
	if got := infoValue(t, body, "exchange"); !strings.Contains(got, "on") {
		t.Errorf("exchange line = %q, want it to say on", got)
	}
}

// TestSettingsInfoBlockSitsAboveTheForm checks the place of the block.
//
// @spec FR-013
func TestSettingsInfoBlockSitsAboveTheForm(t *testing.T) {
	body := getInfoPage(t, infoStatus())
	i, j := strings.Index(body, "Files and locations"), strings.Index(body, "<form")
	if i < 0 || j < 0 || i > j {
		t.Fatalf("block at %d, form at %d; want the block above the form", i, j)
	}
}

// TestSettingsInfoBlockMarksMissingConfig checks the "(not found)" suffix.
//
// @spec FR-013
func TestSettingsInfoBlockMarksMissingConfig(t *testing.T) {
	st := infoStatus()
	st.Info.ConfigExists = false
	body := getInfoPage(t, st)
	if got := infoValue(t, body, "config"); !strings.Contains(got, "(not found)") {
		t.Errorf("config line = %q, want (not found)", got)
	}
	st.Info.ConfigExists = true
	body = getInfoPage(t, st)
	if got := infoValue(t, body, "config"); strings.Contains(got, "not found") {
		t.Errorf("an existing config is marked not found: %q", got)
	}
}

// TestSettingsInfoBlockExchangeOffNamesTheSetting is FR-016.
//
// @spec FR-016
func TestSettingsInfoBlockExchangeOffNamesTheSetting(t *testing.T) {
	st := infoStatus()
	st.Info.SyncDir = ""
	body := getInfoPage(t, st)
	got := html.UnescapeString(infoValue(t, body, "exchange"))
	if !strings.Contains(got, "off — set [sync] dir in the config file") {
		t.Errorf("exchange line = %q, want the hint with the setting name", got)
	}
}

// TestSettingsInfoBlockAPIPortShowsStateAndReason checks the api port line.
//
// @spec FR-013
func TestSettingsInfoBlockAPIPortShowsStateAndReason(t *testing.T) {
	st := infoStatus()
	st.API = apiproto.APIStatus{State: apiproto.APIFailed, Reason: "port_in_use"}
	body := getInfoPage(t, st)
	got := infoValue(t, body, "api port")
	for _, w := range []string{"47821", "failed", "port_in_use"} {
		if !strings.Contains(got, w) {
			t.Errorf("api port line = %q, want it to contain %q", got, w)
		}
	}
}

// TestSettingsInfoBlockWithoutInfoObject is the old-daemon case.
//
// @spec FR-014
func TestSettingsInfoBlockWithoutInfoObject(t *testing.T) {
	st := infoStatus()
	st.Info = nil
	body := getInfoPage(t, st)
	mustContain(t, body, "Files and locations", "info: not available (update the daemon)")
	if strings.Contains(body, "<dt") && regexp.MustCompile(`(?i)<dt[^>]*>\s*config`).MatchString(body) {
		t.Error("the info lines are shown without the info object")
	}
}

// TestSettingsInfoBlockHiddenWhenDaemonIsDown is US2 scenario 5.
//
// @spec FR-013
func TestSettingsInfoBlockHiddenWhenDaemonIsDown(t *testing.T) {
	fb := settingsBackend()
	fb.OnStatus.Err = apiclient.ErrNotRunning
	fb.OnSettings.Err = apiclient.ErrNotRunning
	srv, client := newTestPanel(t, fb)
	login(t, srv, client)
	_, body := getBody(t, srv, client, "/settings")
	for _, bad := range []string{"Files and locations", "not available (update the daemon)"} {
		if strings.Contains(body, bad) {
			t.Errorf("the page shows %q while the daemon is down", bad)
		}
	}
}

// TestSettingsInfoBlockEscapesPaths checks HTML escaping of < and &.
//
// @spec FR-014
func TestSettingsInfoBlockEscapesPaths(t *testing.T) {
	st := infoStatus()
	st.Info.ConfigPath = `/home/a<b>&c/config.toml`
	st.Info.DataDir = `/data/<script>x</script>`
	body := getInfoPage(t, st)
	if got := codeText(t, infoValue(t, body, "config")); got != `/home/a&lt;b&gt;&amp;c/config.toml` {
		t.Errorf("config <code> = %q, want an escaped path", got)
	}
	for _, bad := range []string{"a<b>", "<script>x"} {
		if strings.Contains(body, bad) {
			t.Errorf("page holds the unescaped text %q", bad)
		}
	}
}

// TestSettingsInfoBlockDaemonLine checks the daemon line: version and edition.
//
// @created-by T005
func TestSettingsInfoBlockDaemonLine(t *testing.T) {
	cases := []struct {
		name, edition, version, want string
		noEdition                    bool
	}{
		{"enterprise", apiproto.EditionEnterprise, "9bd91e7", "9bd91e7 · Enterprise Edition (EE)", false},
		{"community", apiproto.EditionCommunity, "9bd91e7", "9bd91e7 · Community Edition (CE)", false},
		{"no edition", "", "9bd91e7", "9bd91e7", true},
		{"unknown edition", "gold", "9bd91e7", "9bd91e7", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			st := infoStatus()
			st.Version, st.Edition = c.version, c.edition
			body := getInfoPage(t, st)
			got := html.UnescapeString(infoValue(t, body, "daemon"))
			if strings.TrimSpace(got) != c.want {
				t.Errorf("daemon line = %q, want %q", got, c.want)
			}
			if c.noEdition && strings.Contains(got, "Edition") {
				t.Errorf("daemon line = %q, want no edition", got)
			}
		})
	}
}

// TestSettingsInfoBlockDaemonLineEscapesVersion checks HTML escaping.
//
// @created-by T005
func TestSettingsInfoBlockDaemonLineEscapesVersion(t *testing.T) {
	st := infoStatus()
	st.Version, st.Edition = "<b>x</b>", apiproto.EditionEnterprise
	body := getInfoPage(t, st)
	if strings.Contains(body, "<b>x") {
		t.Error("page holds the unescaped version")
	}
	if got := infoValue(t, body, "daemon"); !strings.Contains(got, "&lt;b&gt;x&lt;/b&gt;") {
		t.Errorf("daemon line = %q, want an escaped version", got)
	}
}

// TestSettingsInfoBlockDaemonLineIsFirst checks the order and the empty case.
//
// @created-by T005
func TestSettingsInfoBlockDaemonLineIsFirst(t *testing.T) {
	st := infoStatus()
	st.Version, st.Edition = "9bd91e7", apiproto.EditionEnterprise
	if b := infoBlockOf(st); len(b.Lines) == 0 || b.Lines[0].Label != "daemon" {
		t.Errorf("first line = %+v, want the daemon line", b.Lines)
	}
	st.Version, st.Edition = "", ""
	if b := infoBlockOf(st); b.Lines[0].Label != "config" {
		t.Errorf("first line = %q, want config when version and edition are empty", b.Lines[0].Label)
	}
}
