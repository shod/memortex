package panel

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/platform"
)

// Seams of the open command. Tests replace them; the real code uses the
// defaults.
//
// @created-by T017
// @modified-by T022
// @spec FR-004, FR-005, FR-006
var (
	// startDetached starts a process without a window and does not wait for it.
	startDetached = platform.StartDetached
	// openURL opens a URL in the default browser.
	openURL = platform.OpenURL
	// openWait is how long open waits for a started server (contracts/cli.md).
	openWait = 5 * time.Second
	// openPoll is the pause between two /_ping checks while open waits.
	openPoll = 100 * time.Millisecond
)

// openRequestTimeout limits one request of open to the local server.
const openRequestTimeout = 2 * time.Second

// openOptions are the inputs of the open command.
//
// @created-by T017
type openOptions struct {
	// Exe is the memortex-panel executable used to start "serve".
	Exe string
	// ConfigPath and DataDir are the resolved overrides passed on to "serve".
	ConfigPath string
	DataDir    string
}

// runOpen implements "memortex-panel open": reuse or start the server, make a
// login code and open the browser. It returns the exit code and writes at most
// one line to stderr. The line never contains the secret or the login code.
//
// @created-by T017
// @modified-by T022
// @spec FR-004, FR-005, FR-006
func runOpen(o openOptions, stderr io.Writer) int {
	fail := func(msg string) int {
		_, _ = fmt.Fprintf(stderr, "memortex-panel: %s\n", msg)
		return exitFailure
	}
	client := &http.Client{Timeout: openRequestTimeout}

	addr, secret, ok := runningServer(client, o.DataDir)
	if !ok {
		argv := []string{o.Exe, "serve", "--config", o.ConfigPath, "--data-dir", o.DataDir}
		if err := startDetached(argv); err != nil {
			return fail("could not start the panel server")
		}
		deadline := time.Now().Add(openWait)
		for {
			if addr, secret, ok = runningServer(client, o.DataDir); ok {
				break
			}
			if !time.Now().Before(deadline) {
				return fail("the panel server did not start")
			}
			time.Sleep(openPoll)
		}
	}

	code, err := fetchLoginCode(client, addr, secret)
	if err != nil {
		return fail("could not get a login code from the panel server")
	}
	loginURL := "http://" + addr + "/login?c=" + url.QueryEscape(code)
	if err := openURL(loginURL); err != nil {
		// The error text is not printed: it may carry the URL and the code.
		return fail("could not open the browser")
	}
	return 0
}

// runningServer reads panel.json and panel.secret and checks the server with
// GET /_ping. It reports the address and the secret of a live server.
//
// @created-by T022
// @spec FR-004
func runningServer(client *http.Client, dataDir string) (addr, secret string, ok bool) {
	raw, err := os.ReadFile(config.PanelInfoPath(dataDir))
	if err != nil {
		return "", "", false
	}
	var info struct {
		Addr string `json:"addr"`
	}
	if json.Unmarshal(raw, &info) != nil || info.Addr == "" {
		return "", "", false
	}
	sec, err := os.ReadFile(config.PanelSecretPath(dataDir))
	if err != nil {
		return "", "", false
	}
	secret = strings.TrimSpace(string(sec))
	if secret == "" {
		return "", "", false
	}
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, "http://"+info.Addr+"/_ping", nil)
	if err != nil {
		return "", "", false
	}
	req.Header.Set("Authorization", "Bearer "+secret)
	resp, err := client.Do(req)
	if err != nil {
		return "", "", false
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		return "", "", false
	}
	return info.Addr, secret, true
}

// fetchLoginCode calls POST /_login-code with the open secret.
//
// @created-by T022
// @spec FR-005
func fetchLoginCode(client *http.Client, addr, secret string) (string, error) {
	req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, "http://"+addr+"/_login-code", nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+secret)
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("status %d", resp.StatusCode)
	}
	var body struct {
		Code string `json:"code"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&body); err != nil || body.Code == "" {
		return "", errors.New("bad answer")
	}
	return body.Code, nil
}
