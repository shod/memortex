package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"syscall"
	"time"

	"github.com/shod/memortex/internal/api"
	"github.com/shod/memortex/internal/app/scheduler"
	"github.com/shod/memortex/internal/brainsync"
	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/exthost"
	"github.com/shod/memortex/internal/platform"
	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/internal/version"
	"github.com/shod/memortex/pkg/apiproto"
)

// API failure reasons (contracts/status-delta.md). They go to run.json
// (api_reason) and to the status report.
//
// @created-by T016
// @spec FR-008
const (
	apiReasonPortInUse   = "port_in_use"
	apiReasonListenError = "listen_error"
	apiReasonTokenError  = "token_error"
)

// wsaeAddrInUse is the Windows socket error "address already in use". The
// syscall.EADDRINUSE constant of the Windows build is not this value.
const wsaeAddrInUse = 10048

// apiState is the state of the API listener after start-up.
//
// @created-by T016
// @spec FR-001
type apiState struct {
	// State is apiproto.APIOn, APIOff or APIFailed.
	State string
	// Addr is the listen address, set only when State is "on".
	Addr string
	// Reason is the failure code, set only when State is "failed".
	Reason string
}

// apiHandle stops a running API server.
//
// @created-by T016
// @spec FR-008
type apiHandle struct {
	srv  *api.Server
	st   *store.Store // the read-only handle of the API, closed by stop
	done chan struct{}
}

// stop shuts the server down and waits for Serve to return. ctx limits the wait
// for open requests; when it ends, open connections are closed. A nil handle
// (API off or failed) does nothing.
//
// @created-by T016
// @spec FR-008
func (h *apiHandle) stop(ctx context.Context) error {
	if h == nil {
		return nil
	}
	err := h.srv.Shutdown(ctx)
	<-h.done
	// The store closes after Shutdown, so no request reads a closed store.
	if cerr := h.st.Close(); cerr != nil && err == nil {
		err = fmt.Errorf("close api store: %w", cerr)
	}
	return err
}

// apiControl holds what the control endpoints need from the daemon.
//
// @created-by T057
// @spec FR-020
// @spec FR-021
// @spec FR-023
type apiControl struct {
	sched    *scheduler.Scheduler
	pause    *pauseCache
	settings api.SettingsWriter
	stopper  api.Stopper
	// outcomes is the read-write store for POST /outcomes (T045).
	outcomes *store.Store
	// instOpt gives the read-only API store the own instance id (T032); nil
	// means no option.
	instOpt store.Option
	// exchange is the exchange Runner of POST /exchange; nil when sync.dir is
	// not set (T054).
	exchange *exchangeRunner
	// inst is this instance, shown in the exchange block of GET /status (T054).
	inst brainsync.Instance
	// wakeCards wakes the Runners that react to a new card (T018); nil in tests.
	wakeCards func()
	// wakeCarder wakes the card maker after a settings write; nil without a carder.
	wakeCarder func()
	// modHooks calls the card and note hooks of the modules (T024); nil when no module has one.
	modHooks *exthost.Hooks
	// quality is the quality Runner of POST /quality/rebuild (T020); nil in
	// tests.
	quality *qualityRunner
	// host holds the enabled modules; their routes join the API mux (T020). Nil when no module
	// is built in.
	host *exthost.Host
	// edition is the edition of the build, shown in GET /status; it comes from all built-in
	// modules, enabled or not (T002).
	//
	// @created-by T002
	edition string
}

// stopRequester starts the clean stop of the daemon for POST /shutdown. It acts
// like the first stop signal: it cancels the run with errStopRequest. The cancel
// of a context with a cause is idempotent and goroutine-safe, and it never
// forces a stop, so a repeated request during the stop changes nothing.
//
// @created-by T032
// @spec FR-025
type stopRequester struct {
	logger *slog.Logger
	cancel func(error)
}

// RequestStop cancels the run and then logs "stop requested" with the reason.
// The cancel comes first: a log call that blocks must not stop the start of the
// stop sequence and its watchdog. A repeated call logs again but the first
// cancel cause stays.
//
// @created-by T032
// @spec FR-025
func (s stopRequester) RequestStop(reason string) {
	s.cancel(errStopRequest)
	s.logger.Info("stop requested", "reason", reason)
}

// startAPI starts the local API (FR-001). With api_port = 0 it does nothing.
// A failure (token error, busy port, other listen error) is logged once and
// returned as the "failed" state: the daemon keeps running without the API
// (FR-008). The log record never carries the token.
//
// The listener binds 127.0.0.1 only.
//
// The API opens its own read-only store handle (FR-019), like `status` does.
// Its reads never wait for the single write connection of the daemon store.
// stop closes the handle after Shutdown. If the open fails, the API is
// "failed" with the listen_error reason.
//
// @created-by T016
// @spec FR-001
// @spec FR-003
// @spec FR-008
// ctl connects the control endpoints: the scheduler (manual syncs), the pause
// cache, and the read-write settings writer. PATCH /settings writes through
// ctl.settings, while reads use the read-only handle above.
//
// @created-by T016
// @modified-by T057
// @modified-by T032
// @modified-by T045
// @modified-by T020
// @modified-by T029
// @modified-by T016
// @modified-by T022
// @spec FR-019
// @spec FR-020
// @spec FR-021
// @spec FR-023
// @spec FR-024
// @spec FR-060
// @spec 042-agent-collector-switch/FR-009
func startAPI(ctx context.Context, cfg config.Config, logger *slog.Logger, hub *api.Hub, ctl apiControl) (*apiHandle, apiState) {
	if cfg.APIPort == 0 {
		return nil, apiState{State: apiproto.APIOff}
	}
	fail := func(reason string, err error) (*apiHandle, apiState) {
		logger.Error("api start failed", "reason", reason, "port", cfg.APIPort, "error", err.Error())
		return nil, apiState{State: apiproto.APIFailed, Reason: reason}
	}

	token, err := api.LoadOrCreateToken(config.TokenPath(cfg.ConfigPath))
	if err != nil {
		return fail(apiReasonTokenError, err)
	}

	addr := net.JoinHostPort("127.0.0.1", strconv.Itoa(cfg.APIPort))
	ln, err := (&net.ListenConfig{}).Listen(ctx, "tcp", addr)
	if err != nil {
		if isAddrInUse(err) {
			return fail(apiReasonPortInUse, err)
		}
		return fail(apiReasonListenError, err)
	}
	openOpts := []store.Option{store.WithLogger(logger)}
	if ctl.instOpt != nil {
		openOpts = append(openOpts, ctl.instOpt)
	}
	st, err := store.Open(ctx, config.StorePath(cfg.DataDir), store.ReadOnly, openOpts...)
	if err != nil {
		_ = ln.Close()
		return fail(apiReasonListenError, fmt.Errorf("open api store: %w", err))
	}

	var outcomes api.OutcomeRecorder
	if ctl.outcomes != nil {
		rec := newOutcomeRecorder(ctl.outcomes, hub, logger)
		rec.wake = ctl.wakeCards
		rec.hooks = ctl.modHooks
		outcomes = rec
	}
	var notes api.NoteRecorder
	if ctl.outcomes != nil {
		rec := newNoteRecorder(ctl.outcomes, hub, logger)
		rec.pub.wake = ctl.wakeCards
		rec.pub.hooks = ctl.modHooks
		notes = rec
	}
	var links api.LinkRejecter
	if ctl.outcomes != nil {
		links = newLinkRejecter(ctl.outcomes)
	}
	var mcpFailures api.MCPFailureRecorder
	if ctl.outcomes != nil {
		mcpFailures = newMCPFailureRecorder(ctl.outcomes)
	}
	var feedback api.FeedbackRecorder
	if ctl.outcomes != nil {
		rec := newFeedbackRecorder(ctl.outcomes, hub, logger, defaultFeedbackReasonMax)
		rec.reasonMaxFn = func(ctx context.Context) int { return readFeedbackReasonMax(ctx, ctl.outcomes) }
		feedback = rec
	}
	var usage api.UsageRecorder
	if ctl.outcomes != nil {
		usage = newUsageRecorder(ctl.outcomes)
	}
	var rebuilder api.QualityRebuilder
	if ctl.quality != nil {
		rebuilder = ctl.quality
	}
	var prober api.WriteProber
	if ctl.outcomes != nil {
		prober = ctl.outcomes
	}
	srv := api.New(
		api.Deps{
			OffKinds:     cfg.Collectors.OffKinds(),
			DerivedKinds: ctl.host.DerivedSourceKinds(),
			Probe:        prober,
			Status:       statusSource{cfg: cfg, addr: addr, started: ownStartTime(cfg), st: st, inst: ctl.inst, host: ctl.host, edition: ctl.edition},
			Store:        st,
			Settings:     wakingSettings(ctl.settings, ctl.wakeCarder),
			Syncer:       schedulerSyncer{sched: ctl.sched, st: st},
			Pauser:       ctl.pause,
			Stopper:      ctl.stopper,
			Outcomes:     outcomes,
			Notes:        notes,
			Links:        links,
			MCPFailures:  mcpFailures,
			Exchange:     exchangeAPI{r: ctl.exchange},
			Quality:      rebuilder,
			Feedback:     feedback,
			Usage:        usage,
			Events:       hub,
			Version:      version.Version,
		},
		api.WithToken(token),
		api.WithTeamOnly(isTeamOnly(cfg)),
		api.WithPort(cfg.APIPort),
		api.WithLogger(logger),
		api.WithRoutes(moduleRoutes(ctl.host)),
	)
	h := &apiHandle{srv: srv, st: st, done: make(chan struct{})}
	go func() {
		defer close(h.done)
		// Serve ends with nil after Shutdown. Another error is logged once.
		if err := srv.Serve(context.WithoutCancel(ctx), ln); err != nil {
			logger.Error("api serve failed", "error", err.Error())
		}
	}()
	logger.Info("api listening", "addr", addr)
	return h, apiState{State: apiproto.APIOn, Addr: addr}
}

// publishEvent sends one event to the hub. attrs become the JSON object in
// Data. A nil hub (no API) or an attrs value that cannot be marshaled drops the
// event. It never blocks (Hub.Publish does not).
//
// @created-by T036
// @spec FR-031
func publishEvent(hub *api.Hub, name string, attrs map[string]any) {
	if hub == nil {
		return
	}
	if attrs == nil {
		attrs = map[string]any{}
	}
	data, err := json.Marshal(attrs)
	if err != nil {
		return
	}
	hub.Publish(apiproto.Event{Name: name, Data: data})
}

// schedulerEvents returns the scheduler receiver that publishes to the hub. A
// sync.finished event that saw new or updated items also calls wakeExport (when
// not nil), so the Obsidian export and the exchange Runners start their quiet
// time. An empty sync does not: the file watcher syncs every minute, and an
// idle one would start both Runners every minute. The 15-minute timer of each
// Runner stays as the safety net. This does not depend on the hub, so it works
// with the API off.
//
// @created-by T036
// @modified-by T021
// @spec FR-031
// @spec 010-obsidian-export/FR-013
func schedulerEvents(hub *api.Hub, wakeExport func()) func(scheduler.Event) {
	return func(ev scheduler.Event) {
		publishEvent(hub, ev.Name, ev.Attrs)
		if ev.Name == apiproto.EventSyncFinished && wakeExport != nil && syncChangedItems(ev.Attrs) {
			wakeExport()
		}
	}
}

// syncChangedItems reports whether the sync.finished attributes show new or
// updated items. Missing or unknown values count as no change.
func syncChangedItems(attrs map[string]any) bool {
	for _, key := range []string{"items_new", "items_updated"} {
		switch n := attrs[key].(type) {
		case int:
			if n > 0 {
				return true
			}
		case int64:
			if n > 0 {
				return true
			}
		}
	}
	return false
}

// warningEventName maps a warning kind to its event name. Other kinds give no
// event (contracts/events.md).
//
// @created-by T036
// @spec FR-031
func warningEventName(kind string) (string, bool) {
	switch kind {
	case "format":
		return apiproto.EventFormatWarning, true
	case "retention":
		return apiproto.EventRetentionWarning, true
	}
	return "", false
}

// warningHook returns the store hook that publishes format and retention
// warnings. The event carries only the source name and the message. The store
// sets the source name (SourceWarning.SourceName) in the RaiseWarning
// transaction, so the hook does no I/O and never blocks.
//
// @created-by T036
// @spec FR-030
// @spec FR-031
func warningHook(hub *api.Hub) func(store.SourceWarning) {
	return func(w store.SourceWarning) {
		name, ok := warningEventName(w.Kind)
		if !ok {
			return
		}
		publishEvent(hub, name, map[string]any{"source": w.SourceName, "message": w.Message})
	}
}

// isAddrInUse reports whether err means that the port is already taken.
//
// @created-by T016
// @spec FR-008
func isAddrInUse(err error) bool {
	if errors.Is(err, syscall.EADDRINUSE) {
		return true
	}
	var errno syscall.Errno
	return errors.As(err, &errno) && uintptr(errno) == wsaeAddrInUse
}

// ownStartTime returns the start time the daemon wrote to run.json, or now when
// run.json cannot be read.
//
// @created-by T016
// @spec FR-010
func ownStartTime(cfg config.Config) time.Time {
	if ri, err := ReadRunInfo(config.RunInfoPath(cfg.DataDir)); err == nil && !ri.StartedAt.IsZero() {
		return ri.StartedAt
	}
	return time.Now().UTC()
}

// statusSource answers GET /status from the same store data as
// `memortex status --json` (FR-010).
//
// @created-by T016
// @spec FR-010
type statusSource struct {
	cfg     config.Config
	addr    string
	started time.Time
	// st is the read-only API store that holds the exchange state; nil gives an
	// exchange block with the enabled flag only (T054).
	st   *store.Store
	inst brainsync.Instance
	// host holds the enabled modules; their status functions add the modules block. Nil means
	// no module.
	//
	// @created-by T029
	host *exthost.Host
	// edition is the edition of the build (apiproto.EditionCommunity or EditionEnterprise).
	//
	// @created-by T002
	edition string
}

// Status builds the answer of GET /status. The store is read the same way as
// the status command does it: a read-only open.
//
// @created-by T016
// @modified-by T031
// @modified-by T014
// @modified-by T021
// @modified-by T021
// @spec FR-010
// @spec FR-024
// @spec FR-011
// @spec 042-agent-collector-switch/FR-009
// @modified-by T029
// @modified-by T002
func (s statusSource) Status(ctx context.Context) (apiproto.Status, error) {
	r := StatusReport{StorePath: config.StorePath(s.cfg.DataDir), bundleSet: s.cfg.BundlePath != "", collectors: s.cfg.Collectors}
	if err := fillStoreStatus(ctx, &r, nil, s.cfg.Due, s.cfg.InstanceMode, s.host); err != nil {
		return apiproto.Status{}, fmt.Errorf("read status: %w", err)
	}
	st := apiStatusFromReport(r, s.started, s.addr)
	st.LogDir = filepath.Dir(config.LogPath(s.cfg.DataDir))
	st.Exchange = s.exchangeStatus(ctx)
	st.Info = s.daemonInfo()
	st.Edition = s.edition
	return st, nil
}

// daemonInfo builds the info object of GET /status from the config. It makes
// one os.Stat call per request for config_exists. It never reads the token
// file: only the token path is returned.
//
// @created-by T014
// @spec FR-011
// @spec FR-015
func (s statusSource) daemonInfo() *apiproto.DaemonInfo {
	fi, err := os.Stat(s.cfg.ConfigPath)
	return &apiproto.DaemonInfo{
		ConfigPath:   s.cfg.ConfigPath,
		ConfigExists: err == nil && fi.Mode().IsRegular(),
		DataDir:      s.cfg.DataDir,
		LogPath:      config.LogPath(s.cfg.DataDir),
		TokenPath:    config.TokenPath(s.cfg.ConfigPath),
		APIPort:      s.cfg.APIPort,
		InstanceName: s.cfg.InstanceName,
		SyncDir:      s.cfg.SyncDir,
	}
}

// exchangeStatus builds the exchange block of GET /status. It is always set:
// without sync.dir it holds enabled=false only. A store error leaves the
// instance and drops the last run and the warnings.
//
// @created-by T054
// @modified-by T058
// @spec FR-017
func (s statusSource) exchangeStatus(ctx context.Context) *apiproto.ExchangeStatus {
	return buildExchangeStatus(ctx, s.st, exchangeSyncDir(s.cfg), s.inst, s.cfg.SyncExportProjects)
}

// exchangeSyncDir returns the sync folder that the status reports. Team-only mode builds no
// exchange (no import, no runner), so the status reports the exchange as off: an empty folder.
//
// @created-by phase-5-review
// @spec FR-025
func exchangeSyncDir(cfg config.Config) string {
	if isTeamOnly(cfg) {
		return ""
	}
	return cfg.SyncDir
}

// buildExchangeStatus maps the exchange state of the store to the exchange
// object of GET /status. The status command and GET /status share it. It
// returns enabled=false only when syncDir is empty. A nil store or a store
// error leaves the instance and drops the last run and the warnings.
//
// exportProjects is the export filter (sync.export_projects). The result
// carries it only when the exchange is on and the list is not empty, so the
// JSON omits it for an unfiltered export.
//
// @created-by T058
// @modified-by T017
// @modified-by T019
// @spec FR-017
func buildExchangeStatus(ctx context.Context, st *store.Store, syncDir string, inst brainsync.Instance, exportProjects []string) *apiproto.ExchangeStatus {
	if syncDir == "" {
		return &apiproto.ExchangeStatus{}
	}
	out := &apiproto.ExchangeStatus{
		Enabled:  true,
		Instance: &apiproto.ExchangeInstance{ID: inst.ID, Name: inst.Name},
	}
	if len(exportProjects) > 0 {
		out.ExportProjects = append([]string(nil), exportProjects...)
	}
	if st == nil {
		return out
	}
	res, err := st.ExchangeStatus(ctx)
	if err != nil {
		return out
	}
	if res.Found {
		out.LastRun = &apiproto.ExchangeLastRun{
			FinishedAt: apiproto.Time{Time: res.State.FinishedAt},
			Status:     res.State.Status,
			Trigger:    res.State.Trigger,
			Export: apiproto.ExchangeExport{
				Written: res.State.Written, Updated: res.State.Updated,
				Removed: res.State.Removed, Tombstones: res.State.TombstonesWritten,
			},
			Import: apiproto.ExchangeImport{
				Imported: res.State.Imported, Updated: res.State.ImportUpdated, Deleted: res.State.Deleted,
				Unchanged: res.State.Unchanged, Skipped: res.State.Skipped, Failed: res.State.Failed,
			},
		}
	}
	out.WarningsTotal = res.WarningsTotal
	for _, w := range res.Warnings {
		raised := apiproto.Time{Time: w.RaisedAt}
		out.Warnings = append(out.Warnings, apiproto.ExchangeWarning{
			Folder: w.Folder, Path: w.RelPath, Kind: w.Kind, Message: w.Message, RaisedAt: &raised,
		})
	}
	return out
}

// exchangeAPI runs POST /exchange with the exchange Runner of the daemon.
//
// @created-by T054
// @spec FR-020
type exchangeAPI struct {
	r *exchangeRunner // nil when sync.dir is not set
}

// Exchange runs one manual exchange and records its state like a timer run. It
// returns api.ErrExchangeOff without a Runner, and api.ErrExchangeBusy when
// another run holds the exchange lock.
//
// @created-by T054
// @spec FR-020
func (a exchangeAPI) Exchange(ctx context.Context) (apiproto.ExchangeResult, error) {
	if a.r == nil {
		return apiproto.ExchangeResult{}, api.ErrExchangeOff
	}
	started := time.Now()
	rep, err := a.r.run(ctx)
	if errors.Is(err, platform.ErrLocked) {
		return apiproto.ExchangeResult{}, api.ErrExchangeBusy
	}
	if ctx.Err() == nil {
		a.r.recordRun(ctx, "manual", started, rep, err)
	}
	if err != nil {
		return apiproto.ExchangeResult{}, err
	}
	return exchangeResult(rep), nil
}

// exchangeResult maps a run report to the answer of POST /exchange. The counts
// follow recordExchange: skipped is the late, refused and filtered cards;
// failed is the notes that were not written and the cards that failed the rules.
//
// @created-by T054
// @modified-by T016
// @spec FR-020
func exchangeResult(rep brainsync.Report) apiproto.ExchangeResult {
	res := apiproto.ExchangeResult{
		Skipped: rep.Skipped,
		Export: apiproto.ExchangeExport{
			Written: rep.Export.Notes.Written, Updated: rep.Export.Notes.Updated,
			Removed: rep.Export.Notes.Removed, Tombstones: rep.Export.Tombstones, Filtered: rep.Export.FilteredOut,
		},
		Import: apiproto.ExchangeImport{
			Imported: rep.Import.Created, Updated: rep.Import.Updated, Deleted: rep.Import.Deleted,
			Unchanged: rep.Import.Unchanged,
			Skipped:   rep.Import.Blocked + rep.Import.Refused + rep.Filtered,
			Failed:    rep.Export.Notes.Failed + rep.Import.Invalid,
		},
		DurationMS: rep.Duration.Milliseconds(),
		Warnings:   make([]apiproto.ExchangeWarning, 0, len(rep.Warnings)),
	}
	for _, w := range rep.Warnings {
		res.Warnings = append(res.Warnings, apiproto.ExchangeWarning{
			Folder: w.Folder, Path: w.RelPath, Kind: w.Kind, Message: w.Message,
		})
	}
	return res
}

// apiStatusFromReport maps the status report of this process to the API answer.
//
// @created-by T016
// @modified-by T057
// @modified-by T047
// @modified-by T021
// @modified-by T027
// @modified-by T021
// @spec FR-010
// @spec FR-021
// @spec 042-agent-collector-switch/FR-009
// @modified-by T029
func apiStatusFromReport(r StatusReport, started time.Time, addr string) apiproto.Status {
	st := apiproto.Status{
		State:     "running",
		Paused:    r.Paused,
		Version:   version.Version,
		StartedAt: apiproto.Time{Time: started},
		PID:       os.Getpid(),
		API:       apiproto.APIStatus{State: apiproto.APIOn, Addr: addr},
		Warnings:  []apiproto.WarningDTO{},

		MCPFailures:   r.MCPFailures,
		Quality:       r.Quality,
		Scope:         r.Scope,
		Profiles:      r.Profiles,
		Markdown:      r.Markdown,
		Due:           r.Due,
		CollectorsOff: r.CollectorsOff,
		Modules:       r.Modules,
	}
	if r.CardsTotal != nil {
		st.CardsTotal = *r.CardsTotal
	}
	if r.LastSyncAt != nil {
		st.LastSyncAt = &apiproto.Time{Time: *r.LastSyncAt}
	}
	if c := r.Carder; c != nil {
		st.Queue = apiproto.StatusQueue{Pending: c.Queue.Pending, Processing: c.Queue.Processing, Failed: c.Queue.Failed}
		st.Carder = apiproto.CarderStatus{State: c.State, TodayCards: c.Today.Cards, TodayUSD: c.Today.CostUSD}
		if c.ResumeAt != nil {
			st.Carder.ResumeAt = &apiproto.Time{Time: *c.ResumeAt}
		}
	}
	for _, src := range r.Sources {
		for _, w := range src.Warnings {
			st.Warnings = append(st.Warnings, apiproto.WarningDTO{
				Source: src.Name, Kind: w.Kind, Message: w.Message, RaisedAt: apiproto.Time{Time: w.RaisedAt},
			})
		}
	}
	return st
}

// qualityStatus maps the store quality summary to the quality field of
// GET /status.
//
// @created-by T019
// @spec FR-008
func qualityStatus(s store.QualitySummary) *apiproto.QualityStatus {
	out := &apiproto.QualityStatus{
		Status: s.Status, ErrorClass: s.ErrorClass, ThinPct: s.ThinPct, DupGroups: s.DupGroups, Unused: s.Unused, Wrong: s.Wrong,
	}
	if s.BuiltAt != nil {
		out.BuiltAt = &apiproto.Time{Time: *s.BuiltAt}
	}
	return out
}

// applyAPIState copies the API state into ri: api_addr when the API listens,
// api_state and api_reason when it failed (the `status` process reads them).
//
// @created-by T016
// @spec FR-001
// @spec FR-008
func applyAPIState(ri *RunInfo, s apiState) {
	ri.APIAddr, ri.APIState, ri.APIReason = "", "", ""
	switch s.State {
	case apiproto.APIOn:
		ri.APIAddr = s.Addr
	case apiproto.APIFailed:
		ri.APIState, ri.APIReason = s.State, s.Reason
	}
}

// publishAPIState rewrites run.json with the API state.
//
// @created-by T016
// @spec FR-001
func publishAPIState(runPath string, s apiState) error {
	ri, err := ReadRunInfo(runPath)
	if err != nil {
		return err
	}
	applyAPIState(&ri, s)
	return retryRunInfoOp(func() error { return WriteRunInfo(runPath, ri) })
}
