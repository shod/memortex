package exthost

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/shod/memortex/ext"
	"github.com/shod/memortex/internal/store"
)

// storedTimeLayout is the layout of every time that the store keeps as text.
const storedTimeLayout = "2006-01-02T15:04:05.000Z07:00"

// cardReader is the ext.CardReader over the store. The daemon, the tool and the command
// contexts all read cards through it; the store behind it must be a read-only handle in the
// tool and the command process.
//
// @created-by T026
type cardReader struct {
	st *store.Store
	// scopes lists the card scopes that the reader may return. Nil means no filter (the daemon).
	scopes []string
}

// scopedCards is the ext.CardReader of a tool or a command. It reads only the cards inside the
// ceiling of the call: it resolves the ceiling on every read and fails closed. A scope that
// cannot be resolved (a bad allowlist on a team-only instance, an unknown ceiling) gives an
// error and no card.
//
// @created-by T020
// @spec FR-012
// @spec FR-025
type scopedCards struct {
	open    func(ctx context.Context) (*store.Store, error)
	resolve func(ctx context.Context, requested string) (ext.ScopeDecision, error)
}

// ceilingScopes returns the card scopes that the ceiling of the call allows. It asks for the
// widest scope ("all"); the core rule cuts it to the ceiling.
func (r scopedCards) ceilingScopes(ctx context.Context) ([]string, error) {
	if r.resolve == nil {
		return nil, errors.New("exthost: the scope of the call is not resolved")
	}
	d, err := r.resolve(ctx, "all")
	if err != nil {
		return nil, err
	}
	switch d.Scope {
	case "all":
		return []string{"personal", "team"}, nil
	case "personal":
		return []string{"personal"}, nil
	case "team":
		return []string{"team"}, nil
	default:
		return nil, errors.New("exthost: the scope of the call is not clear")
	}
}

// reader returns the card reader of the store, limited to the ceiling.
func (r scopedCards) reader(ctx context.Context) (cardReader, error) {
	scopes, err := r.ceilingScopes(ctx)
	if err != nil {
		return cardReader{}, err
	}
	st, err := r.open(ctx)
	if err != nil {
		return cardReader{}, err
	}
	return cardReader{st: st, scopes: scopes}, nil
}

// Page returns one page of cards inside the ceiling.
func (r scopedCards) Page(ctx context.Context, q ext.CardPageQuery) ([]ext.Card, error) {
	cr, err := r.reader(ctx)
	if err != nil {
		return nil, err
	}
	return cr.Page(ctx, q)
}

// ByIDs returns the cards with the given ids that are inside the ceiling.
func (r scopedCards) ByIDs(ctx context.Context, ids []int64) ([]ext.Card, error) {
	cr, err := r.reader(ctx)
	if err != nil {
		return nil, err
	}
	return cr.ByIDs(ctx, ids)
}

// Page returns one page of cards.
func (r cardReader) Page(ctx context.Context, q ext.CardPageQuery) ([]ext.Card, error) {
	sq := store.ExtCardPageQuery{
		After: toStoreCursor(q.After), UpTo: toStoreCursor(q.UpTo),
		ExcludeTypes: q.ExcludeTypes, Limit: q.Limit, Scopes: r.scopes,
	}
	switch q.Order {
	case ext.ByUpdated:
		sq.Order = store.ExtCardByUpdated
	case ext.ByOccurred:
		sq.Order = store.ExtCardByOccurred
	default:
		return nil, fmt.Errorf("exthost: unknown card order %d", q.Order)
	}
	rows, err := r.st.ExtCardPage(ctx, sq)
	if err != nil {
		return nil, err
	}
	return fromStoreCards(rows)
}

// ByIDs returns the cards with the given ids.
func (r cardReader) ByIDs(ctx context.Context, ids []int64) ([]ext.Card, error) {
	rows, err := r.st.ExtCardsByIDsInScopes(ctx, ids, r.scopes)
	if err != nil {
		return nil, err
	}
	return fromStoreCards(rows)
}

func toStoreCursor(c ext.CardCursor) store.ExtCardCursor {
	if c.IsZero() {
		return store.ExtCardCursor{}
	}
	if c.Time.IsZero() {
		return store.ExtCardCursor{ID: c.ID}
	}
	return store.ExtCardCursor{Time: c.Time.UTC().Format(storedTimeLayout), ID: c.ID}
}

// fromStoreCards maps the store rows to ext.Card. It is the one place of this mapping.
//
// @created-by T026
func fromStoreCards(rows []store.ExtCard) ([]ext.Card, error) {
	out := make([]ext.Card, 0, len(rows))
	for _, r := range rows {
		c := ext.Card{
			ID: r.CardID, ItemID: r.ItemID, SegmentID: r.SegmentID, SourceKind: r.SourceKind,
			ItemPath: r.ItemPath, ItemTitle: r.ItemTitle, Type: r.Type, Project: r.Project, Scope: r.Scope,
			Title: r.Title, Summary: r.Summary, Keywords: splitKeywords(r.Keywords), AtomsText: r.AtomsText,
			SegmentText: r.SegmentText, Entities: r.Entities,
		}
		var err error
		if c.StartedAt, err = parseStoredTime(r.StartedAt); err != nil {
			return nil, err
		}
		if c.OccurredAt, err = parseStoredTime(r.OccurredAt); err != nil {
			return nil, err
		}
		if c.CreatedAt, err = parseStoredTime(r.CreatedAt); err != nil {
			return nil, err
		}
		if c.UpdatedAt, err = parseStoredTime(r.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, nil
}

// parseStoredTime reads a stored time. Empty text is the zero time.
func parseStoredTime(s string) (time.Time, error) {
	if s == "" {
		return time.Time{}, nil
	}
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return time.Time{}, errors.New("exthost: a stored time is not valid")
	}
	return t, nil
}

// splitKeywords splits the stored keyword text (joined with ", ").
func splitKeywords(s string) []string {
	var out []string
	for _, k := range strings.Split(s, ",") {
		if k = strings.TrimSpace(k); k != "" {
			out = append(out, k)
		}
	}
	return out
}
