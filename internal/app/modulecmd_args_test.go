package app

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/shod/memortex/ext"
	"github.com/shod/memortex/internal/config"
)

// TestParseCommandArgsModuleCommand checks which arguments of a command the core takes as
// global flags and which arguments the command gets.
//
// @created-by T001
func TestParseCommandArgsModuleCommand(t *testing.T) {
	moduleCmd := command{name: "case", module: "wf"}
	coreCmd := command{name: "search"}
	tests := []struct {
		name     string
		cmd      command
		args     []string
		wantRest []string
		want     config.Overrides
		wantErr  string // exact error text
		wantHelp bool
	}{
		{
			name: "global flag at the start", cmd: moduleCmd,
			args:     []string{"--config", "X", "wrong", "51"},
			wantRest: []string{"wrong", "51"},
			want:     config.Overrides{ConfigPath: "X"},
		},
		{
			name: "global flag in the middle", cmd: moduleCmd,
			args:     []string{"wrong", "51", "--config", "X", "--node", "tasks"},
			wantRest: []string{"wrong", "51", "--node", "tasks"},
			want:     config.Overrides{ConfigPath: "X"},
		},
		{
			name: "global flag at the end", cmd: moduleCmd,
			args:     []string{"wrong", "51", "--node", "tasks", "--config", "X"},
			wantRest: []string{"wrong", "51", "--node", "tasks"},
			want:     config.Overrides{ConfigPath: "X"},
		},
		{
			name: "name=value form after the arguments", cmd: moduleCmd,
			args:     []string{"wrong", "--config=X", "51"},
			wantRest: []string{"wrong", "51"},
			want:     config.Overrides{ConfigPath: "X"},
		},
		{
			name: "one-dash form after the arguments", cmd: moduleCmd,
			args:     []string{"wrong", "51", "-config", "X"},
			wantRest: []string{"wrong", "51"},
			want:     config.Overrides{ConfigPath: "X"},
		},
		{
			name: "all global flags mixed with module arguments", cmd: moduleCmd,
			args: []string{
				"wrong", "--data-dir", "D", "51", "--node", "--log-level=debug", "tasks", "-config=X", "--none",
			},
			wantRest: []string{"wrong", "51", "--node", "tasks", "--none"},
			want:     config.Overrides{ConfigPath: "X", DataDir: "D", LogLevel: "debug"},
		},
		{
			name: "missing value at the end", cmd: moduleCmd,
			args:    []string{"wrong", "51", "--config"},
			wantErr: "flag needs an argument: -config",
		},
		{
			name: "nothing is taken after --", cmd: moduleCmd,
			args:     []string{"wrong", "--", "--config", "X"},
			wantRest: []string{"wrong", "--", "--config", "X"},
		},
		{
			name: "-- at the start stays", cmd: moduleCmd,
			args:     []string{"--", "--config", "X"},
			wantRest: []string{"--", "--config", "X"},
		},
		{name: "-h at the start", cmd: moduleCmd, args: []string{"-h"}, wantHelp: true},
		{name: "--help at the start", cmd: moduleCmd, args: []string{"--help"}, wantHelp: true},
		{
			name: "--help after a module argument stays", cmd: moduleCmd,
			args:     []string{"wrong", "--help"},
			wantRest: []string{"wrong", "--help"},
		},
		{
			name: "a repeated global flag: the last value wins", cmd: moduleCmd,
			args:     []string{"--config", "A", "wrong", "--config=B"},
			wantRest: []string{"wrong"},
			want:     config.Overrides{ConfigPath: "B"},
		},
		{name: "-h after a global flag", cmd: moduleCmd, args: []string{"--config", "X", "-h"}, wantHelp: true},
		{
			// The same as the flag package: the next argument is the value, also when it looks like a flag.
			name: "the next flag is taken as the value", cmd: moduleCmd,
			args:     []string{"wrong", "--config", "--node", "51"},
			wantRest: []string{"wrong", "51"},
			want:     config.Overrides{ConfigPath: "--node"},
		},
		{
			// spec.md lists a global flag name as the value of a module flag as out of scope.
			name: "a module flag value with the form of a global flag", cmd: moduleCmd,
			args:     []string{"record", "--comment", "--config=X"},
			wantRest: []string{"record", "--comment"},
			want:     config.Overrides{ConfigPath: "X"},
		},
		{
			name: "core command stops at the first argument", cmd: coreCmd,
			args:     []string{"--config", "X", "query", "--log-level", "debug"},
			wantRest: []string{"query", "--log-level", "debug"},
			want:     config.Overrides{ConfigPath: "X"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got config.Overrides
			fs := newFlagSet(tt.cmd.name, io.Discard, &got)
			rest, err := parseCommandArgs(tt.cmd, fs, slices.Clone(tt.args), &got)
			switch {
			case tt.wantHelp:
				if !errors.Is(err, flag.ErrHelp) {
					t.Fatalf("error = %v, want flag.ErrHelp", err)
				}
				return
			case tt.wantErr != "":
				if err == nil || err.Error() != tt.wantErr {
					t.Fatalf("rest = %q, error = %v; want error %q", rest, err, tt.wantErr)
				}
				return
			case err != nil:
				t.Fatalf("parseCommandArgs: %v", err)
			}
			if !slices.Equal(rest, tt.wantRest) {
				t.Errorf("rest = %q, want %q", rest, tt.wantRest)
			}
			if got != tt.want {
				t.Errorf("overrides = %+v, want %+v", got, tt.want)
			}
		})
	}
}

// echoModule is a module with one command that prints its arguments and the config key
// `needed`, so a test sees both what the command got and which config file was loaded.
//
// @created-by T001
type echoModule struct{}

func (echoModule) Name() string { return "echomod" }

func (echoModule) Register(r *ext.Registry) error {
	r.Command(ext.Command{
		Name: "echo", Summary: "Print the arguments.", Usage: "echo",
		Run: func(_ context.Context, cc ext.CommandContext, args []string) int {
			var c struct {
				Needed string `json:"needed"`
			}
			if err := cc.Config().Decode(&c); err != nil {
				_, _ = fmt.Fprintln(cc.Stderr(), err)
				return ext.ExitFailure
			}
			_, _ = fmt.Fprintf(cc.Stdout(), "args=%q needed=%s\n", args, c.Needed)
			return ext.ExitOK
		},
	})
	return nil
}

// TestModuleCommandTakesConfigAfterArguments runs a module command through MainWith with
// --config after the arguments of the command. The command must not see the flag, and the
// config file of the flag must win over the config file of the environment.
//
// @created-by T001
func TestModuleCommandTakesConfigAfterArguments(t *testing.T) {
	second := filepath.Join(moduleCfg(t).DataDir, "second.toml")
	if err := os.WriteFile(second, []byte("[modules.echomod]\nneeded = \"second\"\n"), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	code, stdout, stderr := mainWithConfig(t, "[modules.echomod]\nneeded = \"first\"\n",
		[]ext.Module{echoModule{}}, "echo", "sub", "arg", "--config", second)
	want := "args=[\"sub\" \"arg\"] needed=second\n"
	if code != ExitOK || stdout != want {
		t.Fatalf("echo: exit %d, stdout %q, stderr %q; want exit 0 and stdout %q", code, stdout, stderr, want)
	}
}

// TestModuleCommandPrintsMissingValueReason checks that a global flag without a value gives the
// reason on stderr before the help of a module command.
//
// @created-by T002
func TestModuleCommandPrintsMissingValueReason(t *testing.T) {
	code, stdout, stderr := mainWithConfig(t, "", []ext.Module{echoModule{}}, "echo", "sub", "--config")
	want := "echo: flag needs an argument: -config\n"
	if code != ExitUsage || stdout != "" || !strings.HasPrefix(stderr, want) {
		t.Fatalf("echo: exit %d, stdout %q, stderr %q; want exit 2 and stderr that starts with %q", code, stdout, stderr, want)
	}
}
