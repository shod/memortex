//go:build windows

package main

import (
	"os"
	"syscall"
)

// newProcessGroupAttr starts the child in a new process group, so that a
// CTRL_BREAK event reaches the child only and not the test binary.
//
// @created-by T016
func newProcessGroupAttr() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{CreationFlags: syscall.CREATE_NEW_PROCESS_GROUP}
}

// interrupt sends CTRL_BREAK to the process group of p, the Windows way to ask
// a console process for a graceful shutdown.
//
// @created-by T016
func interrupt(p *os.Process) error {
	const ctrlBreakEvent = 1
	dll, err := syscall.LoadDLL("kernel32.dll")
	if err != nil {
		return err
	}
	proc, err := dll.FindProc("GenerateConsoleCtrlEvent")
	if err != nil {
		return err
	}
	r, _, callErr := proc.Call(ctrlBreakEvent, uintptr(p.Pid))
	if r == 0 {
		return callErr
	}
	return nil
}
