package config

import "sort"

// ModuleTable returns the table [modules.<name>] of the config, or nil when
// the file has none. The caller must not change the map.
//
// @created-by T015
// @spec FR-018
func (cfg Config) ModuleTable(name string) map[string]any {
	return cfg.Modules[name]
}

// LegacyTable returns the old top-level table `name` (today only "cases") as a free map, or
// nil when the file has none. The caller must not change the map.
//
// @created-by T051
func (cfg Config) LegacyTable(name string) map[string]any {
	return cfg.Legacy[name]
}

// applyModuleTables keeps the module tables in f and checks the one core key,
// `enabled`: it must be a bool. A bad value fails the load with an *Error at
// the key position, like any other core type error. No message holds a value,
// because a value can be a secret.
//
// @created-by T015
// @spec FR-018
func applyModuleTables(path string, data []byte, tables map[string]map[string]any, f *File) error {
	if len(tables) == 0 {
		return nil
	}
	names := make([]string, 0, len(tables))
	for name := range tables {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		value, set := tables[name]["enabled"]
		if !set {
			continue
		}
		if _, ok := value.(bool); !ok {
			line, col := tableKeyPosition(data, "modules."+name, "enabled")
			return &Error{Path: path, Line: line, Column: col, Msg: "modules." + name + ".enabled: must be true or false"}
		}
	}
	f.modules = tables
	return nil
}
