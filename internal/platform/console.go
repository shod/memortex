package platform

// AttachParentConsole lets a GUI-subsystem program print to the console that
// started it. On Windows it attaches to the parent console and reopens
// os.Stdout and os.Stderr on it; a failure (no parent console) is silent.
// Elsewhere it does nothing.
//
// @created-by T009
// @modified-by T037
// @spec FR-003
func AttachParentConsole() { attachParentConsole() }

// ShowMessage shows a short message to the user and returns at once: the
// message box (Windows) or the stderr write (other systems) runs on its own
// goroutine, so the tray loop never blocks.
//
// @created-by T020
// @modified-by T037
// @spec FR-010
func ShowMessage(title, text string) {
	go messageBox(title, text)
}
