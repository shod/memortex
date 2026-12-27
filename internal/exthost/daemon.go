package exthost

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"github.com/shod/memortex/ext"
	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/pkg/apiproto"
)

// DaemonDeps are the parts of the running daemon that a module sees through
// ext.Daemon. The app fills them; a nil function has a safe default.
//
// @created-by T016
type DaemonDeps struct {
	// Store is the daemon store (ReadWrite).
	Store *store.Store
	// Publish sends an event to the event stream (the API hub). Nil drops the event.
	Publish func(apiproto.Event)
	// Paused reports the pause state. Nil means not paused.
	Paused func() bool
	// Now is the daemon clock. Nil means time.Now.
	Now func() time.Time
	// Logger is the daemon logger. Nil means a logger that drops everything.
	Logger *slog.Logger
	// Wake asks the named job of a module to run one more pass. Nil means Host.WakeJob.
	Wake func(module, job string)
	// Scope is the scope state of the instance.
	Scope ext.ScopeState
}

// moduleDaemon is the ext.Daemon of one module.
type moduleDaemon struct {
	module string
	items  ext.RegistryItems
	cfg    ext.Config
	deps   DaemonDeps
}

// Daemon returns the ext.Daemon of the enabled module `module`. The second
// value is false when no such module is enabled.
//
// @created-by T016
// @modified-by T023
// @spec FR-026b
func (h *Host) Daemon(module string, deps DaemonDeps) (ext.Daemon, bool) {
	for _, it := range h.modules {
		if it.Module != module {
			continue
		}
		if deps.Now == nil {
			deps.Now = time.Now
		}
		if deps.Logger == nil {
			deps.Logger = slog.New(slog.DiscardHandler)
		}
		if deps.Wake == nil {
			deps.Wake = h.WakeJob
		}
		return &moduleDaemon{module: module, items: it, cfg: h.configs[module], deps: deps}, true
	}
	return nil, false
}

// Write runs fn in one transaction on the daemon write connection.
func (d *moduleDaemon) Write(ctx context.Context, fn func(tx ext.Tx) error) error {
	return d.deps.Store.WithTx(ctx, func(tx *sql.Tx) error {
		return fn(&txAdapter{d: d, tx: tx})
	})
}

// Read runs fn with a read-only query handle.
func (d *moduleDaemon) Read(_ context.Context, fn func(q ext.Queryer) error) error {
	return fn(d.deps.Store.Reader())
}

// Cards returns the card reader.
func (d *moduleDaemon) Cards() ext.CardReader { return cardReader{st: d.deps.Store} }

// Scope returns the scope reader.
func (d *moduleDaemon) Scope() ext.ScopeReader {
	return scopeReader{st: d.deps.Store, state: d.deps.Scope}
}

// Publish sends an event. A name that the module did not declare is dropped
// and logged with a fixed message; the event name is not logged.
func (d *moduleDaemon) Publish(name string, data any) {
	if !slices.Contains(d.items.EventTypes, name) {
		d.deps.Logger.Warn("module event refused: name not declared", "module", d.module)
		return
	}
	if d.deps.Publish == nil {
		return
	}
	raw, err := json.Marshal(data)
	if err != nil {
		d.deps.Logger.Warn("module event dropped: data cannot be encoded", "module", d.module)
		return
	}
	d.deps.Publish(apiproto.Event{Name: name, Data: raw})
}

// Wake asks a job of this module to run one more pass. An unknown job is ignored.
func (d *moduleDaemon) Wake(job string) {
	if d.deps.Wake == nil {
		return
	}
	for _, j := range d.items.Jobs {
		if j.Name == job {
			d.deps.Wake(d.module, job)
			return
		}
	}
}

// Paused reports whether the daemon is paused.
func (d *moduleDaemon) Paused() bool { return d.deps.Paused != nil && d.deps.Paused() }

// Now returns the time of the daemon clock.
func (d *moduleDaemon) Now() time.Time { return d.deps.Now() }

// Logger returns the daemon logger.
func (d *moduleDaemon) Logger() *slog.Logger { return d.deps.Logger.With("module", d.module) }

// Config returns the config of the module.
func (d *moduleDaemon) Config() ext.Config { return d.cfg }

// scopeReader is the ext.ScopeReader over the store.
type scopeReader struct {
	st    *store.Store
	state ext.ScopeState
}

// State returns the scope state of the instance.
func (r scopeReader) State(context.Context) (ext.ScopeState, error) { return r.state, nil }

// OfCards returns the scope of each card id.
func (r scopeReader) OfCards(ctx context.Context, ids []int64) (map[int64]string, error) {
	return r.st.CardScopes(ctx, ids)
}

// DerivedKinds returns the derived kinds of all enabled modules.
//
// @created-by T016
func (h *Host) DerivedKinds() []store.DerivedKind {
	var out []store.DerivedKind
	for _, it := range h.modules {
		for _, k := range it.DerivedKinds {
			out = append(out, store.DerivedKind{SourceKind: k.SourceKind, SourceName: k.SourceName, CardType: k.CardType})
		}
	}
	return out
}

// DerivedSourceKinds returns the source kinds of the derived kinds of all enabled modules. A nil
// host has none. The status and the source list mark a source of such a kind as internal, because
// the module fills it and no collector syncs it.
func (h *Host) DerivedSourceKinds() []string {
	if h == nil {
		return nil
	}
	var out []string
	for _, it := range h.modules {
		for _, k := range it.DerivedKinds {
			out = append(out, k.SourceKind)
		}
	}
	return out
}

// StartError is a fixed start failure of a module. Its text names the module
// and the step; it holds no text of the module or of the database.
//
// @created-by T016
type StartError struct {
	Module string
	// Step is the file name of the failed migration step, or the name of the
	// start phase ("start hook", "derived kinds").
	Step string
}

// Error returns the fixed message.
func (e *StartError) Error() string {
	return fmt.Sprintf("module %q failed at %s; see the daemon log", e.Module, e.Step)
}

// Prepare applies the migration track of each enabled module, registers the
// derived kinds and calls each OnStart hook. It runs after store.Open and
// before the runner group starts. The first failure stops it with a *StartError.
// The cause goes to the log, not to the error text. A cancelled ctx returns its error.
//
// @created-by T016
// @spec FR-026b
func (h *Host) Prepare(ctx context.Context, deps DaemonDeps) error {
	log := deps.Logger
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	tracks, err := h.Tracks()
	if err != nil {
		return err
	}
	for _, t := range tracks {
		if err := deps.Store.ApplyModuleTrack(ctx, t); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			log.Error("module migration failed", "module", t.Name, "error", err.Error())
			return &StartError{Module: t.Name, Step: failedStep(ctx, deps.Store, t)}
		}
	}
	if err := deps.Store.RegisterDerivedKinds(h.DerivedKinds()); err != nil {
		log.Error("module derived kinds refused", "error", err.Error())
		return &StartError{Module: h.firstWithKinds(), Step: "derived kinds"}
	}
	for _, it := range h.modules {
		d, _ := h.Daemon(it.Module, deps)
		for _, fn := range it.OnStart {
			if err := fn(ctx, d); err != nil {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				text, _ := ext.SafeText(err)
				log.Error("module start hook failed", "module", it.Module, "reason", text)
				return &StartError{Module: it.Module, Step: "start hook"}
			}
		}
	}
	return nil
}

// failedStep names the step after the last applied one.
func failedStep(ctx context.Context, st *store.Store, t store.ModuleTrack) string {
	v, err := st.ModuleTrackVersion(context.WithoutCancel(ctx), t.Name)
	if err != nil || v >= len(t.Steps) {
		return "migration"
	}
	return t.Steps[v].Name
}

// firstWithKinds returns the first module that declares a derived kind.
func (h *Host) firstWithKinds() string {
	for _, it := range h.modules {
		if len(it.DerivedKinds) > 0 {
			return it.Module
		}
	}
	return "unknown"
}
