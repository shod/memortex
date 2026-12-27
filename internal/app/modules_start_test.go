package app

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"github.com/shod/memortex/ext"
	"github.com/shod/memortex/internal/app/scheduler"
	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/exthost"
	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/internal/version"
	"github.com/shod/memortex/pkg/apiclient"
	"github.com/shod/memortex/pkg/apiproto"
)

// testModule is a module whose Register is a function.
type testModule struct {
	name string
	reg  func(r *ext.Registry) error
}

func (m testModule) Name() string { return m.name }

func (m testModule) Register(r *ext.Registry) error {
	if m.reg == nil {
		return nil
	}
	return m.reg(r)
}

// trackOf returns a migration track with one file per step text.
func trackOf(tables []string, steps ...string) *ext.MigrationTrack {
	fsys := fstest.MapFS{}
	names := []string{"0001_first.sql", "0002_second.sql", "0003_third.sql"}
	for i, sql := range steps {
		fsys["steps/"+names[i]] = &fstest.MapFile{Data: []byte(sql)}
	}
	return &ext.MigrationTrack{FS: fsys, Dir: "steps", Tables: tables}
}

// moduleHost builds the host of the modules with an empty config.
func moduleHost(t *testing.T, mods ...ext.Module) *exthost.Host {
	t.Helper()
	h, err := exthost.Build(mods, config.Config{}, coreNames(commands()))
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	return h
}

// moduleCfg returns a daemon config with a short data folder (the redactor
// treats a long temp path as a secret) and a missing Claude command.
func moduleCfg(t *testing.T) config.Config {
	t.Helper()
	dir, err := os.MkdirTemp("", "kb")
	if err != nil {
		t.Fatalf("MkdirTemp: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return config.Config{DataDir: dir, LogLevel: "info"}
}

// moduleMain runs MainWith with a short data folder and the given modules.
func moduleMain(t *testing.T, mods []ext.Module, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	cfg := moduleCfg(t)
	env := func(key string) string {
		switch key {
		case "MEMORTEX_DATA_DIR":
			return cfg.DataDir
		case "MEMORTEX_CONFIG":
			return filepath.Join(cfg.DataDir, "config.toml")
		}
		return ""
	}
	var out, errOut bytes.Buffer
	code = MainWith(args, &out, &errOut, env, mods)
	return code, out.String(), errOut.String()
}

// runModuleDaemon runs the daemon with the host until the log has "ready" or the
// daemon ends. It returns the exit code when the daemon ended during start, or
// -1 when it is ready. The cleanup stops the daemon.
func runModuleDaemon(t *testing.T, cfg config.Config, host *exthost.Host, stderr *bytes.Buffer, hooks *runHooks) int {
	t.Helper()
	hooks.host = host
	hooks.claudeCommand = "memortex-no-such-command"
	hooks.tick = 50 * time.Millisecond
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan int, 1)
	go func() { done <- runDaemonWith(ctx, cfg, stderr, hooks) }()
	t.Cleanup(func() {
		cancel()
		select {
		case <-done:
		case <-time.After(10 * time.Second):
			t.Error("daemon did not stop at cleanup")
		}
	})
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case code := <-done:
			done <- code
			return code
		default:
		}
		data, _ := os.ReadFile(config.LogPath(cfg.DataDir))
		if strings.Contains(string(data), `"msg":"ready"`) {
			return -1
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("the daemon is neither ready nor stopped\nstderr: %s", stderr.String())
	return 0
}

// @created-by T016
// @spec FR-019b
func TestVersionEditionLine(t *testing.T) {
	code, stdout, _ := moduleMain(t, nil, "version")
	if code != ExitOK {
		t.Fatalf("exit code = %d", code)
	}
	if want := version.String() + "\nedition: community\n"; stdout != want {
		t.Errorf("stdout = %q, want %q", stdout, want)
	}

	mods := []ext.Module{testModule{name: "alpha"}, testModule{name: "beta"}}
	code, stdout, _ = moduleMain(t, mods, "version")
	if code != ExitOK {
		t.Fatalf("exit code = %d", code)
	}
	if want := version.String() + "\nedition: enterprise (alpha, beta)\n"; stdout != want {
		t.Errorf("stdout = %q, want %q", stdout, want)
	}
}

// @created-by T016
// @spec FR-018
func TestMainWithBuildErrorExitCodes(t *testing.T) {
	badConfig := testModule{name: "cfgmod", reg: func(*ext.Registry) error {
		return &ext.ConfigError{Key: "timer", Problem: "too short"}
	}}
	failing := testModule{name: "failmod", reg: func(*ext.Registry) error { return errors.New("boom") }}
	clash := testModule{name: "clash", reg: func(r *ext.Registry) error {
		r.Command(ext.Command{Name: "status"})
		return nil
	}}
	cases := []struct {
		name string
		mod  ext.Module
		code int
		want string
	}{
		{"config error", badConfig, ExitConfig, `module "cfgmod"`},
		{"other error", failing, ExitFailure, `module "failmod"`},
		{"core name clash", clash, ExitFailure, `command "status" is already registered by core`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			code, _, stderr := moduleMain(t, []ext.Module{c.mod}, "status")
			if code != c.code {
				t.Errorf("exit code = %d, want %d\nstderr: %s", code, c.code, stderr)
			}
			if !strings.Contains(stderr, c.want) {
				t.Errorf("stderr = %q, want it to contain %q", stderr, c.want)
			}
		})
	}
}

// @created-by T016
// @spec FR-026b
func TestModuleBadMigrationStopsStart(t *testing.T) {
	var started atomic.Bool
	bad := testModule{name: "badmod", reg: func(r *ext.Registry) error {
		r.Migrations(*trackOf([]string{"badmod_items"},
			"CREATE TABLE badmod_items(id INTEGER PRIMARY KEY);",
			"THIS IS NOT SQL SECRET-TEXT;"))
		r.OnStart(func(context.Context, ext.Daemon) error { started.Store(true); return nil })
		return nil
	}}
	cfg := moduleCfg(t)
	var stderr bytes.Buffer
	code := runModuleDaemon(t, cfg, moduleHost(t, bad), &stderr, &runHooks{})
	if code != ExitFailure {
		t.Fatalf("exit code = %d, want %d\nstderr: %s", code, ExitFailure, stderr.String())
	}
	if want := `module "badmod" failed at 0002_second.sql`; !strings.Contains(stderr.String(), want) {
		t.Errorf("stderr = %q, want it to contain %q", stderr.String(), want)
	}
	if strings.Contains(stderr.String(), "SECRET-TEXT") {
		t.Errorf("stderr holds the module SQL: %q", stderr.String())
	}
	if started.Load() {
		t.Error("OnStart ran after a failed migration")
	}
}

// @created-by T016
// @spec FR-026b
func TestModuleStartHookFailureStopsStart(t *testing.T) {
	bad := testModule{name: "hookmod", reg: func(r *ext.Registry) error {
		r.OnStart(func(context.Context, ext.Daemon) error {
			return &ext.SafeError{Text: "fixed reason", Err: errors.New("SECRET-TEXT")}
		})
		return nil
	}}
	cfg := moduleCfg(t)
	var stderr bytes.Buffer
	code := runModuleDaemon(t, cfg, moduleHost(t, bad), &stderr, &runHooks{})
	if code != ExitFailure {
		t.Fatalf("exit code = %d, want %d\nstderr: %s", code, ExitFailure, stderr.String())
	}
	if want := `module "hookmod" failed at start hook`; !strings.Contains(stderr.String(), want) {
		t.Errorf("stderr = %q, want it to contain %q", stderr.String(), want)
	}
	log, _ := os.ReadFile(config.LogPath(cfg.DataDir))
	if strings.Contains(string(log), "SECRET-TEXT") || !strings.Contains(string(log), "fixed reason") {
		t.Errorf("log must hold the safe text and not the cause: %s", log)
	}
}

// TestModuleStartWiring runs the real path: config -> daemon -> track -> derived
// kind -> OnStart hook -> write, publish and the module view of the daemon.
//
// @created-by T016
// @spec FR-026b
func TestModuleStartWiring(t *testing.T) {
	var hookDaemon ext.Daemon
	hookErr := make(chan error, 1)
	good := testModule{name: "goodmod", reg: func(r *ext.Registry) error {
		r.Migrations(*trackOf([]string{"goodmod_items"}, "CREATE TABLE goodmod_items(id INTEGER PRIMARY KEY, name TEXT);"))
		r.DerivedKind(ext.DerivedKind{SourceKind: "goodmod_kind", SourceName: "goodmod", CardType: "goodmod-card"})
		r.EventType("goodmod.changed")
		r.OnStart(func(ctx context.Context, d ext.Daemon) error {
			hookDaemon = d
			err := d.Write(ctx, func(tx ext.Tx) error {
				if _, err := tx.ExecContext(ctx, `INSERT INTO goodmod_items(name) VALUES ('one')`); err != nil {
					return err
				}
				_, err := tx.UpsertDerivedCard(ctx, ext.DerivedCard{
					Kind: "goodmod_kind", ExternalID: "x1", Title: "T", Summary: "S", OccurredAt: d.Now(),
				})
				return err
			})
			hookErr <- err
			return err
		})
		return nil
	}}
	cfg := moduleCfg(t)
	var stderr bytes.Buffer
	var st *store.Store
	hooks := &runHooks{afterStart: func(_ *scheduler.Scheduler, s *store.Store) { st = s }}
	if code := runModuleDaemon(t, cfg, moduleHost(t, good), &stderr, hooks); code != -1 {
		t.Fatalf("daemon ended with %d\nstderr: %s", code, stderr.String())
	}
	if err := <-hookErr; err != nil {
		t.Fatalf("OnStart write: %v", err)
	}
	ctx := t.Context()
	if v, err := st.ModuleTrackVersion(ctx, "goodmod"); err != nil || v != 1 {
		t.Errorf("track version = %d, %v; want 1", v, err)
	}

	var n int
	err := hookDaemon.Read(ctx, func(q ext.Queryer) error {
		return q.QueryRowContext(ctx, `SELECT COUNT(*) FROM goodmod_items`).Scan(&n)
	})
	if err != nil || n != 1 {
		t.Errorf("rows = %d, %v; want 1", n, err)
	}
	cards, err := hookDaemon.Cards().Page(ctx, ext.CardPageQuery{Limit: 10})
	if err != nil || len(cards) != 1 || cards[0].Type != "goodmod-card" || cards[0].Title != "T" || cards[0].OccurredAt.IsZero() {
		t.Errorf("cards = %+v, %v", cards, err)
	}
	if scopes, err := hookDaemon.Scope().OfCards(ctx, []int64{cards[0].ID, 9999}); err != nil ||
		scopes[cards[0].ID] != "personal" || scopes[9999] != "personal" {
		t.Errorf("scopes = %v, %v", scopes, err)
	}
	if state, err := hookDaemon.Scope().State(ctx); err != nil || state.Mode != "personal" {
		t.Errorf("scope state = %+v, %v", state, err)
	}
	if hookDaemon.Paused() {
		t.Error("the daemon is paused")
	}
	// A module cannot write a kind that it did not declare.
	err = hookDaemon.Write(ctx, func(tx ext.Tx) error {
		_, err := tx.UpsertDerivedCard(ctx, ext.DerivedCard{Kind: "claude", ExternalID: "x"})
		return err
	})
	if err == nil {
		t.Error("UpsertDerivedCard accepted a kind the module did not declare")
	}
}

// @created-by T016
// @spec FR-026b
func TestDaemonPublishRefusesUndeclaredName(t *testing.T) {
	mod := testModule{name: "pubmod", reg: func(r *ext.Registry) error {
		r.EventType("pubmod.changed")
		return nil
	}}
	host := moduleHost(t, mod)
	var got []apiproto.Event
	deps := exthost.DaemonDeps{Publish: func(e apiproto.Event) { got = append(got, e) }}
	d, ok := host.Daemon("pubmod", deps)
	if !ok {
		t.Fatal("no daemon for the module")
	}
	d.Publish("pubmod.other", map[string]int{"a": 1})
	d.Publish("card.created", nil) // a core name is not the name of the module either
	d.Publish("pubmod.changed", map[string]int{"a": 1})
	if len(got) != 1 || got[0].Name != "pubmod.changed" || string(got[0].Data) != `{"a":1}` {
		t.Errorf("events = %+v", got)
	}
	if _, ok := host.Daemon("missing", deps); ok {
		t.Error("Daemon returned a daemon for an unknown module")
	}
}

// TestStatusEditionFromModules starts the daemon through the real run path and
// reads GET /status: a build with a module is enterprise, a build without one is
// community. The module names reach the status source through apiControl.
//
// @created-by T002
func TestStatusEditionFromModules(t *testing.T) {
	cases := []struct {
		name  string
		mods  []ext.Module
		names []string
		want  string
	}{
		{"no module", nil, nil, apiproto.EditionCommunity},
		{"with a module", []ext.Module{testModule{name: "alpha"}}, []string{"alpha"}, apiproto.EditionEnterprise},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := moduleCfg(t)
			cfg.ConfigPath = filepath.Join(cfg.DataDir, "config.toml")
			cfg.APIPort = loopbackPort(t)
			cfg.ShutdownTimeout = 5 * time.Second
			var stderr bytes.Buffer
			hooks := &runHooks{moduleNames: tc.names}
			if code := runModuleDaemon(t, cfg, moduleHost(t, tc.mods...), &stderr, hooks); code != -1 {
				t.Fatalf("daemon ended with %d\nstderr: %s", code, stderr.String())
			}
			ep, err := apiclient.Discover(apiclient.DiscoverOptions{
				ConfigPath: cfg.ConfigPath, DataDir: cfg.DataDir, Getenv: func(string) string { return "" },
			})
			if err != nil {
				t.Fatalf("Discover: %v", err)
			}
			st, err := apiclient.New(ep).Status(t.Context())
			if err != nil {
				t.Fatalf("Status: %v", err)
			}
			if st.Edition != tc.want {
				t.Errorf("GET /status edition = %q, want %q", st.Edition, tc.want)
			}
		})
	}
}
