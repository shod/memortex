package app

import (
	"context"
	"errors"
	"net"
	"syscall"

	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/mcpserver"
	"github.com/shod/memortex/pkg/apiclient"
	"github.com/shod/memortex/pkg/apiproto"
)

// wsaeConnRefused is the Windows socket error "connection refused". On Windows
// errors.Is(err, syscall.ECONNREFUSED) does not match it.
const wsaeConnRefused syscall.Errno = 10061

// mcpDaemon adapts the API client to mcpserver.Daemon. It runs
// apiclient.Discover on every call, so a daemon started later is found and a
// changed token is read again.
//
// @created-by T044
// @spec FR-040
type mcpDaemon struct {
	overrides config.Overrides
	env       func(string) string
}

// newMCPDaemon builds the adapter for the folders of a config. It returns the
// interface type, so the architecture linter sees no app type injected into
// the mcpserver component.
//
// @created-by T044
func newMCPDaemon(cfg config.Config) mcpserver.Daemon {
	return &mcpDaemon{
		overrides: config.Overrides{ConfigPath: cfg.ConfigPath, DataDir: cfg.DataDir},
		env:       func(string) string { return "" },
	}
}

// RecordOutcome sends the outcome to the daemon API (POST /outcomes) and maps
// the errors to the values that the record_outcome tool reads.
//
// @created-by T044
// @spec FR-040
// @spec FR-041
func (d *mcpDaemon) RecordOutcome(ctx context.Context, in mcpserver.OutcomeInput) (mcpserver.OutcomeResult, error) {
	ep, err := apiclient.Discover(apiclient.DiscoverOptions{ConfigPath: d.overrides.ConfigPath, DataDir: d.overrides.DataDir, Getenv: d.env})
	if err != nil {
		return mcpserver.OutcomeResult{}, mapDaemonError(err)
	}
	ans, err := apiclient.New(ep).RecordOutcome(ctx, outcomeRequest(in))
	if err != nil {
		return mcpserver.OutcomeResult{}, mapDaemonError(err)
	}
	return mcpserver.OutcomeResult{
		OutcomeCardID:   ans.OutcomeCardID,
		DecisionCardIDs: ans.DecisionCardIDs,
		Duplicate:       ans.Duplicate,
	}, nil
}

// RecordNote sends the note to the daemon API (POST /notes) and maps the
// errors like RecordOutcome does.
//
// @created-by T009
// @modified-by T014
// @spec FR-004
func (d *mcpDaemon) RecordNote(ctx context.Context, in mcpserver.NoteInput) (mcpserver.NoteResult, error) {
	ep, err := apiclient.Discover(apiclient.DiscoverOptions{ConfigPath: d.overrides.ConfigPath, DataDir: d.overrides.DataDir, Getenv: d.env})
	if err != nil {
		return mcpserver.NoteResult{}, mapDaemonError(err)
	}
	req := apiproto.NoteRequest{Text: in.Text, Type: in.Type, Reason: in.Reason, Project: in.Project, Tags: in.Tags}
	ans, err := apiclient.New(ep).RecordNote(ctx, req)
	if err != nil {
		return mcpserver.NoteResult{}, mapDaemonError(err)
	}
	return mcpserver.NoteResult{CardID: ans.CardID, Type: ans.Type, Project: ans.Project, Duplicate: ans.Duplicate}, nil
}

// RateCard sends the card mark to the daemon API (POST /feedback) and maps the
// errors like RecordNote does.
//
// @created-by T025
// @modified-by T030
// @spec FR-001
func (d *mcpDaemon) RateCard(ctx context.Context, in mcpserver.RateInput) (mcpserver.RateResult, error) {
	ep, err := apiclient.Discover(apiclient.DiscoverOptions{ConfigPath: d.overrides.ConfigPath, DataDir: d.overrides.DataDir, Getenv: d.env})
	if err != nil {
		return mcpserver.RateResult{}, mapDaemonError(err)
	}
	req := apiproto.FeedbackRequest{CardID: in.CardID, Verdict: in.Verdict, Reason: in.Reason, Source: in.Source, Client: in.Client}
	ans, err := apiclient.New(ep).RateCard(ctx, req)
	if err != nil {
		return mcpserver.RateResult{}, mapDaemonError(err)
	}
	return mcpserver.RateResult{CardID: ans.CardID, Duplicate: ans.Duplicate, Useful: ans.Useful, Wrong: ans.Wrong}, nil
}

// ReportFailure sends a failed tool call to the daemon API (POST
// /mcp/failures) and maps the errors like RecordOutcome does.
//
// @created-by T047
// @modified-by T055
// @spec FR-052
func (d *mcpDaemon) ReportFailure(ctx context.Context, f mcpserver.Failure) error {
	ep, err := apiclient.Discover(apiclient.DiscoverOptions{ConfigPath: d.overrides.ConfigPath, DataDir: d.overrides.DataDir, Getenv: d.env})
	if err != nil {
		return mapDaemonError(err)
	}
	rep := apiproto.MCPFailureReport{Tool: f.Tool, At: apiproto.Time{Time: f.At}, Error: f.Error}
	if err := apiclient.New(ep).ReportMCPFailure(ctx, rep); err != nil {
		return mapDaemonError(err)
	}
	return nil
}

// ReportUsage sends the card ids of a tool call to the daemon API (POST
// /usage) and maps the errors like RecordOutcome does.
//
// @created-by T041
// @modified-by T044
// @spec FR-025
func (d *mcpDaemon) ReportUsage(ctx context.Context, in mcpserver.UsageReport) error {
	ep, err := apiclient.Discover(apiclient.DiscoverOptions{ConfigPath: d.overrides.ConfigPath, DataDir: d.overrides.DataDir, Getenv: d.env})
	if err != nil {
		return mapDaemonError(err)
	}
	req := apiproto.UsageRequest{Tool: in.Tool, Returned: in.Returned, Opened: in.Opened}
	if err := apiclient.New(ep).ReportUsage(ctx, req); err != nil {
		return mapDaemonError(err)
	}
	return nil
}

// outcomeRequest converts the tool input to the API request.
//
// @created-by T044
func outcomeRequest(in mcpserver.OutcomeInput) apiproto.OutcomeRequest {
	req := apiproto.OutcomeRequest{Project: in.Project, Summary: in.Summary, Tags: in.Tags}
	for _, d := range in.Decisions {
		req.Decisions = append(req.Decisions, apiproto.OutcomeDecision{Text: d.Text, Reason: d.Reason})
	}
	for _, r := range in.Rejected {
		req.Rejected = append(req.Rejected, apiproto.OutcomeRejected{Option: r.Option, Reason: r.Reason})
	}
	for _, p := range in.Problems {
		req.Problems = append(req.Problems, apiproto.OutcomeProblem{Problem: p.Problem, Fix: p.Fix})
	}
	return req
}

// mapDaemonError maps an apiclient error to mcpserver.ErrDaemonNotRunning or
// *mcpserver.DaemonError. The reasons are short fixed texts: they never hold
// the token or input values.
//
// @created-by T044
// @modified-by T016
// @spec FR-040
func mapDaemonError(err error) error {
	var ae *apiproto.APIError
	var opErr *net.OpError
	switch {
	case errors.Is(err, apiclient.ErrNotRunning),
		errors.Is(err, syscall.ECONNREFUSED),
		errors.Is(err, wsaeConnRefused),
		errors.As(err, &opErr) && opErr.Op == "dial":
		return mcpserver.ErrDaemonNotRunning
	case errors.Is(err, apiclient.ErrUnauthorized):
		return &mcpserver.DaemonError{Code: apiproto.CodeUnavailable, Reason: "the API rejected the token"}
	case errors.As(err, &ae):
		de := &mcpserver.DaemonError{Code: ae.Code}
		if ae.Code == apiproto.CodeUnavailable {
			de.Reason = "the daemon answered 503"
		}
		if ae.Code == apiproto.CodeBadRequest {
			for _, f := range ae.Fields {
				de.Fields = append(de.Fields, mcpserver.FieldProblem{Name: f.Name, Problem: f.Problem})
			}
		}
		switch ae.Code {
		case apiproto.CodeBadRequest, apiproto.CodeNotFound, apiproto.CodeConflict, apiproto.CodeTooLarge, apiproto.CodeNotReady:
			// The refusal of a case write names ids and node ids only, so the tool shows it.
			de.Message = ae.Message
		}
		return de
	case errors.Is(err, context.DeadlineExceeded):
		return &mcpserver.DaemonError{Code: apiproto.CodeUnavailable, Reason: "the request timed out"}
	default:
		return &mcpserver.DaemonError{Code: apiproto.CodeUnavailable, Reason: "the API request failed"}
	}
}
