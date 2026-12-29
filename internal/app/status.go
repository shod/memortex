package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/shod/memortex/internal/brainsync"
	"github.com/shod/memortex/internal/carder"
	"github.com/shod/memortex/internal/carder/codexcli"
	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/exthost"
	"github.com/shod/memortex/internal/mcpserver"
	"github.com/shod/memortex/internal/platform"
	"github.com/shod/memortex/internal/queue"
	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/pkg/apiproto"
	"github.com/shod/memortex/pkg/redact"
)

// LockProbe reports whether the run lock is held. It does not keep the lock.
//
// @created-by T017
// @spec FR-004
type LockProbe interface {
	Held(lockPath string) (bool, error)
}

// AutostartInfo describes the autostart record of the current platform.
//
// @created-by T017
// @spec FR-004
type AutostartInfo struct {
	Supported    bool   `json:"supported"`
	Installed    bool   `json:"installed"`
	Command      string `json:"command"`
	TargetExists bool   `json:"target_exists"`
}

// AutostartStatus reads the autostart record.
//
// @created-by T017
// @spec FR-004
type AutostartStatus interface {
	Status() (AutostartInfo, error)
}

// SourceStatus is one source in the status report.
//
// @created-by T017
// @spec FR-004
type SourceStatus struct {
	ID         int64      `json:"id"`
	Name       string     `json:"name"`
	Kind       string     `json:"kind"`
	Enabled    bool       `json:"enabled"`
	IntervalS  int        `json:"interval_s"`
	LastSyncAt *time.Time `json:"last_sync_at,omitempty"`
	LastStatus string     `json:"last_status,omitempty"`
	// Backfill is set only while processed < total.
	Backfill *BackfillStatus `json:"backfill,omitempty"`
	// Warnings lists the active warnings of the source; always present in JSON.
	Warnings []WarningStatus `json:"warnings"`
	// DisabledByConfig is true when the collector of this kind is off in the config.
	// Then LastStatus, Backfill and Warnings are empty; LastSyncAt stays.
	//
	// @created-by T021
	// @spec FR-009
	DisabledByConfig bool `json:"disabled_by_config,omitempty"`
	// Internal is true for a source that the store fills on demand (notes, outcomes, cases,
	// brain sync), not a scheduler job. It keeps IntervalS in the JSON for old consumers.
	//
	// @created-by T005
	// @spec tiny/261207-internal-sources
	Internal bool `json:"internal,omitempty"`
	// Cards is the number of cards of an internal source. It is left out when the counts are
	// hidden (team-only mode with a bundle state that is not ok).
	//
	// @created-by T005
	// @spec tiny/261207-internal-sources
	Cards int `json:"cards,omitempty"`
	// LastWriteAt is the newest item write of an internal source (UTC). It is left out when the
	// source has no item or the counts are hidden.
	//
	// @created-by T005
	// @spec tiny/261207-internal-sources
	LastWriteAt *time.Time `json:"last_write_at,omitempty"`
}

// WarningStatus is one active source warning in the status report.
//
// @created-by T042
// @spec FR-023
type WarningStatus struct {
	Kind     string    `json:"kind"`
	Message  string    `json:"message"`
	RaisedAt time.Time `json:"raised_at"`
}

// BackfillStatus is the backfill progress of a source, counted in files
// (one file is one session).
//
// @created-by T032
// @spec FR-026
type BackfillStatus struct {
	Processed int `json:"processed"`
	Total     int `json:"total"`
}

// CarderReport is the carder part of the status report (contracts/status-output.md).
// It is present when the store is present.
//
// @created-by T035
// @spec FR-025
type CarderReport struct {
	State    string       `json:"state"`
	Reason   string       `json:"reason,omitempty"`
	ResumeAt *time.Time   `json:"resume_at,omitempty"`
	Provider string       `json:"provider"`
	Model    string       `json:"model"`
	Queue    CarderQueue  `json:"queue"`
	Today    CarderToday  `json:"today"`
	Limits   CarderLimits `json:"limits"`
}

// CarderQueue holds the segment counts of the carder report.
//
// @created-by T035
// @spec FR-025
type CarderQueue struct {
	Pending     int `json:"pending"`
	Processing  int `json:"processing"`
	Failed      int `json:"failed"`
	FailedFinal int `json:"failed_final"`
}

// CarderToday is the usage of the local budget day.
//
// @created-by T035
// @spec FR-019
type CarderToday struct {
	Day     string  `json:"day"`
	Cards   int     `json:"cards"`
	CostUSD float64 `json:"cost_usd"`
	Calls   int     `json:"calls"`
}

// CarderLimits are the daily limits of the carder report.
//
// @created-by T035
// @spec FR-019
type CarderLimits struct {
	DailyCards int     `json:"daily_cards"`
	DailyUSD   float64 `json:"daily_usd"`
}

// StatusReport is the output of the status command. The store counters are
// pointers, so they are omitted when the store is not present.
//
// @created-by T017
// @spec FR-004
type StatusReport struct {
	Running       bool           `json:"running"`
	PID           int            `json:"pid,omitempty"`
	StartedAt     *time.Time     `json:"started_at,omitempty"`
	Version       string         `json:"version,omitempty"`
	ConfigPath    string         `json:"config_path"`
	DataDir       string         `json:"data_dir"`
	StorePath     string         `json:"store_path"`
	LogPath       string         `json:"log_path"`
	StorePresent  bool           `json:"store_present"`
	SchemaVersion *int           `json:"schema_version,omitempty"`
	CardsTotal    *int           `json:"cards_total,omitempty"`
	QueuePending  *int           `json:"queue_pending,omitempty"`
	QueueFailed   *int           `json:"queue_failed,omitempty"`
	LastSyncAt    *time.Time     `json:"last_sync_at,omitempty"`
	Sources       []SourceStatus `json:"sources,omitempty"`
	Autostart     AutostartInfo  `json:"autostart"`
	// CollectorsOff has one entry per collector that is off in the config, also for a
	// kind with no source row. Without a store the counts are zero. It is left out when
	// no collector is off.
	//
	// @created-by T021
	// @spec FR-009
	CollectorsOff []apiproto.CollectorOff `json:"collectors_off,omitempty"`
	// Carder is omitted when the store is not present.
	//
	// @created-by T035
	// @modified-by T038
	Carder *CarderReport `json:"carder,omitempty"`
	// API is the state of the local API listener. It is nil when the daemon
	// is not running.
	//
	// @created-by T016
	// @spec FR-001
	API *apiproto.APIStatus `json:"api,omitempty"`
	// Paused is true while the user pause is on. It comes from the store, so the
	// status command and GET /status agree, also when the daemon is not running.
	//
	// @created-by T057
	// @spec FR-021
	Paused bool `json:"paused"`
	// PausedSince is the pause start time; nil when not paused or unknown. It is
	// shown in the text form only.
	//
	// @created-by T057
	// @spec FR-021
	PausedSince *time.Time `json:"-"`
	// MCPFailures counts the failed MCP tool calls of the last 24 hours and
	// shows the last one. It comes from the store, so it is the same with and
	// without a running daemon.
	//
	// @created-by T051
	// @spec FR-052
	MCPFailures apiproto.MCPFailures `json:"mcp_failures"`
	// Exchange is the card exchange block. It has the same shape as the exchange
	// object of GET /status; BuildStatus fills it from the store.
	//
	// @created-by T057
	// @spec FR-017
	Exchange *apiproto.ExchangeStatus `json:"exchange,omitempty"`
	// Quality is the card quality summary of the store; nil when it was not read.
	// `status --json` leaves it out (contracts/cli.md adds only the text line);
	// GET /status carries it as apiproto.Status.Quality.
	//
	// @created-by T019
	// @spec FR-008
	Quality *apiproto.QualityStatus `json:"-"`
	// Scope is the scope isolation block: the bundle state and the card counts
	// per scope. nil when the store is not present.
	//
	// @created-by T028
	// @spec FR-025
	Scope *apiproto.ScopeStatus `json:"scope,omitempty"`
	// Profiles is the prompt profile block. It is nil when no bundle path is set
	// (intent SC-9) or when the store is not present.
	//
	// @created-by T023
	// @spec FR-017
	Profiles *apiproto.ProfilesStatus `json:"profiles,omitempty"`
	// bundleSet is true when bundle.path is set; only then fillStoreStatus reads Profiles.
	//
	// @created-by T023
	bundleSet bool
	// collectors holds the switches of the [collectors] table; fillStoreStatus applies them.
	//
	// @created-by T021
	collectors config.Collectors
	// Markdown lists the enabled markdown sources with their counters. It is empty when no
	// markdown source is enabled. The roots are masked.
	//
	// @created-by T047
	// @spec FR-029
	Markdown []apiproto.MarkdownSourceStatus `json:"markdown,omitempty"`
	// Due is the due items summary: the count of overdue notes. It is nil when no markdown source
	// is enabled.
	//
	// @created-by T021
	// @spec FR-023
	Due *apiproto.DueStatus `json:"due,omitempty"`
	// ConfigProblems lists the [markdown] config problems as "config error: file:line:column: text"
	// lines. A broken entry is disabled; this is where the user sees why. The text is masked
	// with the key redactor and cut to one line.
	//
	// @created-by phase-8-review
	// @spec FR-007
	ConfigProblems []string `json:"config_problems,omitempty"`
	// Modules holds the JSON blocks of the module status functions, by module name. A module
	// whose function failed has no block.
	//
	// @created-by T029
	Modules map[string]json.RawMessage `json:"modules,omitempty"`
	// moduleLines are the text lines of the modules; WriteText prints them after the core lines.
	//
	// @created-by T029
	moduleLines []string
}

// MarshalJSON writes the report. When the store is present, last_sync_at (null
// when the store has no finished sync) and sources ([] when the store has no
// sources) are always written, so a consumer can tell "never synced" from a
// missing field. When the store is not present, both stay omitted.
//
// @created-by T021
// @spec FR-004
func (r StatusReport) MarshalJSON() ([]byte, error) {
	type plain StatusReport
	if !r.StorePresent {
		return json.Marshal(plain(r))
	}
	sources := r.Sources
	if sources == nil {
		sources = []SourceStatus{}
	}
	return json.Marshal(struct {
		plain
		LastSyncAt *time.Time     `json:"last_sync_at"`
		Sources    []SourceStatus `json:"sources"`
	}{plain: plain(r), LastSyncAt: r.LastSyncAt, Sources: sources})
}

// osLockProbe is the LockProbe of the real commands: it tests the OS lock
// itself, so a stale run.json of a killed daemon never reads as running.
//
// @created-by T026
// @spec FR-004
// @spec FR-015
type osLockProbe struct{}

// Held reports whether another process holds the lock at lockPath.
//
// @created-by T026
// @spec FR-004
// @spec FR-015
func (osLockProbe) Held(lockPath string) (bool, error) {
	return platform.ProbeLock(lockPath)
}

// BuildStatus collects the status report. It never creates the data folder or
// the store: the store is opened read-only, and only when its file exists.
//
// @created-by T017
// @modified-by T021
// @modified-by T029
// @modified-by T058
// @modified-by T021
// @modified-by T021
// @spec FR-004
// @spec FR-017
// @spec 042-agent-collector-switch/FR-009
func BuildStatus(ctx context.Context, cfg config.Config, probe LockProbe, autostart AutostartStatus) (StatusReport, error) {
	return buildStatus(ctx, cfg, probe, autostart, nil)
}

// buildStatus is BuildStatus with the module host; the status functions of its modules add
// their lines and blocks. A nil host means no module.
//
// @created-by T029
func buildStatus(ctx context.Context, cfg config.Config, probe LockProbe, autostart AutostartStatus, host *exthost.Host) (StatusReport, error) {
	r := StatusReport{
		ConfigPath: cfg.ConfigPath,
		DataDir:    cfg.DataDir,
		StorePath:  config.StorePath(cfg.DataDir),
		LogPath:    config.LogPath(cfg.DataDir),
		bundleSet:  cfg.BundlePath != "",
		collectors: cfg.Collectors,
	}
	// Without a store the off kinds are listed with zero counts.
	for _, kind := range cfg.Collectors.OffKinds() {
		r.CollectorsOff = append(r.CollectorsOff, apiproto.CollectorOff{Kind: kind})
	}
	r.ConfigProblems = markdownProblemTexts(cfg)

	held, err := probe.Held(config.LockPath(cfg.DataDir))
	if err != nil {
		return StatusReport{}, fmt.Errorf("check run lock: %w", err)
	}
	if held {
		r.Running = true
		// A missing or broken run.json leaves the details empty; the lock decides.
		if ri, err := ReadRunInfo(config.RunInfoPath(cfg.DataDir)); err == nil {
			r.PID = ri.PID
			started := ri.StartedAt
			r.StartedAt = &started
			r.Version = ri.Version
		}
		r.API = apiFromRunInfo(config.RunInfoPath(cfg.DataDir))
	}

	if autostart != nil {
		info, err := autostart.Status()
		if err != nil {
			return StatusReport{}, fmt.Errorf("read autostart: %w", err)
		}
		r.Autostart = info
	}

	// The instance file is only read: the status command never creates it.
	inst, err := brainsync.LoadInstance(cfg.DataDir, cfg.InstanceName)
	if err != nil {
		inst = brainsync.Instance{Name: cfg.InstanceName}
	}
	ex := &exchangeInput{syncDir: exchangeSyncDir(cfg), inst: inst, exportProjects: cfg.SyncExportProjects}
	r.Exchange = buildExchangeStatus(ctx, nil, ex.syncDir, ex.inst, ex.exportProjects)

	if _, err := os.Stat(r.StorePath); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return r, nil
		}
		return StatusReport{}, fmt.Errorf("check store: %w", err)
	}
	if err := fillStoreStatus(ctx, &r, ex, cfg.Due, cfg.InstanceMode, host); err != nil {
		return StatusReport{}, err
	}
	return r, nil
}

// markdownProblemTexts returns the [markdown] config problems of cfg as one-line texts, masked
// with the key redactor (no high_entropy rule), as the folder roots are. It returns nil when
// there is no problem.
//
// @created-by phase-8-review
// @spec FR-007
func markdownProblemTexts(cfg config.Config) []string {
	if len(cfg.MarkdownProblems) == 0 {
		return nil
	}
	out := make([]string, 0, len(cfg.MarkdownProblems))
	for _, p := range cfg.MarkdownProblems {
		out = append(out, oneLineText(redact.Secrets().Redact(p.Error()).Text))
	}
	return out
}

// apiFromRunInfo reads the API state of the running daemon from run.json: an
// address means "on", api_state "failed" means failed, anything else is "off".
//
// @created-by T016
// @spec FR-001
// @spec FR-008
func apiFromRunInfo(path string) *apiproto.APIStatus {
	ri, err := ReadRunInfo(path)
	switch {
	case err == nil && ri.APIAddr != "":
		return &apiproto.APIStatus{State: apiproto.APIOn, Addr: ri.APIAddr}
	case err == nil && ri.APIState == apiproto.APIFailed:
		return &apiproto.APIStatus{State: apiproto.APIFailed, Reason: ri.APIReason}
	default:
		return &apiproto.APIStatus{State: apiproto.APIOff}
	}
}

// apiStatusText describes the API state for the API text line.
//
// @created-by T016
// @spec FR-001
func apiStatusText(a *apiproto.APIStatus) string {
	switch {
	case a == nil:
		return "-"
	case a.State == apiproto.APIOn:
		return "on " + a.Addr
	case a.State == apiproto.APIFailed:
		return "failed (" + a.Reason + ")"
	default:
		return "off (api_port = 0)"
	}
}

// pausedText describes the user pause for the Paused text line.
//
// @created-by T057
// @spec FR-021
func pausedText(r StatusReport) string {
	switch {
	case !r.Paused:
		return "no"
	case r.PausedSince == nil:
		return "yes (since unknown)"
	default:
		return "yes (since " + r.PausedSince.UTC().Format(time.RFC3339) + ")"
	}
}

// exchangeLines returns the value of the Exchange line and the indented detail
// lines: the last run, the counts and one line per warning. Text from the sync
// folder is cut to one line.
//
// @created-by T058
// @modified-by T020
// @spec FR-017
// @spec FR-011
func exchangeLines(ex *apiproto.ExchangeStatus) (string, []string) {
	if !ex.Enabled {
		return "off (sync.dir is not set)", nil
	}
	head := "on"
	if in := ex.Instance; in != nil {
		id := []rune(in.ID)
		short := ""
		if len(id) > 0 {
			short = ", " + string(id[:min(8, len(id))]) + "…"
		}
		head += " (" + oneLineText(in.Name) + short + ")"
	}
	slugs := make([]string, 0, len(ex.ExportProjects))
	for _, p := range ex.ExportProjects {
		slugs = append(slugs, oneLineText(p))
	}
	filter := "all projects"
	if len(slugs) > 0 {
		filter = strings.Join(slugs, ", ")
	}
	out := []string{"  export filter: " + filter}
	if lr := ex.LastRun; lr != nil {
		out = append(out,
			fmt.Sprintf("  last run: %s (%s), %s", lr.FinishedAt.In(time.Local).Format("2006-01-02 15:04"),
				oneLineText(lr.Trigger), oneLineText(lr.Status)),
			fmt.Sprintf("  export: written %d, updated %d, tombstones %d", lr.Export.Written, lr.Export.Updated, lr.Export.Tombstones),
			fmt.Sprintf("  import: imported %d, updated %d, deleted %d, unchanged %d, skipped %d, failed %d",
				lr.Import.Imported, lr.Import.Updated, lr.Import.Deleted, lr.Import.Unchanged, lr.Import.Skipped, lr.Import.Failed))
	}
	for _, w := range ex.Warnings {
		out = append(out, "  warning: "+oneLineText(w.Location())+": "+oneLineText(w.Message))
	}
	if n := ex.MoreWarnings(); n > 0 {
		out = append(out, fmt.Sprintf("  ... and %d more warnings", n))
	}
	return head, out
}

// oneLineText replaces every run of white space (CR, LF, tab) with one space.
//
// @created-by T056
func oneLineText(s string) string { return strings.Join(strings.Fields(s), " ") }

// mcpFailuresText describes the MCP failures for the text line: the count, and
// the last failure when the count is above 0.
//
// @created-by T054
// @spec FR-052
func mcpFailuresText(f apiproto.MCPFailures) string {
	text := strconv.Itoa(f.Count24h)
	if f.Count24h > 0 && f.Last != nil {
		text += " · last: " + oneLineText(f.Last.Tool) + " at " +
			f.Last.At.In(time.Local).Format("2006-01-02 15:04") + " — " + oneLineText(f.Last.Error)
	}
	return text
}

// qualityAgo returns the age of a build as short relative text.
//
// @created-by T020
// @spec FR-008
func qualityAgo(builtAt, now time.Time) string {
	d := now.Sub(builtAt)
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return strconv.Itoa(int(d/time.Minute)) + " min ago"
	case d < 48*time.Hour:
		return strconv.Itoa(int(d/time.Hour)) + " h ago"
	default:
		return strconv.Itoa(int(d/(24*time.Hour))) + " d ago"
	}
}

// qualityText describes the card quality for the text line (contracts/cli.md).
// A failure shows its error class; the counts of the last good build follow it
// when a build exists.
//
// @created-by T020
// @spec FR-008
func qualityText(q *apiproto.QualityStatus, now time.Time) string {
	counts := func() string {
		text := fmt.Sprintf("thin %d%% · dup groups %d · unused %d · wrong %d", q.ThinPct, q.DupGroups, q.Unused, q.Wrong)
		if q.BuiltAt != nil {
			text += " · built " + qualityAgo(q.BuiltAt.Time, now)
		}
		return text
	}
	failed := "last build failed"
	if q.ErrorClass != "" {
		failed += " (" + q.ErrorClass + ")"
	}
	switch {
	case q.Status == "failed" && q.BuiltAt != nil:
		return failed + " · " + counts()
	case q.Status == "failed":
		return failed
	case q.Status == "never" || q.BuiltAt == nil:
		return "not built yet"
	default:
		return counts()
	}
}

// scopeStatus reads the scope block from the store. A store without a
// scope_state row reads as "no bundle". Every string passes the redactor.
//
// @created-by T028
// @spec FR-025
func scopeStatus(ctx context.Context, s *store.Store, mode string) (*apiproto.ScopeStatus, error) {
	st, err := s.ScopeState(ctx)
	if err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
		st = store.ScopeStatus{BundleState: "none"}
	}
	counts, err := s.CardCountsByScope(ctx)
	if err != nil {
		return nil, err
	}
	itemCounts, err := s.ItemCountsByScope(ctx)
	if err != nil {
		return nil, err
	}
	if mode == "" {
		mode = "normal"
	}
	mask := func(v string) string { return redact.Redact(v).Text }
	out := &apiproto.ScopeStatus{
		Mode:        mode,
		Items:       apiproto.ScopeCards{Personal: itemCounts.Personal, Team: itemCounts.Team},
		BundleState: st.BundleState,
		BundlePath:  mask(st.BundlePath),
		BundleID:    mask(st.BundleID),
		Problems:    []apiproto.ScopeProblem{},
		Cards:       apiproto.ScopeCards{Personal: counts.Personal, Team: counts.Team},
	}
	for _, p := range st.Problems {
		out.Problems = append(out.Problems, apiproto.ScopeProblem{
			File: mask(p.File), Line: p.Line, Column: p.Column, Message: mask(p.Message),
		})
	}
	if mode == "team-only" {
		// The window is read from the current time: the store clock is the real one here.
		n, err := s.ScopeDeletionsSince(ctx, time.Now().UTC().Add(-7*24*time.Hour))
		if err != nil {
			return nil, err
		}
		out.Deletions7d = n
	}
	if st.LastOKReadAt != nil {
		out.LastOKReadAt = &apiproto.Time{Time: st.LastOKReadAt.UTC()}
	}
	if st.CheckedAt != nil {
		out.CheckedAt = &apiproto.Time{Time: st.CheckedAt.UTC()}
	}
	return out, nil
}

// scopeText renders the value of the "Scope:" status line. The "!" problem
// lines are built by scopeProblemLines.
//
// @created-by T028
// @modified-by T032
// @modified-by T043
// @spec FR-025
// @spec FR-033
func scopeText(sc *apiproto.ScopeStatus) string {
	text := scopeBundleText(sc)
	if sc.Mode == "team-only" {
		text += fmt.Sprintf(" · mode: team-only · scope_deletions %d (7 d)", sc.Deletions7d)
	}
	return text
}

// scopeBundleText renders the bundle part of the "Scope:" status line.
//
// @created-by T043
// @spec FR-025
func scopeBundleText(sc *apiproto.ScopeStatus) string {
	switch sc.BundleState {
	case "ok", "invalid":
		state := "bundle ok"
		read := "read "
		if sc.BundleState == "invalid" {
			state, read = "bundle INVALID", "last good read "
		} else {
			if sc.BundleID != "" {
				state = "bundle " + sc.BundleID + " ok"
			}
			switch n := len(sc.Problems); {
			case n == 1:
				state += ", 1 warning"
			case n > 1:
				state += fmt.Sprintf(", %d warnings", n)
			}
		}
		when := "never"
		if sc.LastOKReadAt != nil {
			when = sc.LastOKReadAt.UTC().Format("2006-01-02 15:04")
		}
		return fmt.Sprintf("%s · team %d · personal %d · %s%s", state, sc.Cards.Team, sc.Cards.Personal, read, when)
	default:
		return fmt.Sprintf("no bundle · personal %d", sc.Cards.Personal)
	}
}

// scopeProblemLines renders one "! bundle error: <file>:<line>:<column>: <message>"
// line per stored problem, in stored order. The format is the same as
// bundle.Problem.String, so the status and the log agree (a problem without a
// position prints as <file>:0:0). The strings are already redacted by scopeStatus.
//
// @created-by T032
// @spec FR-025
func scopeProblemLines(sc *apiproto.ScopeStatus) []string {
	if sc == nil || (sc.BundleState != "ok" && sc.BundleState != "invalid") {
		return nil
	}
	out := make([]string, 0, len(sc.Problems))
	for _, p := range sc.Problems {
		out = append(out, fmt.Sprintf("! bundle error: %s:%d:%d: %s", p.File, p.Line, p.Column, p.Message))
	}
	return out
}

// profilesStatus reads the profiles block from the store. A store with no load yet reads as an
// empty block. Every string passes the redactor.
//
// @created-by T023
// @modified-by T039
// @spec FR-017
func profilesStatus(ctx context.Context, s *store.Store) (*apiproto.ProfilesStatus, error) {
	st, err := s.ProfileState(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.ListProfiles(ctx)
	if err != nil {
		return nil, err
	}
	mask := func(v string) string { return redact.Redact(v).Text }
	out := &apiproto.ProfilesStatus{
		Packs:         make([]string, 0, len(st.Packs)),
		CustomTypes:   st.CustomTypes,
		Items:         make([]apiproto.ProfileItem, 0, len(rows)),
		Problems:      []apiproto.ScopeProblem{},
		RequeuedTotal: st.RequeuedTotal,
	}
	for _, n := range st.Packs {
		out.Packs = append(out.Packs, mask(n))
	}
	for _, row := range rows {
		out.Items = append(out.Items, apiproto.ProfileItem{
			ID: mask(row.ID), Version: row.Version, Layer: mask(row.Layer), State: row.State, Drift: row.Drift > 0,
		})
	}
	for _, p := range st.Problems {
		out.Problems = append(out.Problems, apiproto.ScopeProblem{
			File: mask(p.File), Line: p.Line, Column: p.Column, Message: mask(p.Message),
		})
	}
	if st.CheckedAt != nil {
		out.CheckedAt = &apiproto.Time{Time: st.CheckedAt.UTC()}
	}
	return out, nil
}

// profilesLines renders the value of the "profiles:" status line and the detail lines under it:
// one line per profile sorted by id, then one "! profile error" line per problem
// (contracts/status-output.md). Text is cut to one line.
//
// @created-by T023
// @spec FR-017
func profilesLines(p *apiproto.ProfilesStatus) (string, []string) {
	items := slices.Clone(p.Items)
	slices.SortFunc(items, func(a, b apiproto.ProfileItem) int { return strings.Compare(a.ID, b.ID) })
	active := 0
	idWidth, layerWidth := 0, 0
	for _, it := range items {
		if it.State == "active" {
			active++
		}
		idWidth = max(idWidth, len([]rune(oneLineText(it.ID))))
		layerWidth = max(layerWidth, len([]rune(oneLineText(it.Layer))))
	}
	packs := "none"
	if len(p.Packs) > 0 {
		names := make([]string, 0, len(p.Packs))
		for _, n := range p.Packs {
			names = append(names, oneLineText(n))
		}
		packs = strings.Join(names, ", ")
	}
	head := fmt.Sprintf("%d (%d active, %d disabled) · packs: %s · custom types: %d",
		len(items), active, len(items)-active, packs, p.CustomTypes)

	details := make([]string, 0, len(items)+len(p.Problems))
	for _, it := range items {
		notes := make([]string, 0, 2)
		if it.State == "disabled" {
			notes = append(notes, "disabled")
		}
		if it.Drift {
			notes = append(notes, "! content changed, profile_version is the same")
		}
		l := fmt.Sprintf("  %-*s  v%d  %-*s  %s", idWidth, oneLineText(it.ID), it.Version,
			layerWidth, oneLineText(it.Layer), strings.Join(notes, " "))
		details = append(details, strings.TrimRight(l, " "))
	}
	for _, pr := range p.Problems {
		details = append(details, fmt.Sprintf("! profile error: %s:%d:%d: %s",
			oneLineText(pr.File), pr.Line, pr.Column, oneLineText(pr.Message)))
	}
	return head, details
}

// exchangeInput is what fillStoreStatus needs to read the exchange block: the
// config value sync.dir and the instance of this data folder.
//
// @created-by T058
// @spec FR-017
type exchangeInput struct {
	syncDir string
	inst    brainsync.Instance
	// exportProjects is sync.export_projects.
	//
	// @created-by T017
	exportProjects []string
}

// fillStoreStatus reads the store counters and the sources into r. When ex is
// not nil, it also reads the exchange block.
//
// @created-by T021
// @modified-by T058
// @modified-by T057
// @modified-by T022
// @modified-by T032
// @modified-by T045
// @modified-by T038
// @modified-by T054
// @modified-by T047
// @modified-by T021
// @modified-by T027
// @modified-by T021
// @spec 042-agent-collector-switch/FR-009
// @spec FR-004
// @spec FR-023
// @spec FR-025
// @spec FR-026
// @spec FR-021
// @modified-by T029
func fillStoreStatus(ctx context.Context, r *StatusReport, ex *exchangeInput, due config.Due, mode string, host *exthost.Host) error {
	s, err := store.Open(ctx, r.StorePath, store.ReadOnly)
	if err != nil {
		return storeOpenError(r.StorePath, err)
	}
	defer func() { _ = s.Close() }()

	version, err := s.Version(ctx)
	if err != nil {
		return err
	}
	counts, err := s.Status(ctx)
	if err != nil {
		return err
	}
	sources, err := s.ListSources(ctx)
	if err != nil {
		return err
	}
	syncs, err := s.LastSyncs(ctx)
	if err != nil {
		return err
	}
	progress, err := s.BackfillProgress(ctx)
	if err != nil {
		return err
	}
	warnings, err := s.ListWarnings(ctx)
	if err != nil {
		return err
	}
	warningsBySource := make(map[int64][]WarningStatus)
	for _, w := range warnings {
		warningsBySource[w.SourceID] = append(warningsBySource[w.SourceID],
			WarningStatus{Kind: w.Kind, Message: w.Message, RaisedAt: w.RaisedAt.UTC()})
	}

	collectorsOff, err := collectorsOffStatus(ctx, s, r.collectors)
	if err != nil {
		return err
	}
	derivedKinds := host.DerivedSourceKinds()
	internalWrites, err := s.InternalSourceWrites(ctx, derivedKinds...)
	if err != nil {
		return err
	}

	carderReport, err := buildCarderReport(ctx, s)
	if err != nil {
		return err
	}
	pause, err := readPauseState(ctx, s)
	if err != nil {
		return err
	}

	failures, err := s.MCPFailureSummary(ctx, time.Now())
	if err != nil {
		return err
	}
	r.MCPFailures = apiproto.MCPFailures{Count24h: failures.Count24h}
	if f := failures.Last; f != nil {
		r.MCPFailures.Last = &apiproto.MCPFailureReport{Tool: f.Tool, At: apiproto.Time{Time: f.FailedAt}, Error: f.Error}
	}

	quality, err := s.QualitySummary(ctx)
	if err != nil {
		return err
	}
	r.Quality = qualityStatus(quality)

	scope, err := scopeStatus(ctx, s, mode)
	if err != nil {
		return err
	}
	r.Scope = scope
	// The stored counts follow the read path: in team-only mode with an allowlist state that is
	// not ok, they are hidden (FR-025).
	hideCounts := mode == instanceModeTeamOnly && scope.BundleState != "ok"
	if hideCounts {
		hideOffCounts(collectorsOff)
	}

	if r.bundleSet {
		if r.Profiles, err = profilesStatus(ctx, s); err != nil {
			return err
		}
	}

	md, err := markdownStatus(ctx, s, sources, warnings)
	if err != nil {
		return err
	}
	r.Markdown = md
	if len(md) > 0 {
		ds, err := dueStatus(ctx, s, due)
		if err != nil {
			return err
		}
		r.Due = ds
	}

	if ex != nil {
		r.Exchange = buildExchangeStatus(ctx, s, ex.syncDir, ex.inst, ex.exportProjects)
	}

	r.StorePresent = true
	r.Paused = pause.Paused
	if pause.Paused && !pause.Since.IsZero() {
		since := pause.Since
		r.PausedSince = &since
	}
	r.Carder = &carderReport
	r.SchemaVersion = &version
	r.CardsTotal = &counts.CardsTotal
	r.QueuePending = &counts.QueuePending
	r.QueueFailed = &counts.QueueFailed
	r.LastSyncAt = counts.LastSyncAt
	r.CollectorsOff = collectorsOff
	ms := host.ModuleStatus(ctx, s, nil)
	r.Modules, r.moduleLines = ms.JSON, ms.Lines
	for _, src := range sources {
		ss := SourceStatus{ID: src.ID, Name: src.Name, Kind: src.Kind, Enabled: src.Enabled, IntervalS: src.SyncIntervalS, Warnings: []WarningStatus{}}
		if ws, ok := warningsBySource[src.ID]; ok {
			ss.Warnings = ws
		}
		if ls, ok := syncs[src.ID]; ok {
			finished := ls.FinishedAt
			ss.LastSyncAt = &finished
			ss.LastStatus = ls.Status
		}
		if p, ok := progress[src.ID]; ok && p.Processed < p.Total {
			ss.Backfill = &BackfillStatus{Processed: p.Processed, Total: p.Total}
		}
		if r.collectors.Off(src.Kind) {
			hideOffSource(&ss)
		}
		if store.IsInternalSourceOf(src.Kind, src.Name, derivedKinds) {
			ss.Internal = true
			// Fail closed: the counts follow the read path, like GET /sources.
			if w, ok := internalWrites[src.ID]; ok && !hideCounts {
				ss.Cards = w.Cards
				if w.LastWriteAt != nil {
					t := w.LastWriteAt.UTC()
					ss.LastWriteAt = &t
				}
			}
		}
		r.Sources = append(r.Sources, ss)
	}
	return nil
}

// hideOffCounts leaves only the kind and the number of its sources in each entry. It is the
// rule of GET /sources (internal/api) for the status report.
//
// @spec FR-025
// @spec 042-agent-collector-switch/FR-009
func hideOffCounts(off []apiproto.CollectorOff) {
	for i, c := range off {
		off[i] = apiproto.CollectorOff{Kind: c.Kind, Sources: c.Sources}
	}
}

// hideOffSource marks a source of an off collector and leaves out the fields that
// would show it as failed or stalled. The time of the last sync stays. The stored
// rows do not change.
//
// @created-by T021
// @spec FR-009
func hideOffSource(s *SourceStatus) {
	s.DisabledByConfig = true
	s.LastStatus = ""
	s.Backfill = nil
	s.Warnings = []WarningStatus{}
}

// collectorsOffStatus returns one entry with the stored counts per off collector.
// It returns nil when all collectors are on.
//
// @created-by T021
// @spec FR-009
func collectorsOffStatus(ctx context.Context, s *store.Store, collectors config.Collectors) ([]apiproto.CollectorOff, error) {
	counts, err := s.CollectorCounts(ctx, collectors.OffKinds())
	if err != nil {
		return nil, err
	}
	var out []apiproto.CollectorOff
	for _, c := range counts {
		out = append(out, apiproto.CollectorOff(c))
	}
	return out, nil
}

// sourcesLines renders the "sources:" block of the status text: one line per source
// with its backfill and warnings. For an off collector, the stored counts stand once,
// after the last source of the kind, and a kind with no source row gets its own line.
// It returns nil when there is no source and no off collector.
//
// @created-by T021
// @modified-by T005
// @spec FR-009
func sourcesLines(sources []SourceStatus, off []apiproto.CollectorOff, optTime func(*time.Time) string) []string {
	if len(sources) == 0 && len(off) == 0 {
		return nil
	}
	lastOfKind := make(map[string]int, len(sources))
	for i, s := range sources {
		lastOfKind[s.Kind] = i
	}
	offByKind := make(map[string]apiproto.CollectorOff, len(off))
	for _, c := range off {
		offByKind[c.Kind] = c
	}
	out := []string{"sources:"}
	for i, s := range sources {
		state := "disabled"
		switch {
		case s.DisabledByConfig:
			state = "disabled (config)"
		case s.Enabled:
			state = "enabled"
		}
		status := s.LastStatus
		if status == "" {
			status = "-"
		}
		if s.Internal {
			// An internal source has no scheduler job: no interval and no last sync.
			out = append(out, fmt.Sprintf("  %-20s %-12s %-8s last write %s, %d cards",
				s.Name, s.Kind, "internal", optTime(s.LastWriteAt), s.Cards))
		} else {
			out = append(out, fmt.Sprintf("  %-20s %-12s %-8s every %ds, last sync %s (%s)",
				s.Name, s.Kind, state, s.IntervalS, optTime(s.LastSyncAt), status))
		}
		if s.Backfill != nil {
			out = append(out, fmt.Sprintf("  backfill: %d of %d sessions processed", s.Backfill.Processed, s.Backfill.Total))
		}
		for _, w := range s.Warnings {
			out = append(out, fmt.Sprintf("  warning %s: %s", w.Kind, w.Message))
		}
		if c, ok := offByKind[s.Kind]; ok && lastOfKind[s.Kind] == i {
			out = append(out, fmt.Sprintf("  stored: %d sessions, %d segments, %d cards, %d waiting",
				c.Sessions, c.Segments, c.Cards, c.Waiting))
		}
	}
	for _, c := range off {
		if _, listed := lastOfKind[c.Kind]; !listed {
			out = append(out, fmt.Sprintf("  %-20s %-12s disabled (config) no source yet", "-", c.Kind))
		}
	}
	return out
}

// dueStatus counts the overdue notes of all scopes with the shared due selection, so the count
// equals counts.overdue of the list_due answer with days 0 and scope "all". A config without a
// [due] table (zero value) uses the default settings.
//
// @created-by T021
// @spec FR-023
func dueStatus(ctx context.Context, s *store.Store, due config.Due) (*apiproto.DueStatus, error) {
	set := dueSettings(due)
	if due.DateField == "" {
		set = mcpserver.DefaultDueSettings()
	}
	notes, err := s.DueNotes(ctx, "all")
	if err != nil {
		return nil, err
	}
	days := 0
	ans, err := mcpserver.SelectDue(notes, set, mcpserver.DueQuery{Scope: "all", Days: &days}, time.Now())
	if err != nil {
		return nil, fmt.Errorf("count due notes: %w", err)
	}
	return &apiproto.DueStatus{Overdue: ans.Counts.Overdue}, nil
}

// markdownSourceScope returns the scope of a markdown source. The live items decide: all team
// gives team, all personal gives personal, both give mixed. A source without live items has the
// scope of its folder row, and personal without one.
//
// @created-by T004
func markdownSourceScope(counts store.ScopeItemCounts, hasItems bool, folderScope string) string {
	switch {
	case hasItems && counts.Team > 0 && counts.Personal > 0:
		return "mixed"
	case hasItems && counts.Team > 0:
		return "team"
	case hasItems:
		return "personal"
	case folderScope != "":
		return folderScope
	default:
		return "personal"
	}
}

// markdownStatus builds the status of the enabled markdown sources: the scope from the item
// scopes (markdownSourceScope), the masked root of the folder row, the counters of DocCounters
// (one round per source), the time of the last full check and the active warnings. A disabled
// (removed) source is not listed. It never reads file text.
//
// @created-by T047
// @modified-by T004
// @spec FR-029
func markdownStatus(ctx context.Context, s *store.Store, sources []store.Source, warnings []store.SourceWarning) ([]apiproto.MarkdownSourceStatus, error) {
	var enabled []store.Source
	for _, src := range sources {
		if src.Kind == markdownKind && src.Enabled {
			enabled = append(enabled, src)
		}
	}
	if len(enabled) == 0 {
		return nil, nil
	}
	folders, err := s.ListScopeFolders(ctx)
	if err != nil {
		return nil, err
	}
	folderBySource := make(map[int64]store.ScopeFolder, len(folders))
	for _, f := range folders {
		folderBySource[f.SourceID] = f
	}
	// One query for all sources.
	itemCounts, err := s.ItemScopeCountsBySource(ctx)
	if err != nil {
		return nil, err
	}
	mask := func(v string) string { return redact.Default().Redact(v).Text }
	out := make([]apiproto.MarkdownSourceStatus, 0, len(enabled))
	for _, src := range enabled {
		c, err := s.DocCounters(ctx, src.ID)
		if err != nil {
			return nil, err
		}
		f := folderBySource[src.ID]
		counts, hasItems := itemCounts[src.ID]
		st := apiproto.MarkdownSourceStatus{
			Name:       strings.TrimPrefix(src.Name, markdownNamePrefix),
			Root:       mask(f.RootPath),
			Scope:      markdownSourceScope(counts, hasItems, f.Scope),
			Files:      c.Files,
			Skipped:    c.Skipped,
			Errors:     c.Errors,
			StaleCards: c.StaleCards,
			Warnings:   []apiproto.MarkdownWarning{},
		}
		// The cursor holds the time of the last full check (RFC 3339); a bad value reads as never.
		if t, err := time.Parse(time.RFC3339, src.Cursor); err == nil {
			st.LastCheckAt = &apiproto.Time{Time: t.UTC()}
		}
		for _, w := range warnings {
			if w.SourceID == src.ID {
				st.Warnings = append(st.Warnings, apiproto.MarkdownWarning{Kind: w.Kind, Message: mask(w.Message)})
			}
		}
		out = append(out, st)
	}
	return out, nil
}

// markdownLines renders the "Markdown sources:" block of the status text: the header, one line
// per source and one deeper line per warning. Text is cut to one line. It returns nil when there
// is no source.
//
// @created-by T047
// @spec FR-029
func markdownLines(list []apiproto.MarkdownSourceStatus) []string {
	if len(list) == 0 {
		return nil
	}
	out := []string{"Markdown sources:"}
	for _, m := range list {
		errWord := "errors"
		if m.Errors == 1 {
			errWord = "error"
		}
		checked := "never"
		if m.LastCheckAt != nil {
			checked = m.LastCheckAt.In(time.Local).Format("15:04")
		}
		out = append(out, fmt.Sprintf("  %-10s %s %s  %d files  %d skipped  %d %s  %d stale  checked %s",
			oneLineText(m.Name), oneLineText(m.Root), m.Scope, m.Files, m.Skipped, m.Errors, errWord, m.StaleCards, checked))
		for _, w := range m.Warnings {
			out = append(out, "    warning: "+oneLineText(w.Kind)+": "+oneLineText(w.Message))
		}
	}
	return out
}

// buildCarderReport reads the carder part of the report. The provider, the
// model and the limits come from the settings; the rest comes from the store.
// It never reads segment text or card text.
//
// @created-by T038
// @spec FR-025
func buildCarderReport(ctx context.Context, s *store.Store) (CarderReport, error) {
	cs, err := s.CarderStatus(ctx, queue.BudgetDay(time.Now(), time.Local))
	if err != nil {
		return CarderReport{}, err
	}
	set := carder.ReadSettings(ctx, s)
	rep := CarderReport{
		State:    cs.State.State,
		Reason:   cs.State.Reason,
		Provider: set.Provider,
		Model:    statusModel(set),
		Queue: CarderQueue{
			Pending: cs.Queue.Pending, Processing: cs.Queue.Processing,
			Failed: cs.Queue.Failed, FailedFinal: cs.Queue.FailedFinal,
		},
		Today:  CarderToday{Day: queue.BudgetDay(time.Now(), time.Local), Cards: cs.Today.Cards, CostUSD: cs.Today.CostUSD, Calls: cs.Today.Calls},
		Limits: CarderLimits{DailyCards: set.Limits.Cards, DailyUSD: set.Limits.USD},
	}
	if (rep.State == "paused_budget" || rep.State == "paused_limit") && cs.State.ResumeAt != nil {
		local := cs.State.ResumeAt.In(time.Local)
		rep.ResumeAt = &local
	}
	return rep, nil
}

// statusModel returns the model that the report shows: the name that the calls
// of the provider record.
//
// @created-by T011
func statusModel(set carder.Settings) string {
	if set.Provider == "codex-cli" {
		return carder.ModelName(codexcli.New(codexCommand, ""), set.Model)
	}
	return set.Model
}

// carderStateText describes the carder state for the first carder text line.
//
// @created-by T038
// @spec FR-025
func carderStateText(c CarderReport) string {
	var text string
	switch c.State {
	case "paused_budget", "paused_limit":
		kind := "budget"
		if c.State == "paused_limit" {
			kind = "limit"
		}
		text = "paused (" + kind + ")"
		if c.ResumeAt != nil {
			text += " until " + c.ResumeAt.Format("2006-01-02 15:04")
		}
	default:
		text = c.State
	}
	if c.Reason != "" {
		text += " — " + c.Reason
	}
	return text
}

// WriteText writes the report as aligned key: value lines.
//
// @created-by T017
// @modified-by T021
// @modified-by T045
// @modified-by T038
// @modified-by T057
// @modified-by T058
// @modified-by T020
// @modified-by T027
// @modified-by T021
// @spec FR-004
// @spec FR-017
// @spec FR-021
// @spec FR-023
// @spec FR-025
// @spec FR-019
// @spec 042-agent-collector-switch/FR-009
// @modified-by T029
func (r StatusReport) WriteText(w io.Writer) error {
	// Collect the lines first, so the key column width comes from the longest
	// key. An entry with an empty key is a raw line (the sources block).
	type entry struct{ key, value string }
	var entries []entry
	line := func(key, value string) { entries = append(entries, entry{key, value}) }
	raw := func(text string) { entries = append(entries, entry{"", text}) }
	optTime := func(t *time.Time) string {
		if t == nil {
			return "never"
		}
		return t.UTC().Format(time.RFC3339)
	}

	line("running", strconv.FormatBool(r.Running))
	if r.Running {
		if r.PID != 0 {
			line("pid", strconv.Itoa(r.PID))
		}
		if r.StartedAt != nil {
			line("started_at", r.StartedAt.UTC().Format(time.RFC3339))
		}
		if r.Version != "" {
			line("version", r.Version)
		}
	}
	line("config_path", r.ConfigPath)
	for _, p := range r.ConfigProblems {
		raw("! " + p)
	}
	line("data_dir", r.DataDir)
	line("store_path", r.StorePath)
	line("log_path", r.LogPath)
	line("store_present", strconv.FormatBool(r.StorePresent))
	if r.StorePresent {
		line("schema_version", strconv.Itoa(*r.SchemaVersion))
		line("cards_total", strconv.Itoa(*r.CardsTotal))
		line("queue_pending", strconv.Itoa(*r.QueuePending))
		line("queue_failed", strconv.Itoa(*r.QueueFailed))
		line("last_sync_at", optTime(r.LastSyncAt))
	}
	if c := r.Carder; c != nil {
		line("carder", carderStateText(*c))
		line("provider", c.Provider+" / "+c.Model)
		line("queue", fmt.Sprintf("%d pending, %d processing, %d failed (%d final)",
			c.Queue.Pending, c.Queue.Processing, c.Queue.Failed, c.Queue.FailedFinal))
		line("today", fmt.Sprintf("%d cards, $%.4f, %d calls (limits: %d cards, $%.2f)",
			c.Today.Cards, c.Today.CostUSD, c.Today.Calls, c.Limits.DailyCards, c.Limits.DailyUSD))
	}
	line("API", apiStatusText(r.API))
	line("Paused", pausedText(r))
	if r.StorePresent {
		line("MCP failures (24 h)", mcpFailuresText(r.MCPFailures))
		if r.Quality != nil {
			line("Quality", qualityText(r.Quality, time.Now()))
		}
		if r.Scope != nil {
			line("Scope", scopeText(r.Scope))
			for _, l := range scopeProblemLines(r.Scope) {
				raw(l)
			}
		}
		if r.Profiles != nil {
			head, details := profilesLines(r.Profiles)
			line("profiles", head)
			for _, d := range details {
				raw(d)
			}
		}
	}
	if r.Exchange != nil {
		head, details := exchangeLines(r.Exchange)
		line("Exchange", head)
		for _, d := range details {
			raw(d)
		}
	}
	for _, l := range sourcesLines(r.Sources, r.CollectorsOff, optTime) {
		raw(l)
	}
	for _, l := range markdownLines(r.Markdown) {
		raw(l)
	}
	if r.Due != nil {
		raw(fmt.Sprintf("due: %d overdue", r.Due.Overdue))
	}
	a := r.Autostart
	switch {
	case !a.Supported:
		line("autostart", "not supported")
	case !a.Installed:
		line("autostart", "not installed")
	default:
		line("autostart", "installed")
		line("autostart_command", a.Command)
		target := "missing"
		if a.TargetExists {
			target = "exists"
		}
		line("autostart_target", target)
	}

	for _, l := range r.moduleLines {
		raw(l)
	}

	width := 0
	for _, e := range entries {
		width = max(width, len(e.key)+1)
	}
	var b strings.Builder
	for _, e := range entries {
		if e.key == "" {
			b.WriteString(e.value + "\n")
			continue
		}
		_, _ = fmt.Fprintf(&b, "%-*s %s\n", width, e.key+":", e.value)
	}
	_, err := io.WriteString(w, b.String())
	return err
}

// WriteJSON writes the report as indented JSON.
//
// @created-by T017
// @modified-by T021
// @spec FR-004
func (r StatusReport) WriteJSON(w io.Writer) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(r)
}

// statusCommand builds the report and prints it. It returns ExitOK when the
// daemon is running, ExitNotRunning when it is not, and ExitFailure on error.
//
// @created-by T021
// @modified-by T041
// @spec FR-004
// @modified-by T029
// @modified-by T030
func statusCommand(ctx context.Context, env cmdEnv, _ []string) int {
	valueName, _ := env.autostartTarget()
	report, err := buildStatus(ctx, env.Config, osLockProbe{}, platformAutostartStatus{backend: env.autostartBackend(), valueName: valueName}, env.Host)
	if err != nil {
		fail(env.Stderr, err)
		return ExitFailure
	}
	// A table of a module that this build does not have is skipped; the line says so (T030).
	report.ConfigProblems = append(report.ConfigProblems, moduleProblemTexts(env.Config, env.ModuleNames, env.Host)...)
	asJSON := false
	if env.Flags != nil {
		if f := env.Flags.Lookup("json"); f != nil {
			if g, ok := f.Value.(flag.Getter); ok {
				asJSON, _ = g.Get().(bool)
			}
		}
	}
	if asJSON {
		err = report.WriteJSON(env.Stdout)
	} else {
		err = report.WriteText(env.Stdout)
	}
	if err != nil {
		fail(env.Stderr, err)
		return ExitFailure
	}
	if !report.Running {
		return ExitNotRunning
	}
	return ExitOK
}
