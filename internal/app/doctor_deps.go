package app

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/shod/memortex/internal/agents"
	"github.com/shod/memortex/internal/carder"
	"github.com/shod/memortex/internal/collector/claudecode"
	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/doctor"
	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/pkg/apiclient"
)

// doctorAPITimeout is the time limit of one daemon API call of the doctor.
//
// @created-by T018
const doctorAPITimeout = 4 * time.Second

// doctorOutside holds the outside calls of the real Deps that tests replace: the
// clock, the shell for the hook and the command factory for the MCP handshake.
//
// @created-by T018
// @spec FR-001
type doctorOutside struct {
	now   func() time.Time
	shell hookShell
	cmd   cmdFactory

	// provider builds the LLM provider for the --llm check. A nil value means
	// the configured provider. Tests inject a fake one.
	//
	// @created-by T025
	provider func(cfg config.Config) carder.Provider
}

// realDoctorOutside is the doctorOutside of the real command.
//
// @created-by T018
// @spec FR-001
func realDoctorOutside() doctorOutside {
	return doctorOutside{now: time.Now, shell: runShellCommand, cmd: execCommand}
}

// newDoctorDeps builds the real Deps of the doctor checks.
//
// @created-by T010
// @modified-by T018
// @spec FR-001
func newDoctorDeps(env cmdEnv) doctor.Deps {
	return buildDoctorDeps(env, realDoctorOutside())
}

// buildDoctorDeps fills every Deps function for env, with the given outside calls,
// and copies the collector switches of the config.
//
// @created-by T018
// @modified-by T025, T002
// @spec FR-001
func buildDoctorDeps(env cmdEnv, out doctorOutside) doctor.Deps {
	home := doctorHome(env)
	return doctor.Deps{
		Status:        func(ctx context.Context) (doctor.DaemonState, error) { return doctorStatus(ctx, env) },
		SchemaVersion: func(ctx context.Context) (int, int, error) { return doctorSchema(ctx, env.Config.DataDir) },
		Agents:        func(context.Context) []doctor.Agent { return doctorAgents(home) },
		Handshake: func(ctx context.Context, a doctor.Agent) ([]string, error) {
			return doctorHandshake(ctx, out.cmd, a)
		},
		Probe: func(ctx context.Context) (doctor.ProbeAnswer, error) { return doctorProbe(ctx, env) },
		RunHook: func(ctx context.Context, command string) (int, string, error) {
			return runHookIn(ctx, out.shell, command)
		},
		Retention:   func(_ context.Context, a doctor.Agent) string { return doctorRetention(a) },
		LastSession: func(ctx context.Context) (time.Time, bool, error) { return doctorLastSession(ctx, env.Config.DataDir) },
		LLM:         func(ctx context.Context) error { return doctorLLM(ctx, env, out) },
		Now:         out.now,
		CodexInstructions: func(ctx context.Context) doctor.CodexInstructionsState {
			return doctorCodexInstructions(ctx, env)
		},

		ClaudeCodeOff: env.Config.Collectors.ClaudeCodeOff,
		CodexOff:      env.Config.Collectors.CodexOff,
	}
}

// doctorHome returns the home folder: USERPROFILE on Windows, HOME elsewhere,
// from the command environment first and from the OS second.
//
// @created-by T018
// @spec FR-001
func doctorHome(env cmdEnv) string {
	keys := []string{"HOME"}
	if runtime.GOOS == "windows" {
		keys = []string{"USERPROFILE", "HOME"}
	}
	for _, k := range keys {
		if env.Getenv != nil {
			if v := env.Getenv(k); v != "" {
				return v
			}
		}
	}
	home, _ := os.UserHomeDir() // an empty home leaves every agent undetected
	return home
}

// doctorClient finds the running daemon and builds an API client for it.
//
// @created-by T018
// @spec FR-001
func doctorClient(env cmdEnv) (*apiclient.Client, apiclient.Endpoint, error) {
	ep, err := apiclient.Discover(apiclient.DiscoverOptions{ConfigPath: env.Config.ConfigPath, DataDir: env.Config.DataDir, Getenv: env.Getenv})
	if err != nil {
		return nil, apiclient.Endpoint{}, err
	}
	return apiclient.New(ep, apiclient.WithTimeout(doctorAPITimeout)), ep, nil
}

// doctorStatus calls GET /status of the daemon.
//
// @created-by T018
// @spec FR-001
func doctorStatus(ctx context.Context, env cmdEnv) (doctor.DaemonState, error) {
	c, ep, err := doctorClient(env)
	if err != nil {
		return doctor.DaemonState{}, err
	}
	st, err := c.Status(ctx)
	if err != nil {
		return doctor.DaemonState{}, err
	}
	return doctor.DaemonState{Version: st.Version, Address: ep.Addr}, nil
}

// doctorSchema reads the schema version of the database file with a read-only
// open. A missing file gives doctor.ErrNoDatabase. A version that differs from
// the binary is not an error here: the check compares the two numbers.
//
// @created-by T018
// @spec FR-001
func doctorSchema(ctx context.Context, dataDir string) (found, want int, err error) {
	s, err := store.Open(ctx, config.StorePath(dataDir), store.ReadOnly)
	var mismatch *store.SchemaMismatchError
	switch {
	case errors.As(err, &mismatch):
		return mismatch.Found, mismatch.Want, nil
	case errors.Is(err, fs.ErrNotExist):
		return 0, store.SchemaVersion, fmt.Errorf("%w: %w", doctor.ErrNoDatabase, err)
	case err != nil:
		return 0, store.SchemaVersion, err
	}
	defer func() { _ = s.Close() }()
	found, err = s.Version(ctx)
	return found, store.SchemaVersion, err
}

// doctorAgents detects the installed agents and converts them for the checks. An
// agent file that cannot be read leaves its entry or hook as not found.
//
// @created-by T018
// @spec FR-001
func doctorAgents(home string) []doctor.Agent {
	var out []doctor.Agent
	for _, a := range agents.Detect(home) {
		item := doctor.Agent{Name: a.Name(), Installed: a.Installed(), SettingsPath: a.SettingsPath()}
		if e, err := a.MCPEntry(); err == nil {
			item.MCPEntry = doctor.MCPEntry{Found: e.Found, Scope: e.Scope, Command: e.Command, Args: e.Args, Source: e.Source}
		}
		if h, err := a.Hook(); err == nil {
			item.Hook = doctor.Hook{Found: h.Found, Command: h.Command, Source: h.Source}
		}
		out = append(out, item)
	}
	return out
}

// doctorProbe calls POST /doctor/probe of the daemon.
//
// @created-by T018
// @spec FR-001
func doctorProbe(ctx context.Context, env cmdEnv) (doctor.ProbeAnswer, error) {
	c, _, err := doctorClient(env)
	if err != nil {
		return doctor.ProbeAnswer{}, err
	}
	ans, err := c.DoctorProbe(ctx)
	if err != nil {
		return doctor.ProbeAnswer{}, err
	}
	return doctor.ProbeAnswer{OK: ans.OK, Steps: ans.Steps, FailedStep: ans.FailedStep, Error: ans.Error}, nil
}

// doctorRetention returns the retention problem of the agent settings, or "".
// The Claude Code sessions folder is "projects" next to settings.json.
//
// @created-by T018
// @spec FR-001
func doctorRetention(a doctor.Agent) string {
	if a.SettingsPath == "" {
		return ""
	}
	return claudecode.RetentionProblem(filepath.Join(filepath.Dir(a.SettingsPath), "projects"))
}

// doctorLastSession returns the end time of the newest segment that an enabled
// source saved, with a read-only open of the database (research R7). The bool is
// false when there is none. The time of the last sync is not used: a sync that
// finds nothing new still finishes "ok", so it would hide an old last session.
//
// @created-by T018
// @modified-by fix-029-review
// @spec FR-010
func doctorLastSession(ctx context.Context, dataDir string) (time.Time, bool, error) {
	s, err := store.Open(ctx, config.StorePath(dataDir), store.ReadOnly)
	if err != nil {
		return time.Time{}, false, err
	}
	defer func() { _ = s.Close() }()
	return s.NewestSegmentEnd(ctx)
}

// doctorCodexInstructions is Deps.CodexInstructions: it reports whether the card
// calls of the next daemon start load the global instruction file of Codex. It
// does not read the content of the file.
//
// @created-by T002
// @modified-by review-fix
func doctorCodexInstructions(ctx context.Context, env cmdEnv) doctor.CodexInstructionsState {
	set, err := doctorLLMSettings(ctx, env.Config)
	if err != nil {
		return doctor.CodexInstructionsUnknown
	}
	if set.Provider != "codex-cli" {
		return doctor.CodexInstructionsNotCodex
	}
	var codexHome string
	if env.Getenv != nil {
		codexHome = env.Getenv("CODEX_HOME")
	}
	dir, ok := codexHomeDir(codexHome, doctorHome(env))
	if !ok {
		return doctor.CodexInstructionsUnknown
	}
	if codexInstructionFile(dir, os.Stat) {
		return doctor.CodexInstructionsFound
	}
	return doctor.CodexInstructionsNoFile
}

// codexHomeDir returns the Codex home folder: codexHome (CODEX_HOME) when it is
// not empty, else ".codex" in home. ok is false when the folder is unknown: there
// is no home folder, or codexHome is relative. The codex command runs in another
// work folder, so a relative value cannot be checked here.
//
// @created-by review-fix
func codexHomeDir(codexHome, home string) (dir string, ok bool) {
	switch {
	case codexHome != "":
		return codexHome, filepath.IsAbs(codexHome)
	case home == "":
		return "", false
	}
	return filepath.Join(home, ".codex"), true
}

// codexInstructionFile reports whether dir holds a global instruction file of
// Codex: a regular file with a size above 0, or a file that stat cannot check.
//
// @created-by review-fix
func codexInstructionFile(dir string, stat func(string) (fs.FileInfo, error)) bool {
	for _, name := range []string{"AGENTS.override.md", "AGENTS.md"} {
		info, err := stat(filepath.Join(dir, name))
		switch {
		case errors.Is(err, fs.ErrNotExist):
		// Any other error (no access) counts as a file: a warning is safer than
		// a silent "OK".
		case err != nil, info.Mode().IsRegular() && info.Size() > 0:
			return true
		}
	}
	return false
}
