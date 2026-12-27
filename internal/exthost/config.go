package exthost

import (
	"sort"

	"github.com/shod/memortex/internal/config"
)

// UnknownTables returns the names of the config tables [modules.<name>] that no module of
// this build owns, sorted. A table of a disabled module is not unknown: the module is in the
// build. The strict decode of the keys of a table lives in ext.NewConfig, because the module
// calls it from Register.
//
// @created-by T030
// @spec FR-018
func UnknownTables(cfg config.Config, moduleNames []string) []string {
	known := make(map[string]bool, len(moduleNames))
	for _, n := range moduleNames {
		known[n] = true
	}
	var out []string
	for name := range cfg.Modules {
		if !known[name] {
			out = append(out, name)
		}
	}
	sort.Strings(out)
	return out
}

// UnknownTableWarning returns the one-line warning for a table that no module owns. The name
// comes from the config of the user; the text has no value.
//
// @created-by T030
// @spec FR-018
func UnknownTableWarning(name string) string {
	return "modules." + name + ": this build has no module \"" + name + "\"; the table is skipped"
}

// legacyOwners names the module that owns an old top-level config table. The warning of a
// skipped table names it, so the user knows which build to use.
var legacyOwners = map[string]string{"cases": "workflows"}

// UnknownLegacyTables returns the names of the old top-level config tables (cfg.Legacy) that no
// enabled module of host declared with Registry.LegacyConfig, sorted. A nil host declares none.
//
// @created-by T052
func UnknownLegacyTables(cfg config.Config, host *Host) []string {
	declared := map[string]bool{}
	if host != nil {
		for _, m := range host.modules {
			for _, t := range m.LegacyConfigs {
				declared[t] = true
			}
		}
	}
	var out []string
	for name := range cfg.Legacy {
		if !declared[name] {
			out = append(out, name)
		}
	}
	sort.Strings(out)
	return out
}

// UnknownLegacyWarning returns the one-line warning for an old top-level table that no module
// declared, for example `cases: this build has no module "workflows"; the table is skipped`.
// The text has no value.
//
// @created-by T052
func UnknownLegacyWarning(name string) string {
	owner, ok := legacyOwners[name]
	if !ok {
		owner = name
	}
	return name + ": this build has no module \"" + owner + "\"; the table is skipped"
}
