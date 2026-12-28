// Command fakecodex is a test double for the codex CLI.
//
// It prints the file named by FAKECODEX_OUT, records its args, stdin, working
// folder, the names of its environment variables and the --output-schema file in
// FAKECODEX_RECORD (stdin.txt holds the last call, stdin-all.txt each call), prints
// FAKECODEX_STDERR to stderr, can sleep FAKECODEX_SLEEP and can exit with
// FAKECODEX_EXIT. FAKECODEX_REPEAT prints the output file that many times; the
// file done.txt in FAKECODEX_RECORD then shows that each write succeeded.
//
// @created-by T002
// @modified-by T007 T014 T015
package main

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

func main() {
	if dir := os.Getenv("FAKECODEX_RECORD"); dir != "" {
		args, _ := json.Marshal(os.Args[1:])
		stdin, _ := io.ReadAll(os.Stdin)
		cwd, _ := os.Getwd()
		_ = os.WriteFile(filepath.Join(dir, "args.json"), args, 0o600)
		_ = os.WriteFile(filepath.Join(dir, "stdin.txt"), stdin, 0o600)
		appendStdin(dir, stdin)
		_ = os.WriteFile(filepath.Join(dir, "cwd.txt"), []byte(cwd), 0o600)
		recordSchema(dir, os.Args[1:])
		recordEnvNames(dir)
	}
	if s := os.Getenv("FAKECODEX_SLEEP"); s != "" {
		if d, err := time.ParseDuration(s); err == nil {
			time.Sleep(d)
		}
	}
	if s := os.Getenv("FAKECODEX_STDERR"); s != "" {
		_, _ = os.Stderr.WriteString(s)
	}
	if out := os.Getenv("FAKECODEX_OUT"); out != "" {
		if b, err := os.ReadFile(out); err == nil {
			printOutput(b)
		}
	}
	if c := os.Getenv("FAKECODEX_EXIT"); c != "" {
		if n, err := strconv.Atoi(c); err == nil {
			os.Exit(n)
		}
	}
}

// appendStdin adds the stdin of this call to dir/stdin-all.txt.
//
// @created-by T015
func appendStdin(dir string, stdin []byte) {
	f, err := os.OpenFile(filepath.Join(dir, "stdin-all.txt"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer func() { _ = f.Close() }()
	_, _ = f.Write(append(stdin, "\n--- end of call ---\n"...))
}

// printOutput writes b to stdout once, or FAKECODEX_REPEAT times. It stops at
// the first write error: the reader is gone.
//
// @created-by T007
func printOutput(b []byte) {
	repeat, err := strconv.Atoi(os.Getenv("FAKECODEX_REPEAT"))
	if err != nil {
		_, _ = os.Stdout.Write(b)
		return
	}
	for range repeat {
		if _, err := os.Stdout.Write(b); err != nil {
			return
		}
	}
	if dir := os.Getenv("FAKECODEX_RECORD"); dir != "" {
		_ = os.WriteFile(filepath.Join(dir, "done.txt"), nil, 0o600)
	}
}

// recordSchema copies the file after --output-schema to dir/schema.json.
// It writes nothing when the option is absent or the file cannot be read.
//
// @created-by T002
func recordSchema(dir string, args []string) {
	for i, a := range args {
		if a == "--output-schema" && i+1 < len(args) {
			if b, err := os.ReadFile(args[i+1]); err == nil {
				_ = os.WriteFile(filepath.Join(dir, "schema.json"), b, 0o600)
			}
			return
		}
	}
}

// recordEnvNames writes the names of the environment variables to dir/env.txt,
// one per line. The values are not written.
//
// @created-by T014
func recordEnvNames(dir string) {
	var names []string
	for _, entry := range os.Environ() {
		name, _, _ := strings.Cut(entry, "=")
		names = append(names, name)
	}
	_ = os.WriteFile(filepath.Join(dir, "env.txt"), []byte(strings.Join(names, "\n")), 0o600)
}
