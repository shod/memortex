// Package config loads the daemon configuration: it reads the optional TOML
// file strictly (unknown keys, wrong types and out-of-range values are errors),
// computes the default paths and resolves each setting with the priority
// flag, environment variable, file, default. The daemon never writes the file.
// The keys and rules are described in
// specs/002-daemon-runtime/contracts/config.md.
//
// @created-by T003
package config
