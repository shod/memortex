// Package example is the example memortex module. It uses only the public packages
// of the core (ext, pkg), as a third-party module does.
package example

import (
	"context"
	"embed"
	"encoding/json"
	"net/http"
	"sync/atomic"

	"github.com/shod/memortex/ext"
)

// migrationFiles holds the SQL steps of the migration track.
//
//go:embed migrations/*.sql
var migrationFiles embed.FS

// moduleName is the name of the module.
const moduleName = "example"

// module is the example module.
//
// @created-by T018
type module struct {
	// daemon is the daemon view that OnStart stores; the route handlers use it.
	//
	// @created-by T020
	daemon atomic.Pointer[daemonRef]

	// scopeCalls counts the runs of the scope hook. Tests read it.
	//
	// @created-by T028
	scopeCalls atomic.Int64
	// failScope makes the scope hook return an error. Tests set it.
	//
	// @created-by T028
	failScope atomic.Bool

	// bundle records the loads of the bundle section. Tests read it.
	//
	// @created-by T031
	bundle bundleLog
}

// moduleConfig is the config table [modules.example]. The core key `enabled` is not part of it.
//
// @created-by T030
type moduleConfig struct {
	// Limit is the default number of cards of example_cards and `example cards` (1-100).
	//
	// @created-by T030
	Limit int `json:"limit"`
}

// readConfig reads and checks [modules.example]. An unknown key or a limit out of range
// gives an *ext.ConfigError that names the key.
//
// @created-by T030
func readConfig(c ext.Config) (moduleConfig, error) {
	cfg := moduleConfig{Limit: defaultCardsLimit}
	if err := c.Decode(&cfg); err != nil {
		return moduleConfig{}, err
	}
	if cfg.Limit < 1 || cfg.Limit > maxCardsLimit {
		return moduleConfig{}, &ext.ConfigError{Key: "limit", Problem: "must be 1-100"}
	}
	return cfg, nil
}

// daemonRef holds the daemon view of the module.
//
// @created-by T020
type daemonRef struct{ d ext.Daemon }

// New returns the example module.
//
// @created-by T018
// @modified-by T020
func New() ext.Module { return &module{} }

// Name returns the module name.
//
// @created-by T018
func (*module) Name() string { return moduleName }

// Register adds the items of the module to the registry.
//
// @created-by T018
// @modified-by T019
// @modified-by T020
// @modified-by T021
// @modified-by T022
// @modified-by T023
// @modified-by T024
// @modified-by T025
// @modified-by T026
// @modified-by T027
// @modified-by T028
// @modified-by T029
// @modified-by T030
// @modified-by T031
func (m *module) Register(r *ext.Registry) error {
	cfg, err := readConfig(r.Config())
	if err != nil {
		return err
	}
	r.Migrations(ext.MigrationTrack{FS: migrationFiles, Dir: "migrations", Tables: []string{"example_notes"}})
	r.OnStart(func(_ context.Context, d ext.Daemon) error {
		m.daemon.Store(&daemonRef{d: d})
		return nil
	})
	r.Route(ext.Route{Method: http.MethodPost, Pattern: "/example/notes", Handler: http.HandlerFunc(m.addNote)})
	r.Route(ext.Route{Method: http.MethodGet, Pattern: "/example/notes", Handler: http.HandlerFunc(m.listNotes)})
	r.Tool(ext.Tool{
		Name:        "example_count",
		Description: "Count the notes of the example module. " + scopeDescription,
		InputSchema: json.RawMessage(countSchema),
		Handler:     countTool,
	})
	r.Tool(ext.Tool{
		Name:        "example_add",
		Description: "Add a note to a card. The daemon must run.",
		InputSchema: json.RawMessage(addSchema),
		Write:       true,
		Handler:     addTool,
	})
	r.Tool(ext.Tool{
		Name:        "example_cards",
		Description: "List the oldest cards by update time, with their project and entities, and the notes with the project of their card.",
		InputSchema: json.RawMessage(cardsSchema),
		Handler:     cardsTool(cfg.Limit),
	})
	r.Command(exampleCommand(cfg.Limit))
	r.EventType(addedEvent)
	r.EventType(sweepEvent)
	r.Job(sweepJob())
	r.EventType(cardsEvent)
	r.OnCardsStored(m.onCardsStored)
	r.OnNoteStored(m.onNoteStored)
	r.DerivedKind(ext.DerivedKind{SourceKind: "example", SourceName: "examples", CardType: "example"})
	r.OnScopeApply(m.onScopeApply)
	r.Status(ext.Status{Lines: statusLines, JSON: statusJSON})
	r.BundleSection(ext.BundleSection{Folder: bundleFolder, Load: m.bundle.onBundleLoad})
	return nil
}
