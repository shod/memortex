package ext

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// Config is the config table [modules.<name>] of one module.
//
// @created-by T009
type Config interface {
	// Decode reads the module keys into v (a pointer to a struct). An unknown
	// key gives a *ConfigError.
	Decode(v any) error
	// Enabled reports the core key `enabled`. The default is true.
	Enabled() bool
	// Legacy returns the old top-level table that the module declared with
	// Registry.LegacyConfig, or nil when the file has none or the module did not
	// declare it. The caller must not change the map.
	Legacy(table string) map[string]any
}

// ConfigError is a wrong module config. The host maps it to ExitConfig.
//
// @created-by T009
type ConfigError struct {
	// Key is the name of the bad key. It never holds a value.
	Key string
	// Problem is a fixed text that tells what is wrong.
	Problem string
}

// Error returns the key name and the problem.
//
// @created-by T009
func (e *ConfigError) Error() string {
	if e.Key == "" {
		return "config: " + e.Problem
	}
	return fmt.Sprintf("config: %s: %s", e.Key, e.Problem)
}

// SafeError is an error whose text is safe to write to a log. The core logs
// only the text of a SafeError that a job or hook returns.
//
// @created-by T009
type SafeError struct {
	// Text is the fixed message. It must not hold collected data.
	Text string
	// Err is the cause. It is not logged.
	Err error
}

// Error returns the safe text.
//
// @created-by T009
func (e *SafeError) Error() string { return e.Text }

// Unwrap returns the cause.
//
// @created-by T009
func (e *SafeError) Unwrap() error { return e.Err }

// SafeText returns the text of a SafeError in the chain of err.
//
// @created-by T009
func SafeText(err error) (string, bool) {
	var se *SafeError
	if errors.As(err, &se) {
		return se.Text, true
	}
	return "", false
}

// emptyConfig is the config of a module with no table: enabled, no keys.
type emptyConfig struct{}

func (emptyConfig) Decode(any) error { return nil }
func (emptyConfig) Enabled() bool    { return true }

func (emptyConfig) Legacy(string) map[string]any { return nil }

// NewConfig returns the Config of a module from its decoded table
// [modules.<name>]. A nil table is an enabled module with no keys. The host
// calls it; the API is experimental v0.
//
// @created-by T016
func NewConfig(table map[string]any) Config {
	if table == nil {
		return emptyConfig{}
	}
	return &tableConfig{table: table}
}

// NewConfigWithLegacy is NewConfig with a reader of the old top-level tables. A module gets a
// table of it only after Registry.LegacyConfig declared the table; the config of a module with
// no table [modules.<name>] still serves the old tables. A nil legacy reader is NewConfig. The
// host calls it; the API is experimental v0.
//
// @created-by T051
func NewConfigWithLegacy(table map[string]any, legacy func(name string) map[string]any) Config {
	if legacy == nil {
		return NewConfig(table)
	}
	return &tableConfig{table: table, legacy: legacy}
}

// legacyDeclarer is implemented by a Config that serves old tables. Registry.LegacyConfig
// calls it, so only a declared table is given to the module.
type legacyDeclarer interface{ declareLegacy(table string) }

// tableConfig is a Config over a decoded config table.
type tableConfig struct {
	table    map[string]any
	legacy   func(name string) map[string]any
	declared map[string]bool
}

// declareLegacy marks an old table as asked for by the module.
func (c *tableConfig) declareLegacy(table string) {
	if c.declared == nil {
		c.declared = map[string]bool{}
	}
	c.declared[table] = true
}

// Legacy returns an old table that the module declared; see Config.Legacy.
func (c *tableConfig) Legacy(table string) map[string]any {
	if c.legacy == nil || !c.declared[table] {
		return nil
	}
	return c.legacy(table)
}

// Enabled reports the core key `enabled`. A missing or non-bool value is true;
// the config loader rejects a non-bool value before the host runs.
func (c *tableConfig) Enabled() bool {
	if v, ok := c.table["enabled"].(bool); ok {
		return v
	}
	return true
}

// Decode reads the module keys into v, without the core key `enabled`. An
// unknown key or a wrong type gives a *ConfigError that names the key and never
// holds a value.
func (c *tableConfig) Decode(v any) error {
	keys := make(map[string]any, len(c.table))
	for k, val := range c.table {
		if k != "enabled" {
			keys[k] = val
		}
	}
	data, err := json.Marshal(keys)
	if err != nil {
		return &ConfigError{Problem: "the module table cannot be read"}
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		const unknown = "json: unknown field "
		if msg := err.Error(); strings.HasPrefix(msg, unknown) {
			return &ConfigError{Key: strings.Trim(strings.TrimPrefix(msg, unknown), `"`), Problem: "unknown key"}
		}
		var te *json.UnmarshalTypeError
		if errors.As(err, &te) {
			return &ConfigError{Key: te.Field, Problem: "wrong type"}
		}
		return &ConfigError{Problem: "the module table does not match the config type"}
	}
	return nil
}
