// Command fakeclaude is a test double for the claude CLI.
//
// It prints the file named by FAKECLAUDE_OUT, records its args, stdin and
// working folder in FAKECLAUDE_RECORD, can sleep FAKECLAUDE_SLEEP and can exit
// with FAKECLAUDE_EXIT.
//
// @created-by T024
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
	if dir := os.Getenv("FAKECLAUDE_RECORD"); dir != "" {
		args, _ := json.Marshal(os.Args[1:])
		stdin, _ := io.ReadAll(os.Stdin)
		cwd, _ := os.Getwd()
		_ = os.WriteFile(filepath.Join(dir, "args.json"), args, 0o600)
		_ = os.WriteFile(filepath.Join(dir, "stdin.txt"), stdin, 0o600)
		_ = os.WriteFile(filepath.Join(dir, "cwd.txt"), []byte(cwd), 0o600)
	}
	if s := os.Getenv("FAKECLAUDE_SLEEP"); s != "" {
		if d, err := time.ParseDuration(s); err == nil {
			time.Sleep(d)
		}
	}
	if out := os.Getenv("FAKECLAUDE_OUT"); out != "" {
		if b, err := os.ReadFile(out); err == nil {
			_, _ = os.Stdout.Write(b)
		}
	}
	if c := os.Getenv("FAKECLAUDE_EXIT"); c != "" {
		if n, err := strconv.Atoi(c); err == nil {
			os.Exit(n)
		}
	}
}
