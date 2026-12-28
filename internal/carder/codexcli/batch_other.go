//go:build !windows

package codexcli

import (
	"context"
	"os/exec"
)

// forBatch gives cmd back: only Windows runs a .cmd or .bat command.
//
// @created-by T011
func forBatch(_ context.Context, cmd *exec.Cmd, _ string, _ []string) (*exec.Cmd, error) {
	return cmd, nil
}
