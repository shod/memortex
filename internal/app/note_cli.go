package app

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/mcpserver"
)

// noteDaemonFor builds the daemon adapter that the note command writes
// through. Tests replace it with a fake.
//
// @created-by T010
// @spec FR-001
var noteDaemonFor = newMCPDaemon

// noteGetwd returns the working folder. It decides the default project (use
// currentProjectSlug). Tests replace it.
//
// @created-by T010
// @spec FR-001
var noteGetwd = os.Getwd

// noteTags is a repeatable string flag (--tag).
//
// @created-by T010
type noteTags []string

// String implements flag.Value.
//
// @created-by T010
func (t *noteTags) String() string { return strings.Join(*t, ",") }

// Set implements flag.Value. It adds one value.
//
// @created-by T010
func (t *noteTags) Set(v string) error {
	*t = append(*t, v)
	return nil
}

// registerNoteFlags registers the flags of the note command.
//
// @created-by T010
// @spec FR-001
func registerNoteFlags(fs *flag.FlagSet) {
	fs.Bool("decision", false, "save a decision (default: a note)")
	fs.String("reason", "", "reason of the decision (only with --decision)")
	fs.String("project", "", "project slug (default: project of the working folder)")
	fs.Var(&noteTags{}, "tag", "tag word (repeatable)")
	fs.Bool("json", false, "print the answer as JSON")
}

// noteCommand records a short decision or note through the running daemon
// (contracts/cli.md "note"). Errors go to stderr only.
//
// @created-by T016
// @spec FR-001
// @spec FR-004
// @spec FR-011
func noteCommand(ctx context.Context, env cmdEnv, args []string) int {
	text := strings.TrimSpace(strings.Join(args, " "))
	if text == "" {
		_, _ = fmt.Fprintln(env.Stderr, "note: no text; usage: memortex note [flags] <text...>")
		return ExitUsage
	}
	if name, ok := noteFlagInText(env.Flags, args); ok {
		_, _ = fmt.Fprintf(env.Stderr, "note: flag -%s after the text; put flags before the text\n", name)
		return ExitUsage
	}
	decision := noteFlagValue(env.Flags, "decision") == "true"
	reason := noteFlagValue(env.Flags, "reason")
	if reason != "" && !decision {
		_, _ = fmt.Fprintln(env.Stderr, "note: --reason needs --decision")
		return ExitUsage
	}
	in := mcpserver.NoteInput{
		Text:    text,
		Type:    "note",
		Reason:  reason,
		Project: noteFlagValue(env.Flags, "project"),
	}
	if decision {
		in.Type = "decision"
	}
	if env.Flags != nil {
		if f := env.Flags.Lookup("tag"); f != nil {
			if tags, ok := f.Value.(*noteTags); ok && len(*tags) > 0 {
				in.Tags = append([]string(nil), *tags...)
			}
		}
	}
	if in.Project == "" {
		in.Project = noteDefaultProject(env.Config)
	}

	res, err := noteDaemonFor(env.Config).RecordNote(ctx, in)
	if err != nil {
		_, _ = fmt.Fprintln(env.Stderr, mcpserver.NoteErrorText(err))
		return ExitFailure
	}
	if noteFlagValue(env.Flags, "json") == "true" {
		out, mErr := json.Marshal(map[string]any{
			"card_id":   res.CardID,
			"type":      res.Type,
			"project":   res.Project,
			"duplicate": res.Duplicate,
		})
		if mErr != nil {
			_, _ = fmt.Fprintln(env.Stderr, "note: encode the answer: "+mErr.Error())
			return ExitFailure
		}
		_, _ = fmt.Fprintln(env.Stdout, string(out))
		return ExitOK
	}
	_, _ = fmt.Fprintln(env.Stdout, mcpserver.NoteAnswerText(res))
	return ExitOK
}

// noteFlagValue returns the string value of a parsed flag, or "" when absent.
//
// @created-by T016
func noteFlagValue(fs *flag.FlagSet, name string) string {
	if fs == nil {
		return ""
	}
	if f := fs.Lookup(name); f != nil {
		return f.Value.String()
	}
	return ""
}

// noteFlagInText reports a text word that is a known flag. Flag parsing stops
// at the first text word, so a flag after the text would silently become text
// (for example the reason of a decision). A record cannot be edited, so the
// command refuses it.
//
// @created-by T016
// @spec FR-001
func noteFlagInText(fs *flag.FlagSet, args []string) (string, bool) {
	if fs == nil {
		return "", false
	}
	for _, a := range args {
		if !strings.HasPrefix(a, "-") {
			continue
		}
		name, _, _ := strings.Cut(strings.TrimLeft(a, "-"), "=")
		if name != "" && fs.Lookup(name) != nil {
			return name, true
		}
	}
	return "", false
}

// noteDefaultProject returns the project slug of the working folder, or "" when
// the folder has no project or cannot be read.
//
// @created-by T016
// @spec FR-001
func noteDefaultProject(cfg config.Config) string {
	cwd, err := noteGetwd()
	if err != nil {
		return ""
	}
	home, err := os.UserHomeDir()
	if err != nil {
		home = ""
	}
	return currentProjectSlug(cwd, cfg, home)
}
