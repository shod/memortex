package ext

import (
	"context"
	"fmt"
	"regexp"
	"slices"
)

var moduleNameRE = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)

// Module is an extension that the host builds into the daemon, the CLI and the
// MCP process.
//
// @created-by T009
type Module interface {
	// Name returns the module name: [a-z][a-z0-9_]*.
	Name() string
	// Register declares the items of the module. It does no I/O.
	Register(r *Registry) error
}

// Registry collects the items of one module. It only stores them; the host
// reads them with Items and runs the start checks.
//
// @created-by T009
type Registry struct {
	items RegistryItems
	cfg   Config
}

// RegistryItems is a read-only copy of everything a module registered.
//
// @created-by T009
type RegistryItems struct {
	Module         string
	LegacyConfigs  []string
	Tools          []Tool
	Routes         []Route
	Commands       []Command
	Jobs           []Job
	Migrations     *MigrationTrack
	DerivedKinds   []DerivedKind
	BundleSections []BundleSection
	EventTypes     []string
	Status         *Status
	OnStart        []func(ctx context.Context, d Daemon) error
	OnCardsStored  []func(ctx context.Context, e CardsStored)
	OnNoteStored   []func(ctx context.Context, e NoteStored)
	OnScopeApply   []func(ctx context.Context, tx Tx, c ScopeChange) error
}

// NewRegistry creates the registry of the module `module`. It fails when the
// name does not match [a-z][a-z0-9_]*. A nil cfg means an enabled module with
// no keys. The host calls it; a module gets the registry in Register.
//
// @created-by T009
func NewRegistry(module string, cfg Config) (*Registry, error) {
	if !moduleNameRE.MatchString(module) {
		return nil, &ConfigError{Key: "name", Problem: fmt.Sprintf("module name %q must match [a-z][a-z0-9_]*", module)}
	}
	if cfg == nil {
		cfg = emptyConfig{}
	}
	return &Registry{items: RegistryItems{Module: module}, cfg: cfg}, nil
}

// Config returns the [modules.<name>] config of this module.
//
// @created-by T009
func (r *Registry) Config() Config { return r.cfg }

// LegacyConfig asks the host to also read an old top-level config table. The module reads it
// with Config().Legacy(table).
//
// @created-by T009
// @modified-by T051
func (r *Registry) LegacyConfig(table string) {
	r.items.LegacyConfigs = append(r.items.LegacyConfigs, table)
	if d, ok := r.cfg.(legacyDeclarer); ok {
		d.declareLegacy(table)
	}
}

// Tool registers an MCP tool.
//
// @created-by T009
func (r *Registry) Tool(t Tool) { r.items.Tools = append(r.items.Tools, t) }

// Route registers an HTTP route.
//
// @created-by T009
func (r *Registry) Route(rt Route) { r.items.Routes = append(r.items.Routes, rt) }

// Command registers a CLI command.
//
// @created-by T009
func (r *Registry) Command(c Command) { r.items.Commands = append(r.items.Commands, c) }

// Job registers a background job.
//
// @created-by T009
func (r *Registry) Job(j Job) { r.items.Jobs = append(r.items.Jobs, j) }

// Migrations registers the migration track. A module has one track.
//
// @created-by T009
func (r *Registry) Migrations(t MigrationTrack) { r.items.Migrations = &t }

// DerivedKind registers a kind of derived card.
//
// @created-by T009
func (r *Registry) DerivedKind(k DerivedKind) {
	r.items.DerivedKinds = append(r.items.DerivedKinds, k)
}

// BundleSection registers a bundle folder.
//
// @created-by T009
func (r *Registry) BundleSection(s BundleSection) {
	r.items.BundleSections = append(r.items.BundleSections, s)
}

// EventType registers the name of an event that the module publishes.
//
// @created-by T009
func (r *Registry) EventType(name string) {
	r.items.EventTypes = append(r.items.EventTypes, name)
}

// Status registers the status functions. A module has one.
//
// @created-by T009
func (r *Registry) Status(s Status) { r.items.Status = &s }

// OnStart registers a start hook. It runs after all migrations and before the
// jobs start. An error stops the daemon.
//
// @created-by T009
func (r *Registry) OnStart(fn func(ctx context.Context, d Daemon) error) {
	r.items.OnStart = append(r.items.OnStart, fn)
}

// OnCardsStored registers a hook that runs after cards are committed.
//
// @created-by T009
func (r *Registry) OnCardsStored(fn func(ctx context.Context, e CardsStored)) {
	r.items.OnCardsStored = append(r.items.OnCardsStored, fn)
}

// OnNoteStored registers a hook that runs after a note is committed.
//
// @created-by T009
func (r *Registry) OnNoteStored(fn func(ctx context.Context, e NoteStored)) {
	r.items.OnNoteStored = append(r.items.OnNoteStored, fn)
}

// OnScopeApply registers a hook that runs inside the core scope transaction. It runs after the
// core item, segment and card steps, so it sees the new card scope. The core steps run again
// after the hook. An error rolls the scope change back.
//
// @created-by T009
func (r *Registry) OnScopeApply(fn func(ctx context.Context, tx Tx, c ScopeChange) error) {
	r.items.OnScopeApply = append(r.items.OnScopeApply, fn)
}

// Items returns a copy of the registered items for the host. Changing the
// slices of the copy does not change the registry.
//
// @created-by T009
func (r *Registry) Items() RegistryItems {
	it := r.items
	it.LegacyConfigs = slices.Clone(it.LegacyConfigs)
	it.Tools = slices.Clone(it.Tools)
	it.Routes = slices.Clone(it.Routes)
	it.Commands = slices.Clone(it.Commands)
	it.Jobs = slices.Clone(it.Jobs)
	it.DerivedKinds = slices.Clone(it.DerivedKinds)
	it.BundleSections = slices.Clone(it.BundleSections)
	it.EventTypes = slices.Clone(it.EventTypes)
	it.OnStart = slices.Clone(it.OnStart)
	it.OnCardsStored = slices.Clone(it.OnCardsStored)
	it.OnNoteStored = slices.Clone(it.OnNoteStored)
	it.OnScopeApply = slices.Clone(it.OnScopeApply)
	return it
}
