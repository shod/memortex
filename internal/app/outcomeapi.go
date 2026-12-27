package app

import (
	"context"
	"log/slog"
	"strings"
	"time"

	"github.com/shod/memortex/internal/api"
	"github.com/shod/memortex/internal/exthost"
	"github.com/shod/memortex/internal/outcome"
	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/pkg/apiproto"
	"github.com/shod/memortex/pkg/redact"
)

// outcomeRecorder adapts outcome.Recorder to api.OutcomeRecorder and publishes
// card.created for each new card (FR-031). A duplicate publishes nothing.
//
// @created-by T045
// @spec FR-041
// @spec FR-044
type outcomeRecorder struct {
	rec    *outcome.Recorder
	st     *store.Store // read-write handle, used to read new cards for events
	hub    *api.Hub
	logger *slog.Logger
	// wake starts the quiet time of the Runners that react to a new card (the
	// contradiction check, T018). Nil means no wake.
	wake func()
	// hooks calls the OnCardsStored hooks of the modules after the cards are committed (T024).
	// Nil means no module hook.
	hooks *exthost.Hooks
}

// newOutcomeRecorder builds the recorder with the read-write store, the default
// redactor and the daemon clock.
//
// @created-by T045
// @spec FR-043
func newOutcomeRecorder(st *store.Store, hub *api.Hub, logger *slog.Logger) *outcomeRecorder {
	return &outcomeRecorder{
		rec:    &outcome.Recorder{Store: st, Redactor: redact.Default(), Now: time.Now},
		st:     st,
		hub:    hub,
		logger: logger,
	}
}

// RecordOutcome converts the request, records it and publishes the events.
//
// @created-by T045
// @spec FR-041
// @spec FR-044
func (o *outcomeRecorder) RecordOutcome(ctx context.Context, req apiproto.OutcomeRequest) (apiproto.OutcomeAnswer, []apiproto.FieldProblem, error) {
	in := outcome.Input{Project: req.Project, Summary: req.Summary, Tags: req.Tags}
	for _, d := range req.Decisions {
		in.Decisions = append(in.Decisions, outcome.Decision{Text: d.Text, Reason: d.Reason})
	}
	for _, r := range req.Rejected {
		in.Rejected = append(in.Rejected, outcome.Rejected{Option: r.Option, Reason: r.Reason})
	}
	for _, p := range req.Problems {
		in.Problems = append(in.Problems, outcome.Problem{Problem: p.Problem, Fix: p.Fix})
	}
	ids, problems, err := o.rec.Record(ctx, in)
	if err != nil {
		return apiproto.OutcomeAnswer{}, nil, err
	}
	if len(problems) > 0 {
		out := make([]apiproto.FieldProblem, len(problems))
		for i, p := range problems {
			out[i] = apiproto.FieldProblem{Name: p.Name, Problem: p.Problem}
		}
		return apiproto.OutcomeAnswer{}, out, nil
	}
	if !ids.Duplicate {
		o.publishCreated(ctx, append([]int64{ids.OutcomeCardID}, ids.DecisionCardIDs...))
	}
	return apiproto.OutcomeAnswer{
		OutcomeCardID:   ids.OutcomeCardID,
		DecisionCardIDs: ids.DecisionCardIDs,
		Duplicate:       ids.Duplicate,
	}, nil, nil
}

// publishCreated publishes card.created for each id with the card title, type
// and project, like the carder does. A card that cannot be read is sent with
// its id only. The log never carries card text.
//
// After the events it calls wake (when not nil), so the contradiction check
// starts its quiet time (T018). This does not depend on the hub. Then it calls the
// OnCardsStored hooks of the modules (T024). The cards are committed before this call.
//
// @created-by T045
// @modified-by T018
// @modified-by T024
// @spec FR-031
func (o *outcomeRecorder) publishCreated(ctx context.Context, ids []int64) {
	slugs := map[int64]string{}
	if projects, err := o.st.ListProjects(ctx); err != nil {
		o.logger.Warn("outcome: cannot read projects for events", "error", err.Error())
	} else {
		for _, p := range projects {
			slugs[p.ID] = p.Slug
		}
	}
	for _, id := range ids {
		attrs := map[string]any{"card_id": id, "title": "", "project": "", "type": ""}
		if card, err := o.st.GetCard(ctx, id); err != nil {
			o.logger.Warn("outcome: cannot read card for event", "card_id", id)
		} else {
			attrs["title"], attrs["type"] = card.Title, card.Type
			if card.ProjectID != nil {
				attrs["project"] = slugs[*card.ProjectID]
			}
		}
		publishEvent(o.hub, apiproto.EventCardCreated, attrs)
	}
	if o.wake != nil && len(ids) > 0 {
		o.wake()
	}
	o.hooks.CardsStored(ctx, ids)
}

// noteRecorder adapts outcome.NoteRecorder to api.NoteRecorder and publishes
// card.created for a new card (FR-001). A duplicate publishes nothing.
//
// @created-by T013
// @spec FR-001
type noteRecorder struct {
	rec *outcome.NoteRecorder
	pub *outcomeRecorder // reuses the card.created publisher
}

// newNoteRecorder builds the recorder with the read-write store, the default
// redactor and the daemon clock.
//
// @created-by T013
// @spec FR-001
func newNoteRecorder(st *store.Store, hub *api.Hub, logger *slog.Logger) *noteRecorder {
	return &noteRecorder{
		rec: &outcome.NoteRecorder{Store: st, Redactor: redact.Default(), Now: time.Now},
		pub: &outcomeRecorder{st: st, hub: hub, logger: logger},
	}
}

// RecordNote converts the request, records it and publishes the event for a
// new card. The answer carries the stored type and project slug. After the
// event it calls the OnNoteStored hooks (T024).
//
// @created-by T013
// @modified-by T024
// @spec FR-001
func (n *noteRecorder) RecordNote(ctx context.Context, req apiproto.NoteRequest) (apiproto.NoteAnswer, []apiproto.FieldProblem, error) {
	in := outcome.NoteInput{Text: req.Text, Type: req.Type, Reason: req.Reason, Project: req.Project, Tags: req.Tags}
	ids, problems, err := n.rec.Record(ctx, in)
	if err != nil {
		return apiproto.NoteAnswer{}, nil, err
	}
	if len(problems) > 0 {
		out := make([]apiproto.FieldProblem, len(problems))
		for i, p := range problems {
			out[i] = apiproto.FieldProblem{Name: p.Name, Problem: p.Problem}
		}
		return apiproto.NoteAnswer{}, out, nil
	}
	if !ids.Duplicate {
		n.pub.publishCreated(ctx, []int64{ids.CardID})
		// The hook reads the stored row, so it gets the masked text (T024).
		n.pub.hooks.NoteStored(ctx, ids.CardID)
	}
	typ := strings.TrimSpace(req.Type)
	if typ == "" {
		typ = "note"
	}
	return apiproto.NoteAnswer{
		CardID:    ids.CardID,
		Type:      typ,
		Project:   strings.ToLower(strings.TrimSpace(req.Project)),
		Duplicate: ids.Duplicate,
	}, nil, nil
}

// linkRejecter adapts store.RejectContradiction to api.LinkRejecter. It uses the
// read-write store, because only the daemon writes (constitution IV).
//
// @created-by T026
// @spec FR-011
type linkRejecter struct {
	st *store.Store
}

// newLinkRejecter builds the adapter over the read-write store.
//
// @created-by T026
// @spec FR-011
func newLinkRejecter(st *store.Store) *linkRejecter {
	return &linkRejecter{st: st}
}

// RejectLink removes the automatic contradiction links between two cards and
// marks the pair as rejected. It returns the number of removed links.
//
// @created-by T026
// @spec FR-011
func (l *linkRejecter) RejectLink(ctx context.Context, a, b int64) (int, error) {
	return l.st.RejectContradiction(ctx, a, b)
}
