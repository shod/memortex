package tui

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"

	"github.com/shod/memortex/pkg/apiclient"
	"github.com/shod/memortex/pkg/apiproto"
)

// Tests of the root model (contracts/cli.md, data-model.md "Root model",
// research R5 and R8). The retry logic comes with US2.

const testAddr = "127.0.0.1:47821"

// runningBackend returns a fake whose daemon answers Status and Cards.
//
// @created-by T009
func runningBackend() *fakeBackend {
	fb := newFakeBackend()
	fb.OnStatus = func(context.Context) (apiproto.Status, error) {
		return apiproto.Status{State: "running", API: apiproto.APIStatus{State: "listening", Addr: testAddr}}, nil
	}
	// The project list comes from the Projects call (T014): unsorted, with an
	// empty slug that the model must drop.
	fb.ProjectsList = apiproto.ProjectList{Projects: []string{"zeta", "alpha", ""}}
	return fb
}

// startedModel runs Init and every message it produces, so the model is connected.
//
// @created-by T009
func startedModel(t *testing.T, fb *fakeBackend) Model {
	t.Helper()
	m := newTestModel(t, fb)
	m, _ = send(m, runCmd(m.Init())...)
	if m.conn.phase != phaseConnected {
		t.Fatalf("setup: conn.phase = %v, want connected", m.conn.phase)
	}
	return m
}

// hasQuit reports whether a command (or a batch) produces tea.QuitMsg.
//
// @created-by T009
func hasQuit(cmd tea.Cmd) bool {
	for _, msg := range runCmd(cmd) {
		if _, ok := msg.(tea.QuitMsg); ok {
			return true
		}
	}
	return false
}

// viewText returns the text of the current view.
//
// @created-by T009
func viewText(m Model) string { return m.View().Content }

// methods lists the names of the recorded calls in order.
//
// @created-by T009
func methods(fb *fakeBackend) []string {
	var out []string
	for _, c := range fb.Calls() {
		out = append(out, c.Method)
	}
	return out
}

func TestModelStartsConnectingOnSearch(t *testing.T) {
	m := newTestModel(t, newFakeBackend())
	if m.screen != screenSearch {
		t.Errorf("screen = %v, want search", m.screen)
	}
	if m.conn.phase != phaseConnecting {
		t.Errorf("conn.phase = %v, want connecting", m.conn.phase)
	}
	if v := viewText(m); !strings.Contains(v, "◌ connecting…") {
		t.Errorf("header lacks %q:\n%s", "◌ connecting…", v)
	}
}

func TestModelInitRediscoversThenAsksStatus(t *testing.T) {
	fb := runningBackend()
	m := newTestModel(t, fb)
	msgs := runCmd(m.Init())
	if len(msgs) == 0 {
		t.Fatal("Init produced no message")
	}
	got := methods(fb)
	want := []string{"Rediscover", "Status"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Init calls = %v, want %v", got, want)
	}
}

// @modified-by T014
func TestModelStatusAnswerConnectsLoadsProjectsAndOpensStream(t *testing.T) {
	fb := runningBackend()
	m := startedModel(t, fb)

	if n := fb.ProjectsCalls(); n != 1 {
		t.Fatalf("Projects calls = %d, want 1 after connect", n)
	}
	if n := len(fb.CallsOf("Cards")); n != 0 {
		t.Errorf("Cards calls = %d, want 0: the project list no longer uses Cards", n)
	}
	if want := []string{"alpha", "zeta"}; !reflect.DeepEqual(m.projects, want) {
		t.Errorf("projects = %v, want %v (sorted, no duplicates, no empty slug)", m.projects, want)
	}
	if n := len(fb.CallsOf("Events")); n != 1 {
		t.Errorf("Events calls = %d, want 1", n)
	}
	if m.stream == nil {
		t.Error("stream is nil after Events opened")
	}
}

func TestModelNotRunning(t *testing.T) {
	t.Run("status fails", func(t *testing.T) {
		fb := newFakeBackend()
		fb.OnStatus = func(context.Context) (apiproto.Status, error) {
			return apiproto.Status{}, apiclient.ErrNotRunning
		}
		m := newTestModel(t, fb)
		m, _ = send(m, runCmd(m.Init())...)
		if m.conn.phase != phaseNotRunning {
			t.Fatalf("conn.phase = %v, want not_running", m.conn.phase)
		}
		if n := len(fb.CallsOf("Events")); n != 0 {
			t.Errorf("Events calls = %d, want 0", n)
		}
		if m.stream != nil {
			t.Error("stream set while not running")
		}
	})
	t.Run("rediscover fails", func(t *testing.T) {
		fb := newFakeBackend()
		fb.OnRediscover = func() error { return apiclient.ErrNotRunning }
		fb.OnStatus = func(context.Context) (apiproto.Status, error) {
			return apiproto.Status{}, apiclient.ErrNotRunning
		}
		m := newTestModel(t, fb)
		m, _ = send(m, runCmd(m.Init())...)
		if m.conn.phase != phaseNotRunning {
			t.Fatalf("conn.phase = %v, want not_running", m.conn.phase)
		}
	})
}

func TestModelScreenKeys(t *testing.T) {
	m := startedModel(t, runningBackend())
	steps := []struct {
		key  string
		want screen
	}{
		{"2", screenFeed},
		{"3", screenStatus},
		{"1", screenSearch},
		{"2", screenFeed},
		{"/", screenSearch},
	}
	for _, s := range steps {
		m, _ = send(m, key(s.key))
		if m.screen != s.want {
			t.Fatalf("after %q: screen = %v, want %v", s.key, m.screen, s.want)
		}
	}
	if !m.search.input.Focused() {
		t.Error("'/' did not focus the query field")
	}
}

func TestModelHelpToggle(t *testing.T) {
	m := startedModel(t, runningBackend())
	closed := viewText(m)
	m, _ = send(m, key("?"))
	if !m.showHelp {
		t.Fatal("'?' did not open the full help")
	}
	if viewText(m) == closed {
		t.Error("the view does not change when the help opens")
	}
	m, _ = send(m, key("?"))
	if m.showHelp {
		t.Error("second '?' did not close the full help")
	}
}

func TestModelQuitOnEveryScreen(t *testing.T) {
	for _, sc := range []screen{screenSearch, screenCard, screenFeed, screenStatus} {
		for _, k := range []string{"q", "ctrl+c"} {
			t.Run(fmt.Sprintf("screen %d %s", sc, k), func(t *testing.T) {
				m := newTestModel(t, newFakeBackend())
				m.screen = sc
				m.search.input.Blur()
				_, cmd := m.Update(key(k))
				if !hasQuit(cmd) {
					t.Errorf("%s on screen %d did not quit", k, sc)
				}
			})
		}
	}
}

func TestModelQueryFieldKeepsQButQuitsOnCtrlC(t *testing.T) {
	m := newTestModel(t, newFakeBackend())
	m, _ = send(m, key("/"))
	if !m.search.input.Focused() {
		t.Fatal("setup: query field not focused")
	}

	next, cmd := m.Update(key("q"))
	if hasQuit(cmd) {
		t.Fatal("'q' in the query field quit the program")
	}
	m = next.(Model)
	if got := m.search.input.Value(); got != "q" {
		t.Errorf("query text = %q, want %q", got, "q")
	}

	// Digits are text too, not screen switches.
	m, _ = send(m, key("2"))
	if m.screen != screenSearch || m.search.input.Value() != "q2" {
		t.Errorf("'2' in the query field: screen = %v, text = %q", m.screen, m.search.input.Value())
	}

	_, cmd = m.Update(key("ctrl+c"))
	if !hasQuit(cmd) {
		t.Error("ctrl+c in the query field did not quit")
	}
}

func TestModelWindowTooSmall(t *testing.T) {
	m := startedModel(t, runningBackend())
	m, _ = send(m, key("2"))
	before := viewText(m)
	if before == "" || strings.Contains(before, "Window too small") {
		t.Fatalf("setup: unexpected view at 100x30:\n%s", before)
	}

	for _, size := range [][2]int{{79, 24}, {80, 23}, {40, 10}} {
		m, _ = send(m, tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		want := fmt.Sprintf("Window too small: need at least 80×24, now %d×%d.", size[0], size[1])
		if got := strings.TrimSpace(viewText(m)); got != want {
			t.Errorf("view at %dx%d = %q, want %q", size[0], size[1], got, want)
		}
	}

	m, _ = send(m, tea.WindowSizeMsg{Width: 100, Height: 30})
	if m.screen != screenFeed {
		t.Errorf("screen after resize = %v, want feed", m.screen)
	}
	if got := viewText(m); got != before {
		t.Errorf("view after the window grew differs from the view before:\n%s\n---\n%s", got, before)
	}

	m, _ = send(m, tea.WindowSizeMsg{Width: 80, Height: 24})
	if strings.Contains(viewText(m), "Window too small") {
		t.Error("80x24 is big enough, but the view says it is too small")
	}
}

func TestModelHeaderShowsAddressAndNeverTheToken(t *testing.T) {
	fb := runningBackend()
	m := startedModel(t, fb)
	want := "● connected " + testAddr
	for _, k := range []string{"1", "2", "3", "?"} {
		m, _ = send(m, key(k))
		v := viewText(m)
		if !strings.Contains(v, want) {
			t.Errorf("after %q the header lacks %q:\n%s", k, want, v)
		}
		if strings.Contains(v, fb.Token()) {
			t.Errorf("after %q the view shows the token", k)
		}
	}
}

func TestModelErrorsNeverShowTheToken(t *testing.T) {
	fb := newFakeBackend()
	leak := errors.New("request failed with token " + fb.Token())
	fb.OnStatus = func(context.Context) (apiproto.Status, error) { return apiproto.Status{}, leak }
	m := newTestModel(t, fb)
	m, _ = send(m, runCmd(m.Init())...)
	for _, k := range []string{"1", "2", "3"} {
		m, _ = send(m, key(k))
		if strings.Contains(viewText(m), fb.Token()) {
			t.Errorf("after %q the view shows the token from an error text", k)
		}
	}
}

// projectSlugs is the 12-slug fixture of the project list. The order is
// shuffled on purpose, and the first cards page of runningBackend shows only
// two of them, so a list that comes from Projects cannot come from Cards.
var projectSlugs = []string{
	"p07", "p01", "p12", "p03", "p09", "p05", "p11", "p02", "p08", "p04", "p10", "p06",
}

// TestModelConnectLoadsProjectsFromProjectsCall checks that a successful connect
// calls Projects, does not call Cards for the list, and keeps all 12 slugs sorted
// (US2 scenario 1, FR-004).
//
// @created-by T013
// @spec FR-004, FR-005
func TestModelConnectLoadsProjectsFromProjectsCall(t *testing.T) {
	fb := runningBackend()
	fb.ProjectsList = apiproto.ProjectList{Projects: projectSlugs}
	m := startedModel(t, fb)

	if n := fb.ProjectsCalls(); n != 1 {
		t.Errorf("Projects calls = %d, want 1", n)
	}
	if n := len(fb.CallsOf("Cards")); n != 0 {
		t.Errorf("Cards calls = %d, want 0 (the list comes from Projects)", n)
	}
	want := []string{"p01", "p02", "p03", "p04", "p05", "p06", "p07", "p08", "p09", "p10", "p11", "p12"}
	if !reflect.DeepEqual(m.projects, want) {
		t.Errorf("projects = %v, want %v", m.projects, want)
	}
}

// TestModelSecondProjectsMsgReplacesList checks that a later successful answer
// replaces the list, so a slug that is gone is removed.
//
// @created-by T013
// @spec FR-004
func TestModelSecondProjectsMsgReplacesList(t *testing.T) {
	fb := runningBackend()
	fb.ProjectsList = apiproto.ProjectList{Projects: []string{"p01", "p02", "p03"}}
	m := startedModel(t, fb)

	m, _ = send(m, projectsMsg{list: apiproto.ProjectList{Projects: []string{"p03", "p01", "p04"}}})
	want := []string{"p01", "p03", "p04"}
	if !reflect.DeepEqual(m.projects, want) {
		t.Errorf("projects = %v, want %v (p02 is gone)", m.projects, want)
	}
}

// TestColorProfileMsgRebuildsTheme checks that the terminal color profile
// switches the view between colored and plain text.
//
// @created-by T008
// @spec FR-002
func TestColorProfileMsgRebuildsTheme(t *testing.T) {
	m := newTestModel(t, runningBackend())
	m, _ = send(m, tea.ColorProfileMsg{Profile: colorprofile.TrueColor})
	if !strings.Contains(viewText(m), "\x1b[") {
		t.Errorf("TrueColor view has no escape code:\n%s", viewText(m))
	}
	m, _ = send(m, tea.ColorProfileMsg{Profile: colorprofile.NoTTY})
	if strings.Contains(viewText(m), "\x1b") {
		t.Errorf("NoTTY view has an escape code:\n%s", viewText(m))
	}
}

// TestNoColorIgnoresColorProfile checks that NO_COLOR keeps the plain theme
// when the terminal reports a color profile.
//
// @created-by T019
// @spec FR-005
func TestNoColorIgnoresColorProfile(t *testing.T) {
	plain := newTestModel(t, runningBackend())
	plain.noColor = true
	plain, _ = send(plain, tea.ColorProfileMsg{Profile: colorprofile.TrueColor})
	if strings.Contains(viewText(plain), "\x1b") {
		t.Errorf("noColor view has an escape code:\n%s", viewText(plain))
	}

	colored := newTestModel(t, runningBackend())
	colored, _ = send(colored, tea.ColorProfileMsg{Profile: colorprofile.TrueColor})
	if !strings.Contains(viewText(colored), "\x1b[") {
		t.Errorf("view without noColor has no escape code:\n%s", viewText(colored))
	}
}
