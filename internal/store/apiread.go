package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// maxCardPageLimit is the largest page size CardPage accepts.
//
// @created-by T020
const maxCardPageLimit = 100

// CardPageQuery selects one page of cards for the local API.
//
// @created-by T017
// @spec FR-013
type CardPageQuery struct {
	Namespace string      // default "personal"
	Project   string      // slug, optional
	Type      string      // optional
	From, To  time.Time   // optional, inclusive local days converted by the caller
	Limit     int         // 1..100
	After     *CardCursor // nil = first page
}

// CardCursor is the keyset position after the last row of a page.
//
// @created-by T017
// @spec FR-013
type CardCursor struct {
	OccurredAt time.Time
	ID         int64
}

// LinkedCard is a card directly linked to another card, with the link kind.
//
// @created-by T017
// @spec FR-015
type LinkedCard struct {
	ShortCardRow
	Kind string // link relation: related, supersedes, fixes, continues
}

// CardGraph is a card with its entities and its directly linked cards.
//
// @created-by T017
// @spec FR-015
type CardGraph struct {
	Card     ShortCardRow
	Entities []Entity
	Linked   []LinkedCard
	Origin   CardOrigin // instance that owns the card (FR-017)
}

// CardPage lists short cards newest first, by keyset on (occurred_at DESC, id DESC).
// The next cursor is nil on the last page. A Limit outside 1..100 gives ErrInvalidArgument.
//
// It runs one query that reads Limit+1 rows to know if another page exists.
//
// @created-by T017
// @modified-by T020
// @spec FR-013
// @spec FR-019
func (s *Store) CardPage(ctx context.Context, q CardPageQuery) ([]ShortCardRow, *CardCursor, error) {
	if q.Limit < 1 || q.Limit > maxCardPageLimit {
		return nil, nil, fmt.Errorf("%w: limit %d outside 1..%d", ErrInvalidArgument, q.Limit, maxCardPageLimit)
	}
	ns := q.Namespace
	if ns == "" {
		ns = defaultNamespace
	}
	var from, to, afterAt string
	var afterID int64
	hasFrom, hasTo, hasAfter := 0, 0, 0
	if !q.From.IsZero() {
		hasFrom, from = 1, formatTime(q.From)
	}
	if !q.To.IsZero() {
		hasTo, to = 1, formatTime(q.To)
	}
	if q.After != nil {
		hasAfter, afterAt, afterID = 1, formatTime(q.After.OccurredAt), q.After.ID
	}
	rows, err := s.db.QueryContext(ctx,
		selectShortCards+`
		 WHERE c.namespace = ?
		   AND (? = '' OR p.slug = ?)
		   AND (? = '' OR c.card_type = ?)
		   AND (? = 0 OR c.occurred_at >= ?)
		   AND (? = 0 OR c.occurred_at <= ?)
		   AND (? = 0 OR c.occurred_at < ? OR (c.occurred_at = ? AND c.id < ?))
		 ORDER BY c.occurred_at DESC, c.id DESC
		 LIMIT ?`,
		ns, q.Project, q.Project, q.Type, q.Type,
		hasFrom, from, hasTo, to, hasAfter, afterAt, afterAt, afterID,
		q.Limit+1)
	if err != nil {
		return nil, nil, fmt.Errorf("store: card page: %w", err)
	}
	out, err := collectShortCards(rows)
	if err != nil {
		return nil, nil, fmt.Errorf("store: card page: %w", err)
	}
	if len(out) <= q.Limit {
		return out, nil, nil
	}
	out = out[:q.Limit]
	last := out[len(out)-1]
	return out, &CardCursor{OccurredAt: last.OccurredAt, ID: last.ID}, nil
}

// CardGraph returns the card, its entities and its directly linked cards.
// It returns ErrNotFound when the card does not exist.
//
// Links count in both directions; the kind is the stored relation.
//
// @created-by T017
// @modified-by T020
// @spec FR-015
// @spec FR-019
func (s *Store) CardGraph(ctx context.Context, id int64) (CardGraph, error) {
	g := CardGraph{}
	row, err := scanShortCard(s.db.QueryRowContext(ctx, selectShortCards+` WHERE c.id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return CardGraph{}, ErrNotFound
	}
	if err != nil {
		return CardGraph{}, fmt.Errorf("store: card %d graph: %w", id, err)
	}
	g.Card = row
	if g.Origin, err = s.cardOrigin(ctx, id); err != nil {
		return CardGraph{}, err
	}
	if g.Entities, err = s.cardEntities(ctx, id); err != nil {
		return CardGraph{}, err
	}

	rows, err := s.db.QueryContext(ctx,
		`SELECT `+shortCardColumns+`, l.relation
		 FROM (SELECT dst_card_id AS other, relation FROM card_links WHERE src_card_id = ?1
		       UNION
		       SELECT src_card_id AS other, relation FROM card_links WHERE dst_card_id = ?1) l
		 JOIN cards c ON c.id = l.other
		 LEFT JOIN projects p ON p.id = c.project_id
		 WHERE l.other <> ?1
		 ORDER BY c.occurred_at DESC, c.id DESC, l.relation`, id)
	if err != nil {
		return CardGraph{}, fmt.Errorf("store: card %d linked: %w", id, err)
	}
	defer func() { _ = rows.Close() }()
	g.Linked = []LinkedCard{}
	for rows.Next() {
		var (
			lc       LinkedCard
			occurred string
		)
		if err := rows.Scan(&lc.ID, &lc.Title, &lc.Summary, &lc.Type, &lc.Project, &occurred, &lc.Scope, &lc.Kind); err != nil {
			return CardGraph{}, fmt.Errorf("store: card %d linked: %w", id, err)
		}
		t, err := time.Parse(time.RFC3339Nano, occurred)
		if err != nil {
			return CardGraph{}, fmt.Errorf("store: parse card time %q: %w", occurred, err)
		}
		lc.OccurredAt = t.UTC()
		g.Linked = append(g.Linked, lc)
	}
	if err := rows.Err(); err != nil {
		return CardGraph{}, fmt.Errorf("store: card %d linked: %w", id, err)
	}
	return g, nil
}

// SegmentCounts counts segments by queue status. Every status is present;
// a status with no segments has the count 0.
//
// @created-by T037
// @spec FR-017
type SegmentCounts struct {
	Open       int
	Pending    int
	Processing int
	Carded     int
	Skipped    int
	Failed     int
}

// FailedSegment is one failed segment in the queue summary.
//
// LastError is returned as stored. The writer (FailBatch) stores safe, redacted
// text of at most 500 characters, so the reader does not redact it again.
// UpdatedAt is the time of the last failure; segments have no such column, so the
// implementation (T040) takes the newest llm_calls.ended_at of the batch and falls
// back to the segment creation time.
//
// @created-by T037
// @spec FR-017
type FailedSegment struct {
	SegmentID int64
	Source    string // source name
	ItemTitle string
	Attempts  int
	LastError string
	UpdatedAt time.Time
}

// QueueSummary counts segments by status and lists the newest failed ones.
//
// @created-by T037
// @spec FR-017
type QueueSummary struct {
	Counts SegmentCounts
	Failed []FailedSegment // newest first, at most the requested limit; never nil
}

// CostDay is the llm_calls usage of one budget day (YYYY-MM-DD).
//
// @created-by T037
// @spec FR-018
type CostDay struct {
	Day   string
	USD   float64
	Cards int
}

// CostMonth is the llm_calls usage from FromDay to today, both inclusive.
//
// @created-by T037
// @spec FR-018
type CostMonth struct {
	FromDay string
	USD     float64
	Cards   int
}

// CostSummary is the spend of today, of the month so far and of the last days.
// The budget limits are settings; the API handler adds them.
//
// @created-by T037
// @spec FR-018
type CostSummary struct {
	Today CostDay
	Month CostMonth
	Days  []CostDay // one entry per day ending today, oldest first, zero days included
}

// QueueSummary counts segments by status and lists the failedLimit newest failed
// segments with their source, item title, attempts and last error.
//
// The counts come from one GROUP BY over idx_segments_queue. The failed list is newest
// first by segment id; UpdatedAt is the newest ended_at of the batch's llm_calls
// (idx_llm_calls_batch), or the segment creation time when the batch has no calls.
// A negative failedLimit gives ErrInvalidArgument.
//
// @created-by T037
// @modified-by T040
// @spec FR-017
// @spec FR-019
func (s *Store) QueueSummary(ctx context.Context, failedLimit int) (QueueSummary, error) {
	if failedLimit < 0 {
		return QueueSummary{}, fmt.Errorf("%w: failed limit %d is negative", ErrInvalidArgument, failedLimit)
	}
	out := QueueSummary{Failed: []FailedSegment{}}

	counts, err := s.db.QueryContext(ctx, `SELECT status, COUNT(*) FROM segments GROUP BY status`)
	if err != nil {
		return QueueSummary{}, fmt.Errorf("store: queue summary counts: %w", err)
	}
	defer func() { _ = counts.Close() }()
	for counts.Next() {
		var (
			status string
			n      int
		)
		if err := counts.Scan(&status, &n); err != nil {
			return QueueSummary{}, fmt.Errorf("store: queue summary counts: %w", err)
		}
		switch status {
		case "open":
			out.Counts.Open = n
		case "pending":
			out.Counts.Pending = n
		case "processing":
			out.Counts.Processing = n
		case "carded":
			out.Counts.Carded = n
		case "skipped":
			out.Counts.Skipped = n
		case "failed":
			out.Counts.Failed = n
		}
	}
	if err := counts.Err(); err != nil {
		return QueueSummary{}, fmt.Errorf("store: queue summary counts: %w", err)
	}

	rows, err := s.db.QueryContext(ctx,
		`SELECT sg.id, src.name, COALESCE(i.title, ''), sg.attempts, COALESCE(sg.last_error, ''),
		        COALESCE((SELECT MAX(c.ended_at) FROM llm_calls c WHERE c.batch_id = sg.batch_id), sg.created_at)
		 FROM segments sg
		 JOIN items i ON i.id = sg.item_id
		 JOIN sources src ON src.id = i.source_id
		 WHERE sg.status = 'failed'
		 ORDER BY sg.id DESC
		 LIMIT ?`, failedLimit)
	if err != nil {
		return QueueSummary{}, fmt.Errorf("store: queue summary failed: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var (
			f       FailedSegment
			updated string
		)
		if err := rows.Scan(&f.SegmentID, &f.Source, &f.ItemTitle, &f.Attempts, &f.LastError, &updated); err != nil {
			return QueueSummary{}, fmt.Errorf("store: queue summary failed: %w", err)
		}
		t, err := time.Parse(time.RFC3339Nano, updated)
		if err != nil {
			return QueueSummary{}, fmt.Errorf("store: parse failure time %q: %w", updated, err)
		}
		f.UpdatedAt = t.UTC()
		out.Failed = append(out.Failed, f)
	}
	if err := rows.Err(); err != nil {
		return QueueSummary{}, fmt.Errorf("store: queue summary failed: %w", err)
	}
	return out, nil
}

// CostSummary sums llm_calls and contradiction_calls by budget_day; the contradiction
// calls add cost but no cards. today and monthStart are budget days
// (YYYY-MM-DD). Days has one entry for each of the last days budget days ending
// today, oldest first, with zero entries for days without calls. The month covers
// monthStart..today, both inclusive.
//
// One GROUP BY query over idx_llm_calls_day reads the whole range. A days value
// below 1 or a day that is not YYYY-MM-DD gives ErrInvalidArgument.
//
// @created-by T037
// @modified-by T040
// @modified-by T007
// @spec FR-018
// @spec FR-019
// @spec FR-007
func (s *Store) CostSummary(ctx context.Context, today, monthStart string, days int) (CostSummary, error) {
	if days < 1 {
		return CostSummary{}, fmt.Errorf("%w: days %d is below 1", ErrInvalidArgument, days)
	}
	todayT, err := time.Parse(time.DateOnly, today)
	if err != nil {
		return CostSummary{}, fmt.Errorf("%w: today %q is not YYYY-MM-DD", ErrInvalidArgument, today)
	}
	if _, err := time.Parse(time.DateOnly, monthStart); err != nil {
		return CostSummary{}, fmt.Errorf("%w: month start %q is not YYYY-MM-DD", ErrInvalidArgument, monthStart)
	}
	firstDay := todayT.AddDate(0, 0, -(days - 1)).Format(time.DateOnly)
	low := min(firstDay, monthStart) // YYYY-MM-DD strings compare in date order

	rows, err := s.db.QueryContext(ctx,
		`SELECT budget_day, SUM(cost_usd), SUM(cards) FROM (
			SELECT budget_day, cost_usd, cards FROM llm_calls
			WHERE budget_day >= ?1 AND budget_day <= ?2
			UNION ALL
			SELECT budget_day, cost_usd, 0 FROM contradiction_calls
			WHERE budget_day >= ?1 AND budget_day <= ?2)
		 GROUP BY budget_day`, low, today)
	if err != nil {
		return CostSummary{}, fmt.Errorf("store: cost summary: %w", err)
	}
	defer func() { _ = rows.Close() }()
	byDay := map[string]CostDay{}
	out := CostSummary{Month: CostMonth{FromDay: monthStart}}
	for rows.Next() {
		var d CostDay
		if err := rows.Scan(&d.Day, &d.USD, &d.Cards); err != nil {
			return CostSummary{}, fmt.Errorf("store: cost summary: %w", err)
		}
		byDay[d.Day] = d
		if d.Day >= monthStart {
			out.Month.USD += d.USD
			out.Month.Cards += d.Cards
		}
	}
	if err := rows.Err(); err != nil {
		return CostSummary{}, fmt.Errorf("store: cost summary: %w", err)
	}

	out.Today = CostDay{Day: today}
	if d, ok := byDay[today]; ok {
		out.Today = d
	}
	out.Days = make([]CostDay, 0, days)
	for i := range days {
		day := todayT.AddDate(0, 0, i-(days-1)).Format(time.DateOnly)
		d, ok := byDay[day]
		if !ok {
			d = CostDay{Day: day}
		}
		out.Days = append(out.Days, d)
	}
	return out, nil
}
