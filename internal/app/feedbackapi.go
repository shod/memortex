package app

import (
	"context"
	"fmt"
	"log/slog"
	"strconv"
	"strings"

	"github.com/shod/memortex/internal/api"
	"github.com/shod/memortex/internal/quality"
	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/pkg/apiproto"
)

// feedbackStore is the part of the store that the feedback recorder needs.
//
// @created-by T024
// @spec FR-010
type feedbackStore interface {
	AddFeedback(ctx context.Context, in store.FeedbackInput) (store.FeedbackResult, error)
}

// Feedback reason limit setting (data-model of feature 028).
const (
	keyFeedbackReasonMax     = "feedback.reason_max"
	defaultFeedbackReasonMax = 500
)

// feedbackRecorder adapts the quality checks and store.AddFeedback to
// api.FeedbackRecorder and publishes feedback.recorded for each stored mark.
//
// @created-by T024
// @modified-by T029
// @spec FR-010
type feedbackRecorder struct {
	st        feedbackStore
	hub       *api.Hub
	logger    *slog.Logger
	reasonMax int
	// reasonMaxFn, when set, gives the reason limit at each call. It replaces reasonMax.
	reasonMaxFn func(ctx context.Context) int
}

// newFeedbackRecorder builds the recorder. reasonMax is the longest allowed
// reason in runes.
//
// @created-by T024
// @modified-by T029
// @spec FR-010
func newFeedbackRecorder(st feedbackStore, hub *api.Hub, logger *slog.Logger, reasonMax int) *feedbackRecorder {
	return &feedbackRecorder{st: st, hub: hub, logger: logger, reasonMax: reasonMax}
}

// readFeedbackReasonMax returns the stored feedback.reason_max, or the default
// 500 when the setting is missing or outside 50..2000.
//
// @created-by T029
// @spec FR-010
func readFeedbackReasonMax(ctx context.Context, st qualitySettingGetter) int {
	raw, ok, err := st.GetSetting(ctx, keyFeedbackReasonMax)
	if err != nil || !ok {
		return defaultFeedbackReasonMax
	}
	n, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || n < 50 || n > 2000 {
		return defaultFeedbackReasonMax
	}
	return n
}

// RecordFeedback validates, masks and stores one mark and publishes the event.
// Problems come back as field problems with no store call. A repeat mark gives
// Duplicate true and no event. The reason text is never logged.
//
// @created-by T024
// @modified-by T029
// @spec FR-010
func (f *feedbackRecorder) RecordFeedback(ctx context.Context, req apiproto.FeedbackRequest) (apiproto.FeedbackAnswer, []apiproto.FieldProblem, error) {
	reasonMax := f.reasonMax
	if f.reasonMaxFn != nil {
		reasonMax = f.reasonMaxFn(ctx)
	}
	mark := quality.Mark{CardID: req.CardID, Verdict: req.Verdict, Reason: req.Reason, Source: req.Source, Client: req.Client}
	if ps := quality.ValidateFeedback(mark, reasonMax); len(ps) > 0 {
		out := make([]apiproto.FieldProblem, 0, len(ps))
		for _, p := range ps {
			out = append(out, apiproto.FieldProblem{Name: p.Field, Problem: p.Problem})
		}
		return apiproto.FeedbackAnswer{}, out, nil
	}
	mark = quality.MaskFeedback(mark)

	res, err := f.st.AddFeedback(ctx, store.FeedbackInput{
		CardID: mark.CardID, Verdict: mark.Verdict, Reason: mark.Reason, Source: mark.Source, Client: mark.Client,
	})
	if err != nil {
		return apiproto.FeedbackAnswer{}, nil, fmt.Errorf("add feedback: %w", err)
	}
	if !res.Duplicate {
		publishEvent(f.hub, apiproto.EventFeedbackRecorded, map[string]any{"card_id": mark.CardID, "verdict": mark.Verdict})
	}
	return apiproto.FeedbackAnswer{CardID: mark.CardID, Duplicate: res.Duplicate, Useful: res.Useful, Wrong: res.Wrong}, nil, nil
}

// usageStore is the part of the store that the usage recorder needs.
//
// @created-by T043
// @spec FR-005
type usageStore interface {
	AddUsage(ctx context.Context, returned, opened []int64) error
}

// usageRecorder adapts store.AddUsage to api.UsageRecorder. It stores counts only.
//
// @created-by T043
// @spec FR-005
type usageRecorder struct {
	st usageStore
}

// newUsageRecorder builds the recorder over the store.
//
// @created-by T043
// @spec FR-005
func newUsageRecorder(st usageStore) *usageRecorder {
	return &usageRecorder{st: st}
}

// RecordUsage adds the returned and opened card ids to the usage counters.
// Unknown ids are skipped by the store. It publishes no event.
//
// @created-by T043
// @spec FR-005
func (u *usageRecorder) RecordUsage(ctx context.Context, req apiproto.UsageRequest) error {
	if err := u.st.AddUsage(ctx, req.Returned, req.Opened); err != nil {
		return fmt.Errorf("add usage: %w", err)
	}
	return nil
}
