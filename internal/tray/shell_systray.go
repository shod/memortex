package tray

import (
	"context"
	"runtime"
	"sync"

	"fyne.io/systray"

	"github.com/shod/memortex/internal/platform"
)

// This file is excluded from the coverage target (plan "Coverage"): it needs a
// real OS tray. It is checked by hand with quickstart section 3.

// messageTitle is the title of the message box shown by ShowMessage.
const messageTitle = "Brain"

// updateBuffer is the size of the update queue between the controller and the
// goroutine that owns the systray calls.
const updateBuffer = 16

// systrayShell is the Shell adapter over fyne.io/systray. One goroutine reads
// the update channel and makes every systray call, so the controller never
// touches the OS tray directly.
//
// @created-by T002
// @modified-by T020
// @spec FR-010
// @spec FR-020
type systrayShell struct {
	// run starts the systray loop; it owns the main OS thread and blocks
	// until systray.Quit is called.
	run func(onReady, onExit func())

	updates chan func() // systray calls, executed by pump in order
	clicks  chan MenuItemID
	done    chan struct{} // closed when the tray loop ends
	once    sync.Once

	items map[MenuItemID]*systray.MenuItem // filled in build, before the controller starts
}

// newSystrayShell returns the Shell backed by fyne.io/systray.
//
// @created-by T002
// @modified-by T020
func newSystrayShell() *systrayShell {
	return &systrayShell{
		run:     systray.Run,
		updates: make(chan func(), updateBuffer),
		clicks:  make(chan MenuItemID, updateBuffer),
		done:    make(chan struct{}),
		items:   make(map[MenuItemID]*systray.MenuItem),
	}
}

// menuLayout is the fixed menu order; true after an item adds a separator.
// Groups: version/mcp_failures, sync/pause, open_ui/logs, daemon, exit (contracts/tray-ui.md, Menu).
var menuLayout = []struct {
	id       MenuItemID
	text     string
	sepAfter bool
}{
	{MenuVersion, "Daemon: not available", false},
	{MenuMCPFailures, "MCP failures (24 h): n/a", true},
	{MenuSync, "Sync now", false},
	{MenuPause, "Pause", true},
	{MenuOpenUI, "Open interface", false},
	{MenuLogs, "Open logs", true},
	{MenuDaemon, "Restart daemon", true},
	{MenuExit, "Exit", false},
}

// build creates all menu items and starts the goroutines that forward clicks.
// It runs inside onReady, before the controller starts.
func (s *systrayShell) build() {
	for _, e := range menuLayout {
		it := systray.AddMenuItem(e.text, "")
		s.items[e.id] = it
		go s.forwardClicks(e.id, it)
		if e.sepAfter {
			systray.AddSeparator()
		}
	}
}

// forwardClicks sends the clicks of one menu item to the clicks channel.
func (s *systrayShell) forwardClicks(id MenuItemID, it *systray.MenuItem) {
	for {
		select {
		case <-it.ClickedCh:
			select {
			case s.clicks <- id:
			case <-s.done:
				return
			}
		case <-s.done:
			return
		}
	}
}

// pump executes the queued systray calls one by one.
func (s *systrayShell) pump() {
	for {
		select {
		case f := <-s.updates:
			f()
		case <-s.done:
			return
		}
	}
}

// enqueue queues one systray call. It drops the call when the loop has ended.
func (s *systrayShell) enqueue(f func()) {
	select {
	case s.updates <- f:
	case <-s.done:
	}
}

// SetIcon changes the tray icon.
//
// @created-by T020
// @spec FR-010
func (s *systrayShell) SetIcon(st IconState) {
	s.enqueue(func() { systray.SetIcon(iconBytes(st, runtime.GOOS)) })
}

// SetTooltip changes the tooltip text.
//
// @created-by T020
// @spec FR-010
func (s *systrayShell) SetTooltip(text string) {
	s.enqueue(func() { systray.SetTooltip(text) })
}

// SetMenu changes the titles and the enabled state of the menu items.
//
// @created-by T020
// @spec FR-020
func (s *systrayShell) SetMenu(m Menu) {
	s.enqueue(func() {
		for _, mi := range m.Items {
			it, ok := s.items[mi.ID]
			if !ok {
				continue
			}
			it.SetTitle(mi.Text)
			if mi.Enabled {
				it.Enable()
			} else {
				it.Disable()
			}
		}
	})
}

// Clicks delivers the ID of each clicked menu item.
//
// @created-by T020
func (s *systrayShell) Clicks() <-chan MenuItemID { return s.clicks }

// ShowMessage shows a short message to the user.
//
// @created-by T020
func (s *systrayShell) ShowMessage(text string) {
	platform.ShowMessage(messageTitle, text)
}

// Quit stops the tray loop and removes the icon.
//
// @created-by T020
// Quit ends the tray loop. On Windows, systray.Quit runs the exit hook in the
// goroutine that calls it, and the hook calls Controller.Stop. Stop waits for
// the controller loop, which is often the caller. So Quit calls systray.Quit
// in a new goroutine and returns at once.
//
// @modified-by review-phase-6
func (s *systrayShell) Quit() { go systray.Quit() }

// stopped marks the tray loop as ended, so blocked callers return.
func (s *systrayShell) stopped() { s.once.Do(func() { close(s.done) }) }

// runSystray is the production runShell: it runs the systray loop, starts the
// controller in onReady and stops it in onExit.
//
// @created-by T020
// @spec FR-001
func runSystray(ctx context.Context, c *Controller) error {
	s := newSystrayShell()
	s.run(func() {
		s.build()
		go s.pump()
		go func() { // an interrupt (Ctrl+C) ends the tray loop
			select {
			case <-ctx.Done():
				s.Quit()
			case <-s.done:
			}
		}()
		c.Start(ctx, s)
	}, func() {
		s.stopped() // first, so the controller can never block on the shell
		c.Stop()
	})
	return nil
}
