package config

import (
	"slices"
	"sort"
	"strings"
)

// Collector kinds with a switch in the [collectors] table. Each name is both
// the TOML key and the source kind (research R1).
//
// @created-by T003
// @spec FR-001
const (
	collectorClaudeCode = "claude_code"
	collectorCodex      = "codex"
	collectorCursor     = "cursor"
)

// Collectors holds the switches of the agent session collectors from the
// [collectors] table. It stores "off" flags, so the zero value means all
// collectors are on.
//
// @created-by T002
// @spec FR-001
type Collectors struct {
	ClaudeCodeOff bool
	CodexOff      bool
	CursorOff     bool
}

// Off reports whether kind is a known collector kind with its switch off.
//
// @created-by T002
// @modified-by T003
// @spec FR-001
func (c Collectors) Off(kind string) bool {
	switch kind {
	case collectorClaudeCode:
		return c.ClaudeCodeOff
	case collectorCodex:
		return c.CodexOff
	case collectorCursor:
		return c.CursorOff
	}
	return false
}

// OffKinds returns the kinds that are off, in the fixed order claude_code,
// codex, cursor.
//
// @created-by T002
// @modified-by T003
// @spec FR-001
func (c Collectors) OffKinds() []string {
	var off []string
	for _, kind := range collectorKinds() {
		if c.Off(kind) {
			off = append(off, kind)
		}
	}
	return off
}

// collectorKinds returns the kinds with a switch, in their fixed order.
//
// @created-by T003
// @spec FR-001
func collectorKinds() []string {
	return []string{collectorClaudeCode, collectorCodex, collectorCursor}
}

// switchOff sets the "off" flag of a known kind.
//
// @created-by T003
// @spec FR-001
func (c *Collectors) switchOff(kind string) {
	switch kind {
	case collectorClaudeCode:
		c.ClaudeCodeOff = true
	case collectorCodex:
		c.CodexOff = true
	case collectorCursor:
		c.CursorOff = true
	}
}

// applyCollectorKeys checks the [collectors] table and sets the fields of f. A
// known key with a value that is not a boolean fails the load. An unknown key
// only adds a problem. No message holds a value, because a value can be a
// secret.
//
// @created-by T003
// @spec FR-001
// @spec FR-010
func applyCollectorKeys(path string, data []byte, table map[string]any, f *File) error {
	known := collectorKinds()
	for _, kind := range known {
		value, set := table[kind]
		if !set {
			continue
		}
		on, ok := value.(bool)
		if !ok {
			line, col := collectorPosition(data, kind)
			return &Error{Path: path, Line: line, Column: col, Msg: "collectors." + kind + ": must be true or false"}
		}
		if !on {
			f.collectors.switchOff(kind)
		}
	}
	names := make([]string, 0, len(table))
	for name := range table {
		if !slices.Contains(known, name) {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	for _, name := range names {
		line, col := collectorPosition(data, name)
		f.collectorProblems = append(f.collectorProblems, &Error{Path: path, Line: line, Column: col, Msg: "collectors." + name + ": unknown key"})
	}
	return nil
}

// collectorPosition finds the 1-based line and column of the key name of the
// [collectors] table, or of the header of the sub-table [collectors.<name>]. It
// returns 0, 0 when neither is found, so the error omits the position.
//
// @created-by T003
// @spec FR-010
func collectorPosition(data []byte, name string) (line, col int) {
	if line, col = tableKeyPosition(data, "collectors", name); line != 0 {
		return line, col
	}
	for i, l := range strings.Split(string(data), "\n") {
		if table, _, ok := tableHeader(strings.TrimSpace(l)); ok && table == "collectors."+name {
			return i + 1, len(l) - len(strings.TrimLeft(l, " \t")) + 1
		}
	}
	return 0, 0
}
