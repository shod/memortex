// Command fakecodex is a test double for the codex CLI.
//
// It prints the file named by FAKECODEX_OUT, records its args, stdin, working
// folder and the --output-schema file in FAKECODEX_RECORD, prints
// FAKECODEX_STDERR to stderr, can sleep FAKECODEX_SLEEP and can exit with
// FAKECODEX_EXIT.
//
// @created-by T002
package main

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"time"
)

func main() {
	if dir := os.Getenv("FAKECODEX_RECORD"); dir != "" {
		args, _ := json.Marshal(os.Args[1:])
		stdin, _ := io.ReadAll(os.Stdin)
		cwd, _ := os.Getwd()
		_ = os.WriteFile(filepath.Join(dir, "args.json"), args, 0o600)
		_ = os.WriteFile(filepath.Join(dir, "stdin.txt"), stdin, 0o600)
		_ = os.WriteFile(filepath.Join(dir, "cwd.txt"), []byte(cwd), 0o600)
		recordSchema(dir, os.Args[1:])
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
			_, _ = os.Stdout.Write(b)
		}
	}
	if c := os.Getenv("FAKECODEX_EXIT"); c != "" {
		if n, err := strconv.Atoi(c); err == nil {
			os.Exit(n)
		}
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
