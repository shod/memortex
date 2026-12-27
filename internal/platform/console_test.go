package platform

import (
	"testing"
	"time"
)

// TestShowMessageDoesNotBlock proves ShowMessage returns at once even when the
// message box (or stderr write) blocks.
//
// @created-by T037
// @spec FR-010
func TestShowMessageDoesNotBlock(t *testing.T) {
	release := make(chan struct{})
	called := make(chan struct{})
	old := messageBox
	messageBox = func(_, _ string) {
		close(called)
		<-release
	}
	t.Cleanup(func() {
		close(release)
		messageBox = old
	})

	done := make(chan struct{})
	go func() {
		ShowMessage("title", "text")
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("ShowMessage blocked")
	}
	select {
	case <-called:
	case <-time.After(2 * time.Second):
		t.Fatal("messageBox was not called")
	}
}
