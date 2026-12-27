package app

import (
	"context"
	"errors"
	"os/exec"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/shod/memortex/internal/doctor"
	"github.com/shod/memortex/internal/version"
	"github.com/shod/memortex/pkg/redact"
)

// handshakeTerminate is how long the SDK waits for the MCP child process to exit
// after it closes the child stdin. After that the SDK stops the process.
//
// @created-by T018
const handshakeTerminate = time.Second

// cmdFactory builds the command that the doctor starts. The real factory is
// exec.CommandContext; tests replace it to start a fake server.
//
// @created-by T018
// @spec FR-001
type cmdFactory func(ctx context.Context, name string, args []string) *exec.Cmd

// execCommand is the real cmdFactory.
//
// @created-by T018
// @spec FR-001
func execCommand(ctx context.Context, name string, args []string) *exec.Cmd {
	return exec.CommandContext(ctx, name, args...) //nolint:gosec // the command comes from the agent MCP entry, which the user wrote
}

// doctorHandshake starts the MCP entry command of an agent, runs initialize and
// tools/list over stdio, and returns the tool names. The child process is always
// stopped, also on an error or a time-out. The child stderr is not read, so it
// cannot reach the output.
//
// @created-by T018
// @spec FR-001
func doctorHandshake(ctx context.Context, newCmd cmdFactory, a doctor.Agent) ([]string, error) {
	cmd := newCmd(ctx, a.MCPEntry.Command, a.MCPEntry.Args)
	defer stopProcess(cmd)

	client := mcp.NewClient(&mcp.Implementation{Name: "memortex-doctor", Version: version.Version}, nil)
	session, err := client.Connect(ctx, &mcp.CommandTransport{Command: cmd, TerminateDuration: handshakeTerminate}, nil)
	if err != nil {
		return nil, redactedError(err)
	}
	defer func() { _ = session.Close() }()

	res, err := session.ListTools(ctx, nil)
	if err != nil {
		return nil, redactedError(err)
	}
	names := make([]string, 0, len(res.Tools))
	for _, t := range res.Tools {
		names = append(names, t.Name)
	}
	if len(names) == 0 {
		return nil, errors.New("the server lists no tools")
	}
	return names, nil
}

// stopProcess kills the child process when it still runs. It is safe to call
// when the process never started or has already exited.
//
// @created-by T018
// @spec FR-001
func stopProcess(cmd *exec.Cmd) {
	if cmd == nil || cmd.Process == nil || cmd.ProcessState != nil {
		return
	}
	_ = cmd.Process.Kill()
}

// redactedError returns an error with the same text, masked by redact.
//
// @created-by T018
// @spec FR-001
func redactedError(err error) error {
	return errors.New(redact.Redact(err.Error()).Text)
}
