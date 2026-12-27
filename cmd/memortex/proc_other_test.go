//go:build !windows

package main

import (
	"os"
	"syscall"
)

// newProcessGroupAttr starts the child in its own process group, like the
// Windows twin of this file.
//
// @created-by T016
func newProcessGroupAttr() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{Setpgid: true}
}

// interrupt sends SIGTERM to the process, the graceful shutdown signal.
//
// @created-by T016
func interrupt(p *os.Process) error {
	return p.Signal(syscall.SIGTERM)
}
