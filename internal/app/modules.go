package app

import (
	"errors"
	"log/slog"

	"github.com/shod/memortex/ext"
	"github.com/shod/memortex/internal/api"
	"github.com/shod/memortex/internal/bundle"
	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/exthost"
	"github.com/shod/memortex/internal/mcpserver"
	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/pkg/apiproto"
	"github.com/shod/memortex/pkg/redact"
)

// coreNames lists the names that the core owns, for the start checks of the
// modules (FR-018). Commands and event types come from the real core lists.
// Tools come from a server with no module (T020). Routes come from the core route table of the
// API server (T021). Bundle folders come from the folder list of internal/bundle.
//
// The module event types are not core names any more: the module "workflows" declares them (T052).
//
// Tables, source kinds and card types come from the store, so a clash is found by
// every command and not only at daemon start. The core tables are read from the
// embedded migrations; a failure there is a build bug, so it panics.
//
// @created-by T016
// @modified-by T020
// @modified-by T021
// @modified-by T031
// @spec FR-018
func coreNames(cmds []command) exthost.CoreNames {
	tables, err := store.CoreTables()
	if err != nil {
		panic("memortex: core schema is not readable: " + err.Error())
	}
	names := exthost.CoreNames{
		Tools:         mcpserver.New(nil, "", "").ToolNames(),
		Tables:        tables,
		BundleFolders: bundle.CoreFolders(),
		SourceKinds:   store.CoreSourceKinds(),
		CardTypes:     store.CoreCardTypes(),
		EventTypes: []string{
			apiproto.EventHello, apiproto.EventSyncStarted, apiproto.EventSyncFinished,
			apiproto.EventSegmentQueued, apiproto.EventCardCreated, apiproto.EventBudgetExhausted,
			apiproto.EventFormatWarning, apiproto.EventRetentionWarning, apiproto.EventDropped,
			apiproto.EventFeedbackRecorded, apiproto.EventQualityBuilt,
		},
	}
	for _, r := range api.CoreRoutes() {
		names.Routes = append(names.Routes, exthost.RouteName{Method: r.Method, Pattern: r.Pattern})
	}
	for _, c := range cmds {
		names.Commands = append(names.Commands, c.name)
	}
	return names
}

// moduleBuildExit maps a host build error to an exit code: a config error of a
// module is ExitConfig, any other error is ExitFailure.
//
// @created-by T016
func moduleBuildExit(err error) int {
	var ce *ext.ConfigError
	if errors.As(err, &ce) {
		return ExitConfig
	}
	return ExitFailure
}

// moduleBuildMessage returns the text for a host build error. The build error
// holds names only (module, item, owner), never a config value.
//
// @created-by T016
func moduleBuildMessage(err error) string { return err.Error() }

// moduleScopeState maps the instance mode of the config to the scope state that
// a module sees.
//
// @created-by T016
func moduleScopeState(cfg config.Config) ext.ScopeState {
	if isTeamOnly(cfg) {
		return ext.ScopeState{Mode: "team"}
	}
	return ext.ScopeState{Mode: "personal"}
}

// moduleProblemTexts returns one warning for each table [modules.<name>] that no module of
// this build owns, and one for each old top-level table that no module declared. The warning
// holds the module name only, never a value.
//
// @created-by T030
// @modified-by T052
// @spec FR-018
func moduleProblemTexts(cfg config.Config, moduleNames []string, host *exthost.Host) []string {
	var out []string
	for _, name := range exthost.UnknownTables(cfg, moduleNames) {
		out = append(out, oneLineText(redact.Secrets().Redact(exthost.UnknownTableWarning(name)).Text))
	}
	// An old top-level table (today [cases]) that no module declared is skipped too (T052).
	for _, name := range exthost.UnknownLegacyTables(cfg, host) {
		out = append(out, oneLineText(redact.Secrets().Redact(exthost.UnknownLegacyWarning(name)).Text))
	}
	return out
}

// logModuleProblems logs each module table warning once, at the start of the daemon.
//
// @created-by T030
// @spec FR-018
func logModuleProblems(logger *slog.Logger, cfg config.Config, moduleNames []string, host *exthost.Host) {
	for _, text := range moduleProblemTexts(cfg, moduleNames, host) {
		logger.Warn("module config problem; the table is skipped", "problem", text)
	}
}

// moduleRoutes lists the routes of the enabled modules for the API mux. The core middleware
// wraps them like the core routes. A nil host gives no route.
//
// @created-by T020
// @spec FR-008
func moduleRoutes(host *exthost.Host) []api.Route {
	if host == nil {
		return nil
	}
	var out []api.Route
	for _, it := range host.Modules() {
		for _, r := range it.Routes {
			out = append(out, api.Route{Method: r.Method, Pattern: r.Pattern, Handler: r.Handler})
		}
	}
	return out
}
