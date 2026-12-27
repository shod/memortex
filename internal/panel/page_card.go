package panel

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"github.com/shod/memortex/pkg/apiproto"
)

// cardData is the card view model (data-model.md, Card).
//
// @created-by T027
// @spec FR-033
type cardData struct {
	Card apiproto.FullCard
	// NotFound is true when the card does not exist or the id is not a number.
	NotFound bool
	// Feedback is the feedback block (feature 028).
	//
	// @created-by T047
	Feedback feedbackBlock
}

// feedbackBlock is the view model of the feedback block of the card page.
//
// @created-by T047
// @spec FR-091
type feedbackBlock struct {
	ID          int64
	Useful      int
	Wrong       int
	MarkedWrong bool
	// Reason is the text of the reason field; a failed form keeps it.
	Reason string
	// ReasonProblem and VerdictProblem are the field problems to show inline.
	ReasonProblem  string
	VerdictProblem string
	// Error is a problem that has no field; Notice is a note after a saved mark.
	Error  string
	Notice string
}

// feedbackBlockOf builds the block of a card. A card with no marks shows 0 and 0.
//
// @created-by T047
// @spec FR-091
func feedbackBlockOf(c apiproto.FullCard) feedbackBlock {
	b := feedbackBlock{ID: c.ID}
	if c.Feedback != nil {
		b.Useful, b.Wrong, b.MarkedWrong = c.Feedback.Useful, c.Feedback.Wrong, c.Feedback.MarkedWrong
	}
	return b
}

// cardPage is what the card template gets: the view and the view model.
type cardPage struct {
	PageView
	Data cardData
}

// cardView loads one card. The bool is true when the daemon says the card does
// not exist; that answer is not an error of the link, so it has no banner.
//
// @created-by T027
// @spec FR-033
func (v *views) cardView(ctx context.Context, id int64) (PageView, bool) {
	notFound := false
	pv := loadView(v, "card/"+strconv.FormatInt(id, 10), func() (cardData, error) {
		c, err := v.be.Card(ctx, id)
		var ae *apiproto.APIError
		if errors.As(err, &ae) && ae.Code == apiproto.CodeNotFound {
			notFound = true
		}
		return cardData{Card: c, Feedback: feedbackBlockOf(c)}, err
	})
	return pv, notFound
}

// cardNotFound writes the 404 page of a card.
//
// @created-by T047
// @spec FR-033
func cardNotFound(w http.ResponseWriter, r *http.Request, rend *renderer, vs *views) {
	rend.renderStatus(w, http.StatusNotFound, "card.html", Page{
		Title: "Card not found", Header: headerQuickSearch, Side: vs.side(r.Context()), Data: cardPage{PageView{Banner: bannerNone}, cardData{NotFound: true}},
	})
}

// cardHandler serves the card page "/cards/{id}". A bad or unknown id gets the
// status 404 with a link to the search page.
//
// @created-by T025
// @modified-by T027, T047
// @spec FR-033, FR-080
func cardHandler(rend *renderer, vs *views) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil || id <= 0 {
			cardNotFound(w, r, rend, vs)
			return
		}
		pv, notFound := vs.cardView(r.Context(), id)
		if notFound {
			cardNotFound(w, r, rend, vs)
			return
		}
		d, _ := pv.Data.(cardData)
		rend.render(w, "card.html", Page{
			Title: "Card", TitleID: d.Card.ID, Header: headerQuickSearch, Side: vs.side(r.Context()), Banner: pv.BannerText(), Data: cardPage{pv, d},
		})
	}
}

// feedbackAnswer finishes a failed or checked mark. A partial htmx request gets
// the block with status 200 (htmx does not swap a 4xx answer); everything else
// gets the full card page with the given status, so a browser with no
// JavaScript sees the problem too.
//
// @created-by T047
// @spec FR-091
func feedbackAnswer(w http.ResponseWriter, r *http.Request, rend *renderer, vs *views, id int64, edit func(*feedbackBlock), status int) {
	w.Header().Set("Vary", "HX-Request, HX-Boosted, HX-History-Restore-Request")
	pv, notFound := vs.cardView(r.Context(), id)
	if notFound {
		cardNotFound(w, r, rend, vs)
		return
	}
	d, _ := pv.Data.(cardData)
	d.Feedback.ID = id
	edit(&d.Feedback)
	if isPartialRequest(r) {
		rend.renderPart(w, "card.html", "card-feedback", d.Feedback)
		return
	}
	rend.renderStatus(w, status, "card.html", Page{
		Title: "Card", TitleID: d.Card.ID, Header: headerQuickSearch, Side: vs.side(r.Context()), Banner: pv.BannerText(), Data: cardPage{pv, d},
	})
}

// applyFeedbackProblems copies the field problems of the daemon into the block.
//
// @created-by T047
// @spec FR-001
func applyFeedbackProblems(b *feedbackBlock, fields []apiproto.FieldProblem) {
	for _, f := range fields {
		switch f.Name {
		case "reason":
			b.ReasonProblem = f.Problem
		case "verdict":
			b.VerdictProblem = f.Problem
		default:
			b.Error = "The mark was not saved: " + f.Problem
		}
	}
	if b.ReasonProblem == "" && b.VerdictProblem == "" && b.Error == "" {
		b.Error = "The mark was not saved. Check the input."
	}
}

// cardFeedbackHandler serves "POST /cards/{id}/feedback": it sends the mark to the
// daemon with source "user" and client "panel". A saved mark answers 303 to the
// card page (PRG) or, for htmx, the new block. A bad verdict is stopped here.
//
// @created-by T047
// @spec FR-001, FR-091
func cardFeedbackHandler(rend *renderer, vs *views) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil || id <= 0 {
			cardNotFound(w, r, rend, vs)
			return
		}
		verdict, reason := r.PostFormValue("verdict"), r.PostFormValue("reason")
		if verdict != "useful" && verdict != "wrong" {
			feedbackAnswer(w, r, rend, vs, id, func(b *feedbackBlock) {
				b.Reason, b.VerdictProblem = reason, "Select Useful or Wrong."
			}, http.StatusBadRequest)
			return
		}
		ans, err := vs.be.RateCard(r.Context(), apiproto.FeedbackRequest{
			CardID: id, Verdict: verdict, Reason: reason, Source: "user", Client: "panel",
		})
		var ae *apiproto.APIError
		switch {
		case err == nil:
			if !isPartialRequest(r) {
				http.Redirect(w, r, "/cards/"+strconv.FormatInt(id, 10), http.StatusSeeOther)
				return
			}
			feedbackAnswer(w, r, rend, vs, id, func(b *feedbackBlock) {
				b.Notice = "Mark saved."
				if ans.Duplicate {
					b.Notice = "You already sent this mark."
				}
			}, http.StatusOK)
		case errors.As(err, &ae) && (ae.Code == apiproto.CodeCardNotFound || ae.Code == apiproto.CodeNotFound):
			cardNotFound(w, r, rend, vs)
		case errors.As(err, &ae) && ae.Code == apiproto.CodeBadRequest:
			feedbackAnswer(w, r, rend, vs, id, func(b *feedbackBlock) {
				b.Reason = reason
				applyFeedbackProblems(b, ae.Fields)
			}, http.StatusBadRequest)
		default:
			feedbackAnswer(w, r, rend, vs, id, func(b *feedbackBlock) {
				b.Reason, b.Error = reason, "The mark was not saved. Try again."
			}, http.StatusServiceUnavailable)
		}
	}
}

// cardRoutes registers the card page "GET /cards/{id}" and the action
// "POST /cards/{id}/feedback".
//
// @created-by T047
// @spec FR-033, FR-091
func cardRoutes(mux *http.ServeMux, rend *renderer, vs *views) {
	mux.HandleFunc("GET /cards/{id}", cardHandler(rend, vs))
	mux.HandleFunc("POST /cards/{id}/feedback", cardFeedbackHandler(rend, vs))
}
