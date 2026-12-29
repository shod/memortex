package app

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"time"

	"github.com/shod/memortex/internal/carder"
	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/doctor"
	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/internal/version"
)

// doctorDepsFactory builds the outside calls of the doctor checks. It is
// newDoctorDeps; tests replace it with a function that returns a fake.
//
// @created-by T010
// @spec FR-001
var doctorDepsFactory = newDoctorDeps

// doctorBuildReport runs the checks with the given Deps and returns the report.
// The llm argument switches on the LLM provider check (--llm). Tests replace it
// to return a fixed report.
//
// @created-by T010
// @modified-by T018
// @spec FR-001
var doctorBuildReport = buildDoctorReport

// buildDoctorReport is the real doctorBuildReport: it builds the check list from
// deps, runs it and stamps the report with the binary version.
//
// @created-by T018
// @spec FR-001
func buildDoctorReport(ctx context.Context, deps doctor.Deps, llm bool) doctor.Report {
	rep := doctor.Run(ctx, doctor.Checks(ctx, deps, doctor.Options{LLM: llm}))
	rep.Version = version.Version
	return rep
}

// registerDoctorFlags registers the flags of the doctor command.
//
// @created-by T010
// @spec FR-001
func registerDoctorFlags(fs *flag.FlagSet) {
	fs.Bool("json", false, "print the report as JSON")
	fs.Bool("llm", false, "also test the LLM provider (costs one provider call)")
}

// doctorCommand runs the doctor checks and prints the report as text or JSON
// (contracts/cli.md). The exit code is the exit code of the report: 1 when a
// check is FAIL, else 0. The dispatcher already returned 2 for a bad flag and 3
// for a bad config.
//
// @created-by T010
// @modified-by T018
// @spec FR-001
func doctorCommand(ctx context.Context, env cmdEnv, _ []string) int {
	asJSON, withLLM := boolFlag(env.Flags, "json"), boolFlag(env.Flags, "llm")
	rep := doctorBuildReport(ctx, doctorDepsFactory(env), withLLM)
	if err := writeDoctorReport(env.Stdout, rep, asJSON); err != nil {
		fail(env.Stderr, err)
		return ExitFailure
	}
	return rep.ExitCode
}

// doctorLLMPrompt is the tiny prompt of the --llm check. It stays far below 200 bytes.
//
// @created-by T026
const doctorLLMPrompt = `Reply with the JSON object {"answer":"ok"}`

// doctorLLMSchema is the JSON schema of the --llm answer. Every provider gets a
// schema: the anthropic-api provider rejects a request without one.
//
// @created-by fix-029-review
const doctorLLMSchema = `{"type":"object","properties":{"answer":{"type":"string"}},` +
	`"required":["answer"],"additionalProperties":false}`

// doctorLLMTimeout is the time limit of the one provider call of the --llm check.
// It ends before doctor.LLMLimit, so the report shows the call error and not a
// check time-out.
//
// @created-by T026
// @modified-by fix-029-review
const doctorLLMTimeout = doctor.LLMLimit - 5*time.Second

// doctorLLM is Deps.LLM: it builds the configured provider like the carder does,
// calls Ready (no paid call) and then makes one tiny Call. Every error names the
// provider and never a key; the check engine masks secrets in the text too.
//
// @created-by T026
// @modified-by T003
// @spec FR-001
func doctorLLM(ctx context.Context, env cmdEnv, out doctorOutside) error {
	set, err := doctorLLMSettings(ctx, env.Config)
	if err != nil {
		return err
	}
	var p carder.Provider
	if out.provider != nil {
		p = out.provider(env.Config)
	} else {
		// An empty value keeps the real command of the provider.
		var claude, codex string
		if env.Getenv != nil {
			claude, codex = env.Getenv(claudeCommandEnv), env.Getenv(codexCommandEnv)
		}
		deps := providerDeps(env.Config, claude, codex, slog.New(slog.NewTextHandler(io.Discard, nil)))
		p = carder.NewProvider(set.Provider, deps)
	}
	name := p.Name()
	if err := p.Ready(ctx); err != nil {
		return fmt.Errorf("provider %s is not ready: %w", name, err)
	}
	_, err = p.Call(ctx, carder.Request{
		Input: doctorLLMPrompt, Schema: []byte(doctorLLMSchema), Model: set.Model, Timeout: doctorLLMTimeout,
	})
	if err != nil {
		return fmt.Errorf("provider %s: %w", name, err)
	}
	return nil
}

// errDoctorSettings and errDoctorSchema are the errors of the --llm check when
// the database exists but its settings cannot be read. The texts are fixed, so
// no value of the database appears in the report.
//
// @created-by T003
var (
	errDoctorSettings = &doctor.NotRunError{
		Message: "cannot read the settings database; the llm check did not run",
		Hint:    "make sure that this user can read the database file, then run `memortex doctor --llm` again.",
	}
	errDoctorSchema = &doctor.NotRunError{
		Message: "the database has another schema version; the llm check did not run",
		Hint: "start the daemon one time with this program, then run `memortex doctor --llm` again. " +
			"If the daemon does not start, update memortex.",
	}
)

// doctorLLMSettings returns the carder settings (provider and model) that the
// next daemon start will use. It opens the database read-only and never writes
// to it. The provider is the value of the config key [llm] provider when that
// start applies it, else the stored value. Without a database file it is the
// config key, then the default. A database that exists but cannot be read is an
// error: a guess could test the wrong provider.
//
// @created-by T026
// @modified-by T003
// @spec FR-001
func doctorLLMSettings(ctx context.Context, cfg config.Config) (carder.Settings, error) {
	path := config.StorePath(cfg.DataDir)
	if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
		return doctorFirstStartSettings(ctx, cfg)
	}
	st, err := store.Open(ctx, path, store.ReadOnly)
	if errors.Is(err, store.ErrSchemaMismatch) {
		return carder.Settings{}, errDoctorSchema
	}
	if err != nil {
		return carder.Settings{}, errDoctorSettings
	}
	defer func() { _ = st.Close() }()

	marker, markerSet, err := st.GetSetting(ctx, providerMarkerKey)
	if err != nil {
		return carder.Settings{}, errDoctorSettings
	}
	// ReadSettings replaces a read error with the default, so check the read first.
	stored, _, err := st.GetSetting(ctx, providerSettingKey)
	if err != nil {
		return carder.Settings{}, errDoctorSettings
	}
	set := carder.ReadSettings(ctx, st)
	if configProviderPending(cfg.LLMProvider, stored, marker, markerSet) {
		set.Provider = cfg.LLMProvider
	}

	return set, nil
}

// doctorFirstStartSettings returns the settings of the first daemon start. The
// defaults come from a new database in memory, so the migrations stay the one
// place that names them.
//
// @created-by T003
func doctorFirstStartSettings(ctx context.Context, cfg config.Config) (carder.Settings, error) {
	st, err := store.Open(ctx, ":memory:", store.ReadWrite, store.WithLogger(slog.New(slog.DiscardHandler)))
	if err != nil {
		return carder.Settings{}, fmt.Errorf("read the default settings: %w", err)
	}
	defer func() { _ = st.Close() }()

	set := carder.ReadSettings(ctx, st)
	if cfg.LLMProvider != "" {
		set.Provider = cfg.LLMProvider
	}

	return set, nil
}

// writeDoctorReport prints the report as one JSON document (doctor.WriteJSON) or
// as text (doctor.WriteText). Both writers mask secrets themselves.
//
// @created-by T018
// @modified-by T023
// @spec FR-001
func writeDoctorReport(w io.Writer, rep doctor.Report, asJSON bool) error {
	if asJSON {
		return doctor.WriteJSON(w, rep)
	}
	doctor.WriteText(w, rep)
	return nil
}
