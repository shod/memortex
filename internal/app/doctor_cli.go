package app

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log/slog"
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
// @spec FR-001
func doctorLLM(ctx context.Context, env cmdEnv, out doctorOutside) error {
	set := doctorLLMSettings(ctx, env.Config)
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
	_, err := p.Call(ctx, carder.Request{
		Input: doctorLLMPrompt, Schema: []byte(doctorLLMSchema), Model: set.Model, Timeout: doctorLLMTimeout,
	})
	if err != nil {
		return fmt.Errorf("provider %s: %w", name, err)
	}
	return nil
}

// doctorLLMSettings reads the carder settings (provider and model) from the
// database with a read-only open. When the database cannot be opened, the
// defaults of the carder apply.
//
// @created-by T026
// @spec FR-001
func doctorLLMSettings(ctx context.Context, cfg config.Config) carder.Settings {
	st, err := store.Open(ctx, config.StorePath(cfg.DataDir), store.ReadOnly)
	if err != nil {
		return carder.Settings{Provider: "claude-cli"}
	}
	defer func() { _ = st.Close() }()
	return carder.ReadSettings(ctx, st)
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
