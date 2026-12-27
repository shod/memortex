package app

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/shod/memortex/internal/app/scheduler"
	"github.com/shod/memortex/internal/brainsync"
	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/logging"
	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/internal/store/storetest"
)

// plantedError is a test-defined error type whose text holds collected text
// and a secret. The scheduler may log only its type name, *app.plantedError,
// so the test does not depend on a private standard-library type.
//
// @spec FR-026
type plantedError struct{ cause string }

// Error returns the planted text.
func (e *plantedError) Error() string { return "parse failed: " + e.cause }

// errorJob is a fake job that fails with an error that carries text.
//
// @created-by T045
// @spec FR-026
type errorJob struct{ cause string }

// Run returns an error that carries collected text and a secret.
//
// @created-by T045
func (j errorJob) Run(context.Context, scheduler.Trigger) (scheduler.Result, error) {
	return scheduler.Result{}, &plantedError{cause: j.cause}
}

// panicJob is a fake job that panics with a secret as the panic value.
//
// @created-by T045
// @spec FR-026
type panicJob struct{ value string }

// Run panics with the secret.
//
// @created-by T045
func (j panicJob) Run(context.Context, scheduler.Trigger) (scheduler.Result, error) {
	panic(j.value)
}

// TestLogEmitterLogsOnlyIDsCountsAndLimit checks that the carder events carry
// the FR-031 fields (title, project, type), yet the log record of the emitter
// holds only ids, counts and the limit kind. Card text and the project slug stay
// out of the log (FR-026, constitution II).
//
// @created-by T028
// @spec FR-026, FR-031
func TestLogEmitterLogsOnlyIDsCountsAndLimit(t *testing.T) {
	var buf bytes.Buffer
	emit := logEmitter(slog.New(slog.NewJSONHandler(&buf, nil)))

	emit("card.created", map[string]any{
		"card_id": int64(512), "title": "PLANTED-TITLE of a card", "project": "planted-project", "type": "decision",
	})
	emit("budget.exhausted", map[string]any{
		"limit": "cards", "resume_at": "2026-11-07T23:00:00Z",
	})

	out := buf.String()
	for _, banned := range []string{"PLANTED-TITLE", "planted-project", "decision"} {
		if strings.Contains(out, banned) {
			t.Errorf("log holds %q; log:\n%s", banned, out)
		}
	}
	for _, want := range []string{`"msg":"card.created"`, `"card_id":512`, `"msg":"budget.exhausted"`, `"limit":"cards"`} {
		if !strings.Contains(out, want) {
			t.Errorf("log lacks %s; log:\n%s", want, out)
		}
	}
}

// TestLogSafetyNoSecretsOrCollectedText runs the real daemon at debug level with
// two failing fake jobs and a probe that logs planted values. stderr is faked
// as a terminal, so the text handler is on too. No file in logs/, no stderr
// output and no sync_runs.error may hold a planted secret or planted session
// text (SC-008, FR-026, constitution II).
//
// @created-by T045
// @spec FR-026
func TestLogSafetyNoSecretsOrCollectedText(t *testing.T) {
	// The secrets are built from parts, so the source has no secret-like literal.
	anthropicKey := "sk-ant-" + "api03-" + "TESTSECRET"
	githubToken := "ghp_" + "TESTSECRET0000"
	sessionText := "planted session text: " + "user asked about the quarterly payroll file"
	planted := []string{anthropicKey, githubToken, sessionText}

	dataDir := filepath.Join(t.TempDir(), "data")
	cfg := config.Config{DataDir: dataDir, LogLevel: "debug"}

	// Seed two enabled sources before the daemon starts.
	seed, err := store.Open(context.Background(), config.StorePath(dataDir), store.ReadWrite, storetest.WithInstance())
	if err != nil {
		// The data folder does not exist yet.
		if mkErr := os.MkdirAll(dataDir, 0o700); mkErr != nil {
			t.Fatalf("create data dir: %v", mkErr)
		}
		seed, err = store.Open(context.Background(), config.StorePath(dataDir), store.ReadWrite, storetest.WithInstance())
	}
	if err != nil {
		t.Fatalf("open seed store: %v", err)
	}
	for _, name := range []string{"fails", "panics"} {
		src := store.Source{Kind: "github", Name: name, Enabled: true}
		if _, err := seed.UpsertSource(context.Background(), src); err != nil {
			t.Fatalf("upsert source %s: %v", name, err)
		}
	}
	if err := seed.Close(); err != nil {
		t.Fatalf("close seed store: %v", err)
	}

	reg := scheduler.NewRegistry()
	reg.Register("github", func(src store.Source) (scheduler.Job, error) {
		if src.Name == "panics" {
			return panicJob{value: githubToken + " " + sessionText}, nil
		}
		return errorJob{cause: sessionText + " " + anthropicKey}, nil
	})
	hooks := &runHooks{
		tick:     20 * time.Millisecond,
		registry: reg,
		afterReady: func(logger *slog.Logger) {
			logger.Info("probe", "api_key", logging.Secret(anthropicKey))
			logger.Info("probe", "endpoint", logging.Secret(githubToken))
			logger.Debug("probe", "token", githubToken)
			logger.Debug("probe", "text", sessionText)
		},
	}

	// Fake a console, so the stderr text handler is on and its output is scanned.
	oldTerm := stderrIsTerminal
	stderrIsTerminal = func(io.Writer) bool { return true }
	defer func() { stderrIsTerminal = oldTerm }()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var stderr bytes.Buffer
	done := make(chan int, 1)
	go func() { done <- runDaemonWith(ctx, cfg, &stderr, hooks) }()

	// Wait until both failed runs are logged, then stop the daemon.
	logPath := config.LogPath(dataDir)
	deadline := time.Now().Add(10 * time.Second)
	for {
		data, _ := os.ReadFile(logPath)
		if strings.Count(string(data), "scheduler: sync run failed") >= 2 {
			break
		}
		if time.Now().After(deadline) {
			cancel()
			<-done
			t.Fatalf("two failed runs were not logged within 10s; log:\n%s", data)
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	select {
	case code := <-done:
		if code != ExitOK {
			t.Fatalf("exit code = %d, want %d; stderr: %s", code, ExitOK, stderr.String())
		}
	case <-time.After(10 * time.Second):
		t.Fatal("daemon did not stop within 10s")
	}

	// Every file in logs/, rotated files included.
	files, err := filepath.Glob(filepath.Join(filepath.Dir(logPath), "*"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no log files found (err %v)", err)
	}
	var all strings.Builder
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatalf("read %s: %v", f, err)
		}
		all.Write(data)
		for _, p := range planted {
			if strings.Contains(string(data), p) {
				t.Errorf("log file %s holds planted text %q", filepath.Base(f), p)
			}
		}
	}

	// The console output holds no planted value either.
	errText := stderr.String()
	for _, p := range planted {
		if strings.Contains(errText, p) {
			t.Errorf("stderr holds planted text %q", p)
		}
	}
	for _, want := range []string{"msg=probe", "job failed: *app.plantedError", "job panicked", "***", "[REDACTED]"} {
		if !strings.Contains(errText, want) {
			t.Errorf("stderr lacks the safe text %q; stderr:\n%s", want, errText)
		}
	}

	// The expected safe texts are present, so the test can fail for the right reason.
	logText := all.String()
	for _, want := range []string{"job failed: *app.plantedError", "job panicked", `"msg":"probe"`, "***", "[REDACTED]"} {
		if !strings.Contains(logText, want) {
			t.Errorf("log lacks the safe text %q", want)
		}
	}

	// sync_runs.error holds the safe texts only.
	st, err := store.Open(context.Background(), config.StorePath(dataDir), store.ReadOnly)
	if err != nil {
		t.Fatalf("open store read-only: %v", err)
	}
	defer func() { _ = st.Close() }()
	got := map[string]bool{}
	for id := int64(1); id <= 2; id++ {
		run, err := st.GetSyncRun(context.Background(), id)
		if err != nil {
			t.Fatalf("get sync run %d: %v", id, err)
		}
		got[run.Error] = true
		for _, p := range planted {
			if strings.Contains(run.Error, p) {
				t.Errorf("sync_runs.error of run %d holds planted text %q", id, p)
			}
		}
	}
	for _, want := range []string{"job failed: *app.plantedError", "job panicked"} {
		if !got[want] {
			t.Errorf("sync_runs.error lacks %q; got %v", want, got)
		}
	}
}

// exchangeMarkers are the planted texts of TestExchangeLogsNoCardTextOrFileContent.
// None may reach a log record, an error text or an exchange warning.
var exchangeMarkers = []string{
	"MARK-OWN-TITLE", "MARK-OWN-SUMMARY", "MARK-OWN-ITEM",
	"MARK-FOREIGN-TITLE", "MARK-FOREIGN-SUMMARY", "MARK-FOREIGN-ITEM",
	"MARK-PARTIAL-BODY", "MARK-BADFM-VALUE", "MARK-BODY-OF-BAD", "mark_dupkey_name", "MARK-HEADER-JSON",
}

// addMarkerCard stores one item and one card whose title, summary and item
// title hold the given planted texts.
//
// @created-by T061
func addMarkerCard(t *testing.T, st *store.Store, ext, title, summary, item string) {
	t.Helper()
	ctx := context.Background()
	src, err := st.UpsertSource(ctx, store.Source{Kind: "claude_code", Name: "cc-" + ext, Namespace: "personal", Enabled: true})
	if err != nil {
		t.Fatalf("UpsertSource: %v", err)
	}
	at := time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)
	id, err := st.CreateItem(ctx, store.Item{SourceID: src, ExternalID: ext, Kind: "session", Title: item, OccurredAt: at})
	if err != nil {
		t.Fatalf("CreateItem: %v", err)
	}
	if _, err := st.CreateCard(ctx, store.Card{
		ItemID: id, Namespace: "personal", Type: "note", Title: title, Summary: summary,
		Keywords: "alpha", AtomsJSON: "[]", Importance: 2, OccurredAt: at,
	}); err != nil {
		t.Fatalf("CreateCard: %v", err)
	}
}

// TestExchangeLogsNoCardTextOrFileContent runs the real exchange runner with
// cards, good foreign notes, partial notes, notes with bad frontmatter, a bad
// folder header, a missing sync folder and a folder that cannot be created. It
// reads every log record at debug level, the error text of the state and every
// stored warning. No planted card text, title or file content may appear
// (FR-026, SC-008, constitution II).
//
// @created-by T061
// @spec FR-026
func TestExchangeLogsNoCardTextOrFileContent(t *testing.T) {
	ctx := context.Background()
	syncDir := t.TempDir()
	logs := &exportLogBuffer{}
	logger := slog.New(slog.NewJSONHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug}))

	// The foreign instance A exports a card with planted texts.
	cfgA := config.Config{DataDir: t.TempDir(), InstanceName: "laptop", SyncDir: syncDir}
	instA, optA, err := loadInstance(cfgA)
	if err != nil {
		t.Fatalf("loadInstance A: %v", err)
	}
	pathA := config.StorePath(cfgA.DataDir)
	stA, err := store.Open(ctx, pathA, store.ReadWrite, optA)
	if err != nil {
		t.Fatalf("open A: %v", err)
	}
	defer func() { _ = stA.Close() }()
	addMarkerCard(t, stA, "a-1", "MARK-FOREIGN-TITLE", "MARK-FOREIGN-SUMMARY", "MARK-FOREIGN-ITEM")
	exp, err := runExchange(ctx, brainsync.Deps{Self: instA, SyncDir: syncDir, Writer: stA}, func() (*store.Store, error) {
		return store.Open(ctx, pathA, store.ReadOnly, optA)
	})
	if err != nil || exp.Export.Notes.Written != 1 {
		t.Fatalf("export of A: written %d, err = %v; want 1", exp.Export.Notes.Written, err)
	}

	// Bad notes in the folder of A. The partial note is a good note with a
	// changed body; the others have bad frontmatter with planted content.
	folderA := filepath.Join(syncDir, brainsync.FolderName(instA))
	var goodNote string
	if err := filepath.WalkDir(folderA, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.HasSuffix(p, ".md") {
			goodNote = p
		}
		return err
	}); err != nil || goodNote == "" {
		t.Fatalf("find the exported note: %q, %v", goodNote, err)
	}
	good, err := os.ReadFile(goodNote)
	if err != nil {
		t.Fatalf("read the exported note: %v", err)
	}
	cardsDir := filepath.Join(folderA, "cards")
	if err := os.MkdirAll(cardsDir, 0o750); err != nil {
		t.Fatalf("create cards dir: %v", err)
	}
	writeBad := func(name, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(cardsDir, name), []byte(text), 0o600); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	writeBad("partial.md", string(good)+"\nMARK-PARTIAL-BODY\n")
	writeBad("badfm.md", "---\nformat: 1\nuid: \"MARK-BADFM-VALUE\"\n---\n\nMARK-BODY-OF-BAD\n")
	writeBad("dupkey.md", "---\nformat: 1\nmark_dupkey_name: \"x\"\nmark_dupkey_name: \"y\"\n---\n\nMARK-BODY-OF-BAD\n")
	writeBad("nofm.md", "MARK-BODY-OF-BAD without any frontmatter\n")

	// A second foreign folder with a bad header.
	badInst := brainsync.Instance{ID: "01JCY0A1B2C3D4E5F6G7H8J9K0", Name: "phone"}
	badDir := filepath.Join(syncDir, brainsync.FolderName(badInst))
	if err := os.MkdirAll(badDir, 0o750); err != nil {
		t.Fatalf("create bad folder: %v", err)
	}
	if err := os.WriteFile(filepath.Join(badDir, "instance.json"), []byte(`{"instance_id": MARK-HEADER-JSON`), 0o600); err != nil {
		t.Fatalf("write bad header: %v", err)
	}

	// The real runner of instance B, with its own card.
	cfgB := config.Config{DataDir: t.TempDir(), InstanceName: "desktop", SyncDir: syncDir}
	instB, optB, err := loadInstance(cfgB)
	if err != nil {
		t.Fatalf("loadInstance B: %v", err)
	}
	stB, err := store.Open(ctx, config.StorePath(cfgB.DataDir), store.ReadWrite, store.WithLogger(logger), optB)
	if err != nil {
		t.Fatalf("open B: %v", err)
	}
	defer func() { _ = stB.Close() }()
	addMarkerCard(t, stB, "b-1", "MARK-OWN-TITLE", "MARK-OWN-SUMMARY", "MARK-OWN-ITEM")
	runner := buildExchangeRunner(ctx, stB, instB, optB, cfgB, logger, &runHooks{exchangeClock: newFakeExportClock()})
	if runner == nil {
		t.Fatal("buildExchangeRunner returned nil")
	}

	var texts []string // error texts and warning texts from the store
	collect := func(label string) {
		t.Helper()
		got, err := stB.ExchangeStatus(ctx)
		if err != nil {
			t.Fatalf("%s: ExchangeStatus: %v", label, err)
		}
		texts = append(texts, got.State.Error)
		for _, w := range got.Warnings {
			texts = append(texts, w.Folder, w.RelPath, w.Kind, w.Message)
		}
	}

	// 1. A full run with good and bad notes.
	runner.runOnce(ctx, "manual")
	got, err := stB.ExchangeStatus(ctx)
	// 4 planted bad notes and 1 bad folder header: 5 warnings; the 4 bad notes are skipped.
	const plantedBadNotes, plantedWarnings = 4, 5
	if err != nil || !got.Found || got.State.Imported != 1 || got.State.Status != "partial" ||
		got.WarningsTotal != plantedWarnings || got.State.Skipped != plantedBadNotes {
		t.Fatalf("run 1: state %+v, warnings %d, err %v; want imported 1, partial, %d warnings, skipped %d",
			got.State, got.WarningsTotal, err, plantedWarnings, plantedBadNotes)
	}
	kinds := map[string]int{}
	for _, w := range got.Warnings {
		kinds[w.Kind]++
	}
	if kinds[brainsync.WarnBadHeader] != 1 || kinds[brainsync.WarnPartial] != 1 || kinds[brainsync.WarnBadFrontmatter] != 3 {
		t.Errorf("run 1: warning kinds = %v, want bad_header 1, partial 1, bad_frontmatter 3", kinds)
	}
	collect("run 1")

	// 2. The sync folder is missing: the run is skipped.
	if err := os.Rename(syncDir, syncDir+"-gone"); err != nil {
		t.Fatalf("hide the sync folder: %v", err)
	}
	runner.runOnce(ctx, "timer")
	got, err = stB.ExchangeStatus(ctx)
	folderWarnings := 0
	for _, w := range got.Warnings {
		if w.Kind == brainsync.WarnFolderUnavailable {
			folderWarnings++
		}
	}
	if err != nil || got.State.Status != "skipped" || folderWarnings != 1 {
		t.Errorf("run 2: state %+v, folder_unavailable warnings %d, err %v; want skipped and 1 warning", got.State, folderWarnings, err)
	}
	collect("run 2")
	if err := os.Rename(syncDir+"-gone", syncDir); err != nil {
		t.Fatalf("restore the sync folder: %v", err)
	}

	// 3. The own folder cannot be created because a file holds its name.
	ownFolder := filepath.Join(syncDir, brainsync.FolderName(instB))
	if err := os.RemoveAll(ownFolder); err != nil {
		t.Fatalf("remove own folder: %v", err)
	}
	if err := os.WriteFile(ownFolder, []byte("MARK-OWN-TITLE"), 0o600); err != nil {
		t.Fatalf("block own folder: %v", err)
	}
	runner.runOnce(ctx, "timer")
	got, err = stB.ExchangeStatus(ctx)
	if err != nil || got.State.Status != "failed" {
		t.Fatalf("run 3: state %+v, err %v; want status failed", got.State, err)
	}
	collect("run 3")

	// Planted texts are absent; the safe records are present.
	logText := logs.text()
	for _, m := range exchangeMarkers {
		if strings.Contains(logText, m) {
			t.Errorf("log holds planted text %q; log:\n%s", m, logText)
		}
		for _, s := range texts {
			if strings.Contains(s, m) {
				t.Errorf("stored state or warning holds planted text %q: %q", m, s)
			}
		}
	}
	for _, want := range []string{`"msg":"exchange.finished"`, `"msg":"exchange.failed"`} {
		if !strings.Contains(logText, want) {
			t.Errorf("log lacks %s; log:\n%s", want, logText)
		}
	}
}
