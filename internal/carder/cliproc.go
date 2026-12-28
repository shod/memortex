package carder

import (
	"context"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/shod/memortex/pkg/redact"
)

// Helpers for the providers that run a command line tool (research R11).

// MaxSafeMsg is the length limit of error texts (log rule).
//
// @created-by T001
const MaxSafeMsg = 500

// SafeText redacts, trims and cuts a text to MaxSafeMsg characters.
//
// @created-by T001
func SafeText(s string) string {
	s = strings.TrimSpace(redact.Default().Redact(s).Text)
	if utf8.RuneCountInString(s) <= MaxSafeMsg {
		return s
	}
	return string([]rune(s)[:MaxSafeMsg])
}

// SafeToken keeps a short identifier such as a subtype; anything else is dropped.
//
// @created-by T001
func SafeToken(s string) string {
	if s == "" || len(s) > 64 {
		return ""
	}
	for _, r := range s {
		if (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') && (r < '0' || r > '9') && r != '_' && r != '-' {
			return ""
		}
	}
	return s
}

// IsLimitText reports whether the answer text is a usage or rate limit notice.
//
// @created-by T001
func IsLimitText(s string) bool {
	l := strings.ToLower(s)
	return strings.Contains(l, "usage limit") ||
		strings.Contains(l, "rate limit") ||
		strings.Contains(l, "hit your limit") ||
		strings.Contains(l, "limit reached")
}

// KillTree stops the process; on Windows it stops the child processes too.
//
// @created-by T001
func KillTree(ctx context.Context, cmd *exec.Cmd) error {
	if cmd.Process == nil {
		return nil
	}
	if runtime.GOOS == "windows" {
		kill := exec.CommandContext(context.WithoutCancel(ctx), "taskkill", "/T", "/F", "/PID", strconv.Itoa(cmd.Process.Pid)) //nolint:gosec // pid is our own child
		_ = kill.Run()
	}
	return cmd.Process.Kill()
}
