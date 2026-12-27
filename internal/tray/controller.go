package tray

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/shod/memortex/pkg/apiproto"
)

// Read throttle and read timeout of the controller.
//
// @created-by T018
const (
	// statusThrottle is the least time between two throttled /status reads (R5).
	statusThrottle = time.Second
	// readTimeout limits one /status or /sources read.
	readTimeout = 5 * time.Second
	// inputBuffer is the size of the input queue of the controller.
	inputBuffer = 64
)

// systemClock is the real time source.
//
// @created-by T018
type systemClock struct{}

func (systemClock) Now() time.Time                         { return time.Now() }
func (systemClock) After(d time.Duration) <-chan time.Time { return time.After(d) }

// Controller drives the tray: it owns the State, feeds it with the inputs of
// the connection loop, runs Reduce, executes the follow-up commands and
// updates the shell when the icon, the tooltip or the menu changed.
//
// Start and Stop are the whole lifecycle API: the systray shell calls Start in
// onReady and Stop in onExit. All state is touched by one goroutine only.
//
// @created-by T008
// @modified-by T009
// @modified-by T018
// @spec FR-001
// @spec FR-010
// @spec FR-011
type Controller struct {
	api   DaemonAPI
	log   *slog.Logger
	clock clock

	// launcher starts programs and opens folders for the menu actions. Set by
	// Main and by tests.
	//
	// @created-by T027
	// @modified-by T035
	launcher Launcher
	// logDirFallback returns the daemon log folder when State.LogDir is empty
	// (daemon not connected): config.Resolve + config.LogPath (R6). Stub field
	// (T027): set by Main and by tests; used from T035.
	//
	// @created-by T027
	logDirFallback func() string
	// restartWait is the longest time a restart waits for the daemon to stop.
	// Set by Main from the configuration (restartWaitFor) and by tests. Zero
	// means the wait for the default shutdown_timeout.
	//
	// @created-by T001
	// @modified-by T003
	restartWait time.Duration

	in chan Input
	// shell is the shell given to Start. The restart and start sequences use it
	// to show messages.
	//
	// @created-by T036
	shell Shell

	// quitting is set by the first exit click. Later clicks do nothing, so
	// Shell.Quit runs once, and no new action starts while the tray closes.
	//
	// @created-by T047
	quitting atomic.Bool

	mu     sync.Mutex
	cancel context.CancelFunc
	wg     sync.WaitGroup
}

// newController builds a Controller over the daemon API and a logger. A nil
// logger drops all log lines.
//
// @created-by T009
// @modified-by T018
// @spec FR-001
func newController(api DaemonAPI, log *slog.Logger) *Controller {
	if log == nil {
		log = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	return &Controller{api: api, log: log, clock: systemClock{}}
}

// Start runs the connection loop and the render loop in the background. It
// returns at once. Call it once; the shell must be ready for SetIcon and the
// other calls.
//
// @created-by T018
// @spec FR-010
func (c *Controller) Start(ctx context.Context, sh Shell) {
	ctx, cancel := context.WithCancel(ctx)
	c.mu.Lock()
	c.cancel = cancel
	c.in = make(chan Input, inputBuffer)
	c.shell = sh
	in := c.in
	c.mu.Unlock()

	conn := newConnLoop(c.api, c.clock, in)
	c.wg.Add(2)
	go func() {
		defer c.wg.Done()
		conn.Run(ctx)
	}()
	go func() {
		defer c.wg.Done()
		c.loop(ctx, sh, in)
	}()
}

// Stop cancels both loops and waits until they end. It is safe to call
// without Start and more than once.
//
// @created-by T018
func (c *Controller) Stop() {
	c.mu.Lock()
	cancel := c.cancel
	c.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	c.wg.Wait()
}

// renderer remembers what was sent to the shell last, so unchanged values are
// not sent again.
type renderer struct {
	sh      Shell
	done    bool
	icon    IconState
	tooltip string
	menu    Menu
}

// render calls SetIcon, SetTooltip and SetMenu for the values that changed.
func (r *renderer) render(s State) {
	icon, tooltip, menu := View(s)
	if !r.done || icon != r.icon {
		r.sh.SetIcon(icon)
		r.icon = icon
	}
	if !r.done || tooltip != r.tooltip {
		r.sh.SetTooltip(tooltip)
		r.tooltip = tooltip
	}
	if !r.done || !reflect.DeepEqual(menu, r.menu) {
		r.sh.SetMenu(menu)
		r.menu = menu
	}
	r.done = true
}

// loop is the render loop: one input in, Reduce, commands, render.
func (c *Controller) loop(ctx context.Context, sh Shell, in <-chan Input) {
	var (
		state    State
		rn       = &renderer{sh: sh}
		lastRead time.Time        // time of the last /status read
		timer    <-chan time.Time // fires when a throttled read is due
	)
	state.Conn = Conn{Phase: ConnConnecting}
	rn.render(state)

	// readStatus runs one /status read now.
	readStatus := func() Input {
		lastRead = c.clock.Now()
		timer = nil // this read serves every read that waited
		rctx, cancel := context.WithTimeout(ctx, readTimeout)
		defer cancel()
		st, err := c.api.Status(rctx)
		if err != nil {
			// The connection loop sees broken connections on its own.
			c.log.Debug("status read failed", "err", err)
			return nil
		}
		return StatusRead{Status: st, Now: c.clock.Now()}
	}
	readSources := func() Input {
		rctx, cancel := context.WithTimeout(ctx, readTimeout)
		defer cancel()
		src, err := c.api.Sources(rctx)
		if err != nil {
			c.log.Debug("sources read failed", "err", err)
			return nil
		}
		return SourcesRead{Sources: src}
	}

	// apply feeds one input and every input that its commands produce.
	apply := func(first Input) {
		queue := []Input{first}
		for len(queue) > 0 && ctx.Err() == nil {
			var cmds []Cmd
			state, cmds = Reduce(state, queue[0])
			queue = queue[1:]
			for _, cmd := range cmds {
				var got Input
				switch cmd.Kind {
				case CmdReadStatus:
					if cmd.Throttled {
						if wait := statusThrottle - c.clock.Now().Sub(lastRead); wait > 0 {
							if timer == nil {
								timer = c.clock.After(wait)
							}
							continue
						}
					}
					got = readStatus()
				case CmdReadSources:
					got = readSources()
				}
				if got != nil {
					queue = append(queue, got)
				}
			}
		}
	}

	for {
		select {
		case <-ctx.Done():
			return
		case v := <-in:
			apply(v)
		case id := <-sh.Clicks():
			c.click(ctx, sh, state, id)
		case <-timer:
			timer = nil
			if got := readStatus(); got != nil {
				apply(got)
			}
		}
		rn.render(state)
	}
}

// click handles one menu click. A click on a disabled item does nothing. A
// long action runs in its own goroutine, so the render loop never blocks.
//
// @created-by T035
// @modified-by T047
// @spec FR-023
// @spec FR-030
func (c *Controller) click(ctx context.Context, sh Shell, s State, id MenuItemID) {
	if id == MenuExit {
		// Exit leaves the daemon running: no Shutdown call. The shell calls
		// Stop from its exit hook after Quit.
		if c.quitting.CompareAndSwap(false, true) {
			sh.Quit()
		}
		return
	}
	if c.quitting.Load() {
		return // the tray is closing: start no new action
	}
	for _, it := range viewMenu(s).Items {
		if it.ID == id && !it.Enabled {
			return
		}
	}
	connected := s.Conn.Phase == ConnConnected
	run := func(f func()) {
		c.wg.Add(1)
		go func() {
			defer c.wg.Done()
			f()
		}()
	}
	switch id {
	case MenuSync:
		run(func() { c.doSync(ctx, sh) })
	case MenuPause:
		if s.Paused {
			run(func() { c.doPause(ctx, sh, "resume", c.api.Resume) })
		} else {
			run(func() { c.doPause(ctx, sh, "pause", c.api.Pause) })
		}
	case MenuLogs:
		dir := s.LogDir
		if dir == "" && c.logDirFallback != nil {
			dir = c.logDirFallback()
		}
		run(func() { c.doOpenLogs(sh, dir) })
	case MenuOpenUI:
		run(func() { c.doOpenUI(sh) })
	case MenuDaemon:
		run(func() { c.daemonAction(ctx, connected) })
	}
}

// doOpenUI opens the panel, or the TUI when no panel is found. It runs in its
// own goroutine (see click), so the 10 s wait for the panel never blocks the
// render loop. Messages never hold a token.
//
// @created-by T039
// @modified-by T041
// @spec FR-040
// @spec FR-041
// @spec FR-043
func (c *Controller) doOpenUI(sh Shell) {
	panel, searched := c.launcher.FindProgram("memortex-panel")
	if panel != "" {
		if err := c.launcher.OpenPanel(panel); err != nil {
			c.log.Warn("open panel failed", "err", err)
			sh.ShowMessage("The panel did not open: " + err.Error())
		}
		return
	}
	tui, searchedTUI := c.launcher.FindProgram("memortex-tui")
	if tui != "" {
		if err := c.launcher.OpenTUI(tui); err != nil {
			c.log.Warn("open tui failed", "err", err)
			sh.ShowMessage("The TUI did not open: " + err.Error())
		}
		return
	}
	for _, d := range searchedTUI {
		if !slices.Contains(searched, d) {
			searched = append(searched, d)
		}
	}
	sh.ShowMessage("Cannot find memortex-panel or memortex-tui. Searched: " + strings.Join(searched, ", ") + ".")
}

// doSync asks the daemon to sync all sources. A 409 "paused" and any other
// failure show one message. A good sync shows a message only when the answer
// lists sources that are off in the config.
//
// @created-by T035
// @modified-by T014
// @spec FR-030
// @spec FR-008
func (c *Controller) doSync(ctx context.Context, sh Shell) {
	rctx, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()
	ans, err := c.api.Sync(rctx, "")
	if ctx.Err() != nil {
		return
	}
	if err == nil {
		if len(ans.Off) > 0 {
			sh.ShowMessage(offMessage(ans.Off))
		}
		return
	}
	var apiErr *apiproto.APIError
	if errors.As(err, &apiErr) && apiErr.Code == apiproto.CodePaused {
		sh.ShowMessage("The daemon is paused. Choose Resume first.")
		return
	}
	c.log.Warn("sync failed", "err", err)
	sh.ShowMessage("Sync failed: " + err.Error() + ". Check the daemon log.")
}

// offMessage builds the message for the sources that did not sync because
// their collector is off in the config.
//
// @created-by T014
// @spec FR-008
func offMessage(names []string) string {
	clean := make([]string, len(names))
	for i, n := range names {
		clean[i] = oneLine(n)
	}
	return "Not synced, off in the config: " + strings.Join(clean, ", ") + "."
}

// doPause runs Pause or Resume and reports the result to the reducer.
//
// @created-by T035
// @spec FR-030
func (c *Controller) doPause(ctx context.Context, sh Shell, kind string,
	call func(context.Context) (apiproto.SyncAnswer, error),
) {
	rctx, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()
	_, err := call(rctx)
	if ctx.Err() != nil {
		return
	}
	if err != nil {
		c.log.Warn("pause or resume failed", "kind", kind, "err", err)
		sh.ShowMessage("Cannot " + kind + " the daemon: " + err.Error() + ".")
	}
	select {
	case c.in <- ActionDone{Kind: kind, Err: err}:
	case <-ctx.Done():
	}
}

// doOpenLogs opens the nearest existing parent of dir in the file manager.
//
// @created-by T035
// @spec FR-024
// @spec FR-030
func (c *Controller) doOpenLogs(sh Shell, dir string) {
	if dir == "" {
		sh.ShowMessage("The log folder is not known. Start the daemon first.")
		return
	}
	dir = nearestExisting(dir)
	if err := c.launcher.OpenFolder(dir); err != nil {
		c.log.Warn("open logs failed", "dir", dir, "err", err)
		sh.ShowMessage("Cannot open the log folder " + dir + ": " + err.Error() + ".")
	}
}

// nearestExisting returns dir, or its nearest parent that exists.
//
// @created-by T035
func nearestExisting(dir string) string {
	for {
		if st, err := os.Stat(dir); err == nil && st.IsDir() {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return dir
		}
		dir = parent
	}
}
