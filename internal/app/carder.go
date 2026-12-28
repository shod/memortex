package app

import (
	"context"
	"errors"
	"log/slog"
	"os/exec"
	"strings"
	"time"

	"github.com/shod/memortex/internal/api"
	"github.com/shod/memortex/internal/app/scheduler"
	"github.com/shod/memortex/internal/carder"
	"github.com/shod/memortex/internal/carder/anthropicapi"
	"github.com/shod/memortex/internal/carder/claudecli"
	"github.com/shod/memortex/internal/carder/codexcli"
	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/exthost"
	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/pkg/apiproto"
	"github.com/shod/memortex/pkg/redact"
)

// claudeCommand is the command the claude-cli provider runs. It is a variable
// only so the test binary of this package can point it at a missing command
// (TestMain), which keeps tests from making paid calls. Production code never
// changes it.
//
// @created-by T026
// @modified-by T027
var claudeCommand = "claude"

// codexCommand is the command the codex-cli provider runs. It is a variable for
// the same reason as claudeCommand.
//
// @created-by T010
// @spec FR-001
var codexCommand = "codex"

// carderClock adapts the scheduler clock to carder.Clock. done ends the
// goroutine of a pending After when the daemon stops, so no goroutine outlives
// the carder.
//
// @created-by T026
// @modified-by T027
type carderClock struct {
	c    scheduler.Clock
	done <-chan struct{}
}

// Now returns the wall-clock time of the scheduler clock.
func (a carderClock) Now() time.Time { return a.c.Wall() }

// After returns a channel that gets one value after d, built on the scheduler
// clock ticker.
func (a carderClock) After(d time.Duration) <-chan time.Time {
	out := make(chan time.Time, 1)
	t := a.c.NewTicker(d)
	go func() {
		defer t.Stop()
		select {
		case v := <-t.C():
			out <- v
		case <-a.done:
		}
	}()

	return out
}

// newProvider returns the injected provider of a test, or the claude-cli
// provider. When claude is not in PATH the provider is still returned and its
// Ready reports ErrNotReady.
//
// @created-by T026
func newProvider(cfg config.Config, injected carder.Provider, testCommand string) carder.Provider {
	if injected != nil {
		return injected
	}
	command := claudeCommand
	if testCommand != "" {
		command = testCommand
	}
	if path, err := exec.LookPath(command); err == nil {
		command = path
	}

	return claudecli.New(command, config.LLMWorkDir(cfg.DataDir))
}

// newCodexProvider returns the codex-cli provider. It works in the same LLM
// working folder as claude-cli, which the Codex collector excludes. When codex
// is not in PATH the provider is still returned and its Ready reports
// ErrNotReady.
//
// @created-by T010
// @spec FR-001
func newCodexProvider(cfg config.Config, testCommand string) carder.Provider {
	command := codexCommand
	if testCommand != "" {
		command = testCommand
	}
	if path, err := exec.LookPath(command); err == nil {
		command = path
	}

	return codexcli.New(command, config.LLMWorkDir(cfg.DataDir))
}

// stoppedReasonMax is the longest error text, in runes, that goes into the
// reason of the state stopped.
//
// @created-by T004
const stoppedReasonMax = 200

// safeCarder is the Runner of the carder inside the daemon. A carder failure
// is logged and ends only the carder: the scheduler and the daemon keep
// running. The failure also writes the carder state stopped, so the status shows it.
//
// @created-by T026
// @modified-by T004
type safeCarder struct {
	c   *carder.Carder
	log *slog.Logger
	// st is the store where Run writes the state stopped. A nil st writes nothing.
	//
	// @created-by T004
	st *store.Store
	// run replaces c.Run when it is not nil (a test seam).
	//
	// @created-by T004
	run func(context.Context) error
}

// Run runs the carder. An error of the carder is logged and not returned, so
// the Lifecycle does not stop the daemon because of the carder. An error that
// is not a cancel, while ctx is still alive, also writes the state stopped with
// a bounded reason. A failed write is logged with a fixed message.
//
// @modified-by T004
// @spec 261210-carder-stops-on-invalid-result/Requirement-4
// @spec 261210-carder-stops-on-invalid-result/Requirement-5
func (s safeCarder) Run(ctx context.Context) error {
	run := s.run
	if run == nil {
		run = s.c.Run
	}
	err := run(ctx)
	if err == nil || errors.Is(err, context.Canceled) {
		return nil
	}
	s.log.Error("carder stopped", "error", redact.Default().Redact(err.Error()).Text)
	if s.st == nil || ctx.Err() != nil {
		return nil
	}
	state := store.CarderState{State: apiproto.CarderStopped, Reason: stoppedReason(err), UpdatedAt: time.Now()}
	if werr := s.st.SetCarderState(ctx, state); werr != nil {
		s.log.Error("carder state stopped was not written")
	}

	return nil
}

// stoppedReason returns the reason text of the state stopped: a fixed prefix and
// the error text, masked by pkg/redact and cut to stoppedReasonMax runes. The
// error can hold collected text, and the reason goes to the database.
//
// @created-by T004
func stoppedReason(err error) string {
	text := []rune(redact.Default().Redact(err.Error()).Text)
	if len(text) > stoppedReasonMax {
		text = text[:stoppedReasonMax]
	}

	return "carder stopped: " + string(text)
}

// Wait waits for the carder to end.
func (s safeCarder) Wait(timeout time.Duration) bool { return s.c.Wait(timeout) }

// Wake ends the idle wait of the carder, so it sees a pause, a resume or a
// settings change at once.
//
// @created-by T057
// @spec FR-021
func (s safeCarder) Wake() { s.c.Wake() }

// wakingSettings returns a settings writer that calls wake after a successful
// write of a key that the carder reads: llm.* and budget.*. So a new provider
// or a new limit applies at once, not after the idle wait. The panel saves
// through the API, so it takes this path too. wake must not block. Without a
// writer or without a carder it returns w as it is.
//
// @spec 043-codex-cli-provider/FR-010
func wakingSettings(w api.SettingsWriter, wake func()) api.SettingsWriter {
	if w == nil || wake == nil {
		return w
	}
	return carderSettings{w: w, wake: wake}
}

// carderSettings is the writer of wakingSettings.
type carderSettings struct {
	w    api.SettingsWriter
	wake func()
}

// SetSettings writes the values, then wakes the carder when one of them is its own.
func (s carderSettings) SetSettings(ctx context.Context, values map[string]string) error {
	if err := s.w.SetSettings(ctx, values); err != nil {
		return err
	}
	for key := range values {
		if strings.HasPrefix(key, "llm.") || strings.HasPrefix(key, "budget.") {
			s.wake()
			break
		}
	}
	return nil
}

// providerDeps registers the real providers by their llm.provider name. An
// injected provider of a test replaces them (see buildCarderRunner).
//
// @created-by T048
// @modified-by T010
// @spec FR-014, FR-020
func providerDeps(cfg config.Config, claudeTestCommand, codexTestCommand string, logger *slog.Logger) carder.Deps {
	return carder.Deps{Factories: map[string]carder.Factory{
		"claude-cli":    func() carder.Provider { return newProvider(cfg, nil, claudeTestCommand) },
		"anthropic-api": func() carder.Provider { return anthropicapi.New(anthropicapi.WithLogger(logger)) },
		"codex-cli":     func() carder.Provider { return newCodexProvider(cfg, codexTestCommand) },
	}}
}

// providerDeps returns the real providers with the test commands of the hooks.
// The carder and the contradiction check both use it, so they cannot differ.
//
// @created-by T010
// @spec FR-001
func (h *runHooks) providerDeps(cfg config.Config, logger *slog.Logger) carder.Deps {
	return providerDeps(cfg, h.claudeCommand, h.codexCommand, logger)
}

// buildCarderRunner builds the carder Runner. The carder always runs: a
// provider that is not ready (for example claude is not installed) gives the
// state not_ready and one error record, and the carder checks it again at every
// pass. The log has no segment or card text. The provider p comes from the
// caller (newProvider), so the contradiction check shares it. The segments of a
// source kind that is off in the config wait in the queue.
//
// @created-by T026
// @modified-by T048
// @modified-by T036
// @modified-by T057
// @modified-by T021
// @modified-by T018
// @modified-by T022
// @modified-by T011
// @modified-by T004
// @modified-by T010
// @spec FR-001, FR-017, FR-020, FR-021
// @spec 010-obsidian-export/FR-013
// @spec 042-agent-collector-switch/FR-004, 042-agent-collector-switch/SC-002
func buildCarderRunner(ctx context.Context, st *store.Store, p carder.Provider, cfg config.Config, logger *slog.Logger, hooks *runHooks, hub *api.Hub, paused func() bool, wakeExport func(), profile carder.ProfileFunc, modHooks *exthost.Hooks) Runner {
	opts := []carder.Option{
		carder.WithClock(newCarderClock(scheduler.RealClock(), ctx.Done())), carder.WithLogger(logger),
		carder.WithEmitter(moduleCardEmitter(ctx, carderEmitter(logger, hub, wakeExport), modHooks)), carder.WithPaused(paused),
		carder.WithSkipSourceKinds(cfg.Collectors.OffKinds()...),
	}
	// Without a bundle the profile func stays unset and the carder uses the default profile.
	if profile != nil {
		opts = append(opts, carder.WithProfile(profile))
	}
	if hooks.provider == nil {
		opts = append(opts, carder.WithDeps(hooks.providerDeps(cfg, logger)))
	}

	return safeCarder{c: carder.New(st, p, opts...), log: logger, st: st}
}

// newCarderClock returns the carder clock built on a scheduler clock.
//
// @created-by T026
func newCarderClock(c scheduler.Clock, done <-chan struct{}) carder.Clock {
	return carderClock{c: c, done: done}
}

// carderEmitter returns the carder emitter that writes the log record and
// publishes the event to the hub (FR-031). The log gets only the allow-listed
// keys; the hub event carries all attrs of the contract.
//
// A card.created event also calls wakeExport (when not nil). In the daemon it
// wakes the Obsidian export Runner, the exchange Runner and the contradiction
// Runner (wakeContradict, T018), so each starts its quiet time. This does not
// depend on the hub, so it works with the API off.
//
// @created-by T036
// @modified-by T021
// @modified-by T018
// @spec FR-031
// @spec 010-obsidian-export/FR-013
func carderEmitter(logger *slog.Logger, hub *api.Hub, wakeExport func()) carder.Emitter {
	logEm := logEmitter(logger)
	return func(name string, attrs map[string]any) {
		logEm(name, attrs)
		publishEvent(hub, name, attrs)
		if name == apiproto.EventCardCreated && wakeExport != nil {
			wakeExport()
		}
	}
}

// moduleCardEmitter wraps the carder emitter. After a card.created event it calls the
// OnCardsStored hooks of the modules with the id of the new card. The carder emits the event
// after the cards are committed. A nil modHooks returns the emitter as it is.
//
// @created-by T024
// @spec FR-026c
func moduleCardEmitter(ctx context.Context, next carder.Emitter, modHooks *exthost.Hooks) carder.Emitter {
	if modHooks == nil {
		return next
	}
	return func(name string, attrs map[string]any) {
		next(name, attrs)
		if name != apiproto.EventCardCreated {
			return
		}
		if id, ok := attrs["card_id"].(int64); ok {
			modHooks.CardsStored(ctx, []int64{id})
		}
	}
}

// logSafeKeys is the allow-list of event attributes that logEmitter writes.
//
// @created-by T035
// @spec 002-daemon-runtime/FR-026
var logSafeKeys = []string{"card_id", "limit", "resume_at"}

// logEmitter returns the carder emitter that writes an info log record per
// event (research R12). Only the keys of logSafeKeys reach the log: the event
// attrs also hold the title, project and type of a card (FR-031), which must
// stay out of the log (002-daemon-runtime FR-026).
//
// @created-by T037
// @modified-by T035
// @spec FR-031
// @spec 002-daemon-runtime/FR-026
func logEmitter(logger *slog.Logger) carder.Emitter {
	return func(name string, attrs map[string]any) {
		args := make([]any, 0, 2*len(logSafeKeys))
		for _, k := range logSafeKeys {
			if v, ok := attrs[k]; ok {
				args = append(args, k, v)
			}
		}
		logger.Info(name, args...)
	}
}
