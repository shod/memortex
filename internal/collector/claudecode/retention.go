package claudecode

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

const (
	// minRetentionDays is the smallest cleanupPeriodDays that keeps history long enough.
	minRetentionDays = 365
	// maxSettingsBytes bounds the read of settings.json.
	maxSettingsBytes = 1 << 20
	// warnRetention is the warning kind of a short Claude Code retention.
	warnRetention = "retention"
)

// Reasons of a retention problem. They are error classes: no file content.
const (
	reasonNoFile    = "settings.json is missing or unreadable"
	reasonBadFile   = "settings.json is not valid JSON"
	reasonNoKey     = "cleanupPeriodDays is not set"
	reasonTooShort  = "cleanupPeriodDays is below 365"
	claudeDirName   = ".claude"
	projectsDirName = "projects"
	settingsName    = "settings.json"
)

// utf8BOM is the byte order mark some editors write at the start of a file.
var utf8BOM = []byte("\xef\xbb\xbf")

// RetentionProblem returns why the Claude Code retention of root is too short,
// or "" when it is long enough. It only reads settings.json (R18). The doctor
// command uses it for its retention check.
//
// @created-by T044
// @modified-by T044, T009
// @spec FR-024
func RetentionProblem(root string) string {
	f, err := os.Open(filepath.Join(filepath.Dir(root), settingsName))
	if err != nil {
		return reasonNoFile
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(io.LimitReader(f, maxSettingsBytes))
	if err != nil {
		return reasonNoFile
	}
	data = bytes.TrimPrefix(data, utf8BOM) // editors such as Notepad write one
	var s struct {
		Days *float64 `json:"cleanupPeriodDays"`
	}
	if err := json.Unmarshal(data, &s); err != nil {
		var typeErr *json.UnmarshalTypeError
		if errors.As(err, &typeErr) && typeErr.Field == "cleanupPeriodDays" {
			return reasonNoKey // the value has a wrong type: same as not set
		}
		return reasonBadFile
	}
	switch {
	case s.Days == nil:
		return reasonNoKey
	case *s.Days < minRetentionDays:
		return reasonTooShort
	}
	return ""
}

// isClaudeProjects tells whether root ends with .claude/projects. On Windows
// folder names do not depend on case, so .Claude\Projects matches too.
//
// @created-by T044
// @modified-by T044
func isClaudeProjects(root string) bool {
	clean := filepath.Clean(root)
	return sameName(filepath.Base(clean), projectsDirName) &&
		sameName(filepath.Base(filepath.Dir(clean)), claudeDirName)
}

// sameName compares two folder names the way the file system does.
//
// @created-by T044
func sameName(a, b string) bool {
	if runtime.GOOS == "windows" {
		return strings.EqualFold(a, b)
	}
	return a == b
}

// checkRetention reads <root>/../settings.json (read-only) for each root that ends
// with .claude/projects. A missing file, a missing key, invalid JSON or
// cleanupPeriodDays < 365 raises the retention warning with the root in the
// message; otherwise the warning is cleared (research R18, FR-024). The message
// holds the roots and the problem class, never the file content.
//
// A root that does not exist is skipped. A raised warning is also logged once.
//
// @created-by T041
// @modified-by T044, T007
// @spec FR-004, FR-024, FR-026
func (c *Collector) checkRetention(ctx context.Context) error {
	var problems []string
	d := c.dialect()
	for _, root := range c.expandedRoots() {
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("check retention: %w", err)
		}
		// A missing root gets only root_missing (checkRoots), not also retention.
		if !rootExists(root) {
			continue
		}
		if reason := d.Retention(filepath.Clean(root)); reason != "" {
			problems = append(problems, fmt.Sprintf("%s (%s)", filepath.Clean(root), reason))
		}
	}
	if len(problems) == 0 {
		return c.clearWarning(ctx, warnRetention)
	}
	msg := d.Name() + " may delete session files before they are collected; set cleanupPeriodDays to 365 or more for: " +
		strings.Join(problems, "; ")
	return c.raiseWarning(ctx, warnRetention, msg)
}

// rootExists tells whether root is an existing folder.
//
// @created-by T044
func rootExists(root string) bool {
	info, err := os.Stat(root)
	return err == nil && info.IsDir()
}
