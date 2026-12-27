//go:build windows

package platform

import (
	"os"

	"golang.org/x/sys/windows"
)

// attachParentProcess is ATTACH_PARENT_PROCESS ((DWORD)-1) from wincon.h.
const attachParentProcess = ^uint32(0)

var (
	modKernel32       = windows.NewLazySystemDLL("kernel32.dll")
	procAttachConsole = modKernel32.NewProc("AttachConsole")
)

// attachParentConsole attaches to the parent's console and reopens the
// standard streams on it. A failure (no parent console) is silent.
//
// @created-by T037
// @spec FR-003
func attachParentConsole() {
	if r, _, _ := procAttachConsole.Call(uintptr(attachParentProcess)); r == 0 {
		return
	}
	if f, err := os.OpenFile("CONOUT$", os.O_WRONLY, 0); err == nil {
		os.Stdout = f
		os.Stderr = f
	}
}

// messageBox shows a modal message box. It blocks until the user closes it, so
// ShowMessage runs it on its own goroutine. It is a variable so a test can
// replace it.
//
// @created-by T037
// @spec FR-010
var messageBox = func(title, text string) {
	t, err := windows.UTF16PtrFromString(title)
	if err != nil {
		return
	}
	m, err := windows.UTF16PtrFromString(text)
	if err != nil {
		return
	}
	_, _ = windows.MessageBox(0, m, t, windows.MB_OK|windows.MB_ICONINFORMATION|windows.MB_SETFOREGROUND)
}
