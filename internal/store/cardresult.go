package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// ApplyCardResult writes a valid result in one transaction: it replaces the
// cards of the batch, inserts the llm_calls rows and sets the segment status
// (carded, or skipped as "llm:<reason>"). It returns the IDs of the new cards.
// It also upserts the entities of the cards, links the cards to them and builds
// the automatic links to related cards.
//
// @created-by T007
// @modified-by T021, T040, T028, T038, T003
// @spec FR-006, FR-010, FR-021, FR-022
//
// For an item of kind file, the tags of its frontmatter are added to the keywords of each card.
//
// When a segment of the batch no longer exists (a doc update removed it), the result is
// dropped: no card is stored, and the call returns no ids and a nil error.
func (s *Store) ApplyCardResult(ctx context.Context, r CardResult) ([]int64, error) {
	if s.mode == ReadOnly {
		return nil, ErrReadOnly
	}
	if len(r.Batch.Segments) == 0 {
		return nil, fmt.Errorf("%w: batch %d has no segments", ErrInvalidCard, r.Batch.ID)
	}
	if len(r.Cards) == 0 && r.SkipReason == "" {
		return nil, fmt.Errorf("%w: batch %d has no cards and no skip reason", ErrInvalidCard, r.Batch.ID)
	}
	tx, done, err := s.beginTimed(ctx, opApplyCardResult)
	if err != nil {
		return nil, fmt.Errorf("store: begin card result: %w", err)
	}
	defer done()

	var itemProject sql.NullInt64
	var namespace, kind, meta string
	err = tx.QueryRowContext(ctx,
		`SELECT i.project_id, src.namespace, i.kind, COALESCE(i.meta_json, '') FROM items i
		 JOIN sources src ON src.id = i.source_id WHERE i.id = ?`,
		r.Batch.ItemID).Scan(&itemProject, &namespace, &kind, &meta)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("%w: item %d", ErrNotFound, r.Batch.ItemID)
	}
	if err != nil {
		return nil, fmt.Errorf("store: item %d for card result: %w", r.Batch.ItemID, err)
	}

	// A doc update can remove a segment of the batch while the LLM works. The result is then
	// stale: drop it without an error, so the carder loop keeps running.
	whole, err := batchSegmentsExistTx(ctx, tx, r.Batch.ItemID, r.Batch.Segments)
	if err != nil {
		return nil, err
	}
	if !whole {
		// Give the surviving segments back to the queue: a fresh pending segment has no batch.
		if _, err := tx.ExecContext(ctx,
			`UPDATE segments SET status = 'pending', batch_id = NULL
			 WHERE batch_id = ? AND status = 'processing'`, r.Batch.ID); err != nil {
			return nil, fmt.Errorf("store: release segments of dropped batch %d: %w", r.Batch.ID, err)
		}
		if err := tx.Commit(); err != nil {
			return nil, fmt.Errorf("store: commit dropped card result: %w", err)
		}
		return nil, nil
	}

	if kind == itemKindFile {
		r.Cards = withFileTags(r.Cards, frontmatterTags(frontmatterOf(meta)))
	}
	ids, err := s.storeCardsTx(ctx, tx, r, itemProject, namespace)
	if err != nil {
		return nil, err
	}
	if err := linkGraphTx(ctx, tx, r.Cards, ids); err != nil {
		return nil, err
	}
	for _, c := range r.Calls {
		if err := insertLLMCallTx(ctx, tx, c); err != nil {
			return nil, err
		}
	}
	if err := finishSegmentsTx(ctx, tx, r); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("store: commit card result: %w", err)
	}
	return ids, nil
}

// itemKindFile is the kind of an item that comes from a markdown file.
//
// @created-by T038
const itemKindFile = "file"

// frontmatterOf returns the "frontmatter" object of an item meta_json. It returns nil when
// the JSON is empty or invalid, or holds no object under that key.
//
// @created-by T038
// @spec FR-022
func frontmatterOf(metaJSON string) map[string]any {
	if metaJSON == "" {
		return nil
	}
	var meta struct {
		Frontmatter map[string]any `json:"frontmatter"`
	}
	if err := json.Unmarshal([]byte(metaJSON), &meta); err != nil {
		return nil
	}
	return meta.Frontmatter
}

// frontmatterTags reads the "tags" key of a frontmatter map. A list gives its string items; a
// string is split at commas. Every tag is trimmed and an empty tag is dropped.
//
// @created-by T038
// @spec FR-022
func frontmatterTags(fm map[string]any) []string {
	var raw []string
	switch v := fm["tags"].(type) {
	case string:
		raw = strings.Split(v, ",")
	case []any:
		for _, x := range v {
			if s, ok := x.(string); ok {
				raw = append(raw, s)
			}
		}
	}
	tags := make([]string, 0, len(raw))
	for _, t := range raw {
		if t = strings.TrimSpace(t); t != "" {
			tags = append(tags, t)
		}
	}
	return tags
}

// withFileTags adds the tags to the keywords of every card, once each. The compare ignores
// case, also against the keywords that the card already has. The keywords keep the
// "a, b" format. It returns a copy: the input cards are not changed.
//
// @created-by T038
// @spec FR-022
func withFileTags(cards []CardInput, tags []string) []CardInput {
	if len(tags) == 0 {
		return cards
	}
	out := make([]CardInput, len(cards))
	for i, in := range cards {
		var words []string
		seen := map[string]bool{}
		add := func(w string) {
			if w = strings.TrimSpace(w); w != "" && !seen[strings.ToLower(w)] {
				seen[strings.ToLower(w)] = true
				words = append(words, w)
			}
		}
		for _, w := range strings.Split(in.Card.Keywords, ",") {
			add(w)
		}
		for _, t := range tags {
			add(t)
		}
		in.Card.Keywords = strings.Join(words, ", ")
		out[i] = in
	}
	return out
}

// batchSegmentsExistTx reports whether every segment of the batch is still stored. A segment is
// the same one when id and item_id match and, if the batch segment carries a content_hash, the
// hash matches too. The hash check is needed because SQLite can reuse the id of a deleted
// segment for a new one. It does not require batch_id: a batch built from stored segments by hand
// is valid. A hand-built segment without a hash cannot be told from a reused id.
//
// @created-by T028
// @spec FR-006
func batchSegmentsExistTx(ctx context.Context, tx *sql.Tx, itemID int64, segs []Segment) (bool, error) {
	for _, g := range segs {
		var n int
		if err := tx.QueryRowContext(ctx,
			`SELECT COUNT(*) FROM segments WHERE id = ? AND item_id = ? AND (? = '' OR content_hash = ?)`,
			g.ID, itemID, g.ContentHash, g.ContentHash).Scan(&n); err != nil {
			return false, fmt.Errorf("store: check segment %d: %w", g.ID, err)
		}
		if n == 0 {
			return false, nil
		}
	}
	return true, nil
}

// storeCardsTx inserts the new cards with the next seq values of the item, then deletes the
// earlier cards of the batch and of its segments. The new cards take over the uid and origin
// of the deleted cards by seq order, so a card keeps its identity when it is made again.
//
// @created-by T021
// @modified-by T011, T049
// @spec FR-003, FR-010, FR-027
func (s *Store) storeCardsTx(ctx context.Context, tx *sql.Tx, r CardResult, itemProject sql.NullInt64, namespace string) ([]int64, error) {
	old, err := batchIdentitiesTx(ctx, tx, r.Batch)
	if err != nil {
		return nil, err
	}
	// The new cards take over the identity of the old ones, and the pair (origin, uid) is
	// unique. Free the pair on the old cards first: they stay in the table and in the FTS index
	// until the new cards exist, and a new card never reuses the id of an old card.
	args, err := oldCardsArgs(r.Batch)
	if err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE cards SET uid = NULL, origin = NULL WHERE `+oldCardsWhere, args...); err != nil {
		return nil, fmt.Errorf("store: free identities of batch %d: %w", r.Batch.ID, err)
	}
	var maxSeq int
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(seq), 0) FROM cards WHERE item_id = ?`,
		r.Batch.ItemID).Scan(&maxSeq); err != nil {
		return nil, fmt.Errorf("store: max card seq of item %d: %w", r.Batch.ItemID, err)
	}
	var occurredAt time.Time
	for _, g := range r.Batch.Segments {
		if g.EndedAt.After(occurredAt) {
			occurredAt = g.EndedAt
		}
	}
	var projects []projectNames
	if !itemProject.Valid {
		var err error
		if projects, err = projectNamesTx(ctx, tx); err != nil {
			return nil, err
		}
	}

	var ids []int64
	for i, in := range r.Cards {
		c := in.Card
		c.ItemID, c.Seq, c.Namespace, c.OccurredAt = r.Batch.ItemID, maxSeq+1+i, namespace, occurredAt
		c.SegmentID, c.BatchID = &r.Batch.ID, &r.Batch.ID
		c.Pinned = false
		c.UID, c.Origin = "", ""
		if i < len(old) {
			c.UID, c.Origin = old[i].uid, old[i].origin
		}
		if itemProject.Valid {
			c.ProjectID = &itemProject.Int64
		} else {
			c.ProjectID = matchProject(projects, in.ProjectHint)
		}
		if err := validateCard(&c); err != nil {
			return nil, err
		}
		id, err := s.insertCardTx(ctx, tx, c)
		if err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	if err := deleteOldCardsTx(ctx, tx, r.Batch, ids); err != nil {
		return nil, err
	}
	return ids, nil
}

// deleteOldCardsTx deletes the older cards that the saved batch replaces, except the new cards
// with the given ids. The new cards are stored first, so a new card never reuses the id of an
// old card that is still in the table. The delete cascades to the FTS rows, entity links and
// card links the same way as before.
//
// @created-by T049
// @spec FR-027
func deleteOldCardsTx(ctx context.Context, tx *sql.Tx, b Batch, keep []int64) error {
	args, err := oldCardsArgs(b)
	if err != nil {
		return err
	}
	if keep == nil {
		keep = []int64{}
	}
	kj, err := json.Marshal(keep)
	if err != nil {
		return fmt.Errorf("store: encode kept card ids: %w", err)
	}
	args = append(args, string(kj))
	if _, err := tx.ExecContext(ctx,
		`DELETE FROM cards WHERE `+oldCardsWhere+` AND id NOT IN (SELECT value FROM json_each(?))`, args...); err != nil {
		return fmt.Errorf("store: replace cards of batch %d: %w", b.ID, err)
	}
	return nil
}

// oldCardsWhere is the WHERE clause that selects the cards a saved batch replaces: the cards of
// the batch itself, and the cards of the same item that were made from any segment of the
// batch. A re-queued segment gets a new batch, so the second rule is the one that finds the
// older cards. The arguments come from oldCardsArgs. The statements that use it stay
// compile-time constants.
//
// @created-by T049
// @spec FR-027
const oldCardsWhere = `(batch_id = ? OR (item_id = ? AND (segment_id IN (SELECT value FROM json_each(?))` +
	` OR batch_id IN (SELECT value FROM json_each(?)))))`

// oldCardsArgs returns the arguments of oldCardsWhere: the batch id, the item id and the segment
// ids of the batch as a JSON array, twice.
//
// @created-by T049
// @spec FR-027
func oldCardsArgs(b Batch) ([]any, error) {
	ids := make([]int64, 0, len(b.Segments))
	for _, g := range b.Segments {
		ids = append(ids, g.ID)
	}
	j, err := json.Marshal(ids)
	if err != nil {
		return nil, fmt.Errorf("store: encode segment ids of batch %d: %w", b.ID, err)
	}
	return []any{b.ID, b.ItemID, string(j), string(j)}, nil
}

// keptIdentity is the uid and origin of a card.
//
// @created-by T011
type keptIdentity struct{ uid, origin string }

// batchIdentitiesTx reads the uid and origin of the cards of a batch in seq order.
// A card without a uid or an origin is skipped, so it gets a new identity later.
//
// @created-by T011
// @spec FR-003
func batchIdentitiesTx(ctx context.Context, tx *sql.Tx, b Batch) ([]keptIdentity, error) {
	batchID := b.ID
	args, err := oldCardsArgs(b)
	if err != nil {
		return nil, err
	}
	rows, err := tx.QueryContext(ctx,
		`SELECT COALESCE(uid, ''), COALESCE(origin, '') FROM cards WHERE `+oldCardsWhere+` ORDER BY seq`, args...)
	if err != nil {
		return nil, fmt.Errorf("store: read identities of batch %d: %w", batchID, err)
	}
	defer func() { _ = rows.Close() }()
	var out []keptIdentity
	for rows.Next() {
		var x keptIdentity
		if err := rows.Scan(&x.uid, &x.origin); err != nil {
			return nil, fmt.Errorf("store: scan card identity: %w", err)
		}
		out = append(out, x)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: read identities of batch %d: %w", batchID, err)
	}
	return out, nil
}

// autoLinkDays is the time window of the weaker auto-link rule: the same project
// and one shared entity.
//
// @created-by T040
const autoLinkDays = 7

// autoLinkMaxLinks is the most cards that one new card links to (60 rows, both
// directions). Without it a card that shares 2 entities with thousands of cards
// links to all of them and the link table grows roughly quadratically.
//
// @created-by T002 (261216-limit-auto-links)
const autoLinkMaxLinks = 30

// autoLinkSQL finds the cards that relate to a new card (?1 = card ID, ?2 =
// window in days, ?3 = the most candidates to return). The project and the time
// of the new card come from its row. A card qualifies with at least 2 shared
// entities, or with 1 shared entity when it has the same project and occurred
// within the window. The shared count is the weight. The strongest candidates
// stay: more shared entities first, then the nearest in time, then the newest
// card ID.
//
// @created-by T040
// @modified-by T002 (261216-limit-auto-links)
// @spec FR-022
const autoLinkSQL = `
SELECT o.card_id, COUNT(*) AS shared
FROM card_entities mine
JOIN card_entities o ON o.entity_id = mine.entity_id AND o.card_id <> mine.card_id
JOIN cards oc ON oc.id = o.card_id
JOIN cards nc ON nc.id = mine.card_id
WHERE mine.card_id = ?1
GROUP BY o.card_id
HAVING COUNT(*) >= 2
   OR (nc.project_id IS NOT NULL AND oc.project_id = nc.project_id
       AND ABS(julianday(oc.occurred_at) - julianday(nc.occurred_at)) <= ?2)
ORDER BY shared DESC,
         ABS(julianday(oc.occurred_at) - julianday(nc.occurred_at)) ASC,
         o.card_id DESC
LIMIT ?3`

// linkGraphTx upserts the entities of the new cards, links the cards to them and
// writes the automatic related links in both directions. An entity whose name
// is empty after normalization is skipped: the validator accepts a
// white-space-only name, and one such name must not fail the whole paid batch.
//
// @created-by T040
// @spec FR-021, FR-022
func linkGraphTx(ctx context.Context, tx *sql.Tx, inputs []CardInput, ids []int64) error {
	for i, in := range inputs {
		id := ids[i]
		linked := 0
		for _, e := range in.Entities {
			if normalizeEntityName(e.Name) == "" {
				continue
			}
			linked++
			eid, err := upsertEntity(ctx, tx, Entity{Kind: e.Kind, Name: e.Name})
			if err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx,
				`INSERT OR IGNORE INTO card_entities(card_id, entity_id) VALUES (?, ?)`, id, eid); err != nil {
				return fmt.Errorf("store: link card %d to entity %d: %w", id, eid, err)
			}
			if err := demoteEntityForCard(ctx, tx, id, eid); err != nil {
				return err
			}
		}
		if linked == 0 {
			continue
		}
		if err := autoLinkCardTx(ctx, tx, id); err != nil {
			return err
		}
	}
	return nil
}

// linkCandidate is a card that relates to a new card, with the shared entity count.
//
// @created-by T040
type linkCandidate struct {
	id     int64
	shared int
}

// linkCandidatesTx runs the one link-candidate query for a card. It returns at
// most autoLinkMaxLinks candidates, the strongest first.
//
// @created-by T040
// @modified-by T002 (261216-limit-auto-links)
// @spec FR-022
func linkCandidatesTx(ctx context.Context, tx *sql.Tx, id int64) ([]linkCandidate, error) {
	rows, err := tx.QueryContext(ctx, autoLinkSQL, id, autoLinkDays, autoLinkMaxLinks)
	if err != nil {
		return nil, fmt.Errorf("store: link candidates of card %d: %w", id, err)
	}
	defer func() { _ = rows.Close() }()
	var out []linkCandidate
	for rows.Next() {
		var x linkCandidate
		if err := rows.Scan(&x.id, &x.shared); err != nil {
			return nil, fmt.Errorf("store: scan link candidate: %w", err)
		}
		out = append(out, x)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: read link candidates of card %d: %w", id, err)
	}
	return out, nil
}

// autoLinkCardTx runs the one link-candidate query for a card and upserts the
// related/auto links in both directions, for at most autoLinkMaxLinks cards.
//
// @created-by T040
// @modified-by T002 (261216-limit-auto-links)
// @spec FR-022
func autoLinkCardTx(ctx context.Context, tx *sql.Tx, id int64) error {
	cands, err := linkCandidatesTx(ctx, tx, id)
	if err != nil {
		return err
	}
	for _, x := range cands {
		for _, pair := range [2][2]int64{{id, x.id}, {x.id, id}} {
			if _, err := tx.ExecContext(ctx,
				`INSERT INTO card_links(src_card_id, dst_card_id, relation, weight, origin)
				 VALUES (?, ?, 'related', ?, 'auto')
				 ON CONFLICT(src_card_id, dst_card_id, relation) DO UPDATE SET
					weight = excluded.weight, origin = excluded.origin`,
				pair[0], pair[1], float64(x.shared)); err != nil {
				return fmt.Errorf("store: upsert auto link %d->%d: %w", pair[0], pair[1], err)
			}
			if err := refreshLinkScope(ctx, tx, pair[0], pair[1]); err != nil {
				return err
			}
		}
	}
	return nil
}

// insertCardTx inserts a validated card inside a transaction. It mirrors
// CreateCard, which runs on the pool and cannot join a transaction.
//
// @created-by T021
// @modified-by T009
// @modified-by T020
// @spec FR-007
func (s *Store) insertCardTx(ctx context.Context, tx *sql.Tx, c Card) (int64, error) {
	if err := s.assignIdentity(&c); err != nil {
		return 0, err
	}
	res, err := tx.ExecContext(ctx, insertCardSQL, insertCardArgs(c)...)
	if err != nil {
		return 0, fmt.Errorf("store: insert card: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, fmt.Errorf("store: insert card id: %w", err)
	}
	// A new card takes the current scope of its item (FR-016).
	if _, err := tx.ExecContext(ctx,
		`UPDATE cards SET scope = (SELECT i.scope FROM items i WHERE i.id = cards.item_id)
		 WHERE id = ?`, id); err != nil {
		return 0, fmt.Errorf("store: set scope of card %d: %w", id, err)
	}
	return id, nil
}

// projectNames is a project with its lower-case slug and aliases.
//
// @created-by T021
type projectNames struct {
	id    int64
	names []string
}

// projectNamesTx loads every project with its lower-case slug and aliases.
//
// @created-by T021
// @spec FR-010
func projectNamesTx(ctx context.Context, tx *sql.Tx) ([]projectNames, error) {
	rows, err := tx.QueryContext(ctx, `SELECT id, slug, COALESCE(aliases, '') FROM projects ORDER BY id`)
	if err != nil {
		return nil, fmt.Errorf("store: list projects: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []projectNames
	for rows.Next() {
		var (
			p             projectNames
			slug, aliases string
		)
		if err := rows.Scan(&p.id, &slug, &aliases); err != nil {
			return nil, fmt.Errorf("store: scan project: %w", err)
		}
		p.names = append(p.names, strings.ToLower(strings.TrimSpace(slug)))
		for _, a := range strings.Split(aliases, ",") {
			if a = strings.ToLower(strings.TrimSpace(a)); a != "" {
				p.names = append(p.names, a)
			}
		}
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: read projects: %w", err)
	}
	return out, nil
}

// matchProject returns the project whose slug or alias equals the hint,
// ignoring case, or nil.
//
// @created-by T021
// @spec FR-010
func matchProject(projects []projectNames, hint string) *int64 {
	h := strings.ToLower(strings.TrimSpace(hint))
	if h == "" {
		return nil
	}
	for _, p := range projects {
		for _, n := range p.names {
			if n == h {
				id := p.id
				return &id
			}
		}
	}
	return nil
}

// insertLLMCallTx inserts one llm_calls row.
//
// @created-by T021
// @spec FR-018
func insertLLMCallTx(ctx context.Context, tx *sql.Tx, c LLMCall) error {
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO llm_calls(batch_id, item_id, part, attempt, provider, model, prompt_version,
			outcome, cards, tokens_in, tokens_out, cost_usd, cost_reported, error,
			started_at, ended_at, budget_day, profile_id, profile_version)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, NULLIF(?, ''), ?, ?, ?, ?, ?)`,
		c.BatchID, nullInt64(c.ItemID), c.Part, c.Attempt, c.Provider, c.Model, c.PromptVersion,
		c.Outcome, c.Cards, c.TokensIn, c.TokensOut, c.CostUSD, boolToInt(c.CostReported), c.Error,
		formatTime(c.StartedAt), formatTime(c.EndedAt), c.BudgetDay,
		profileIDOrDefault(c.ProfileID), profileVersionOrDefault(c.ProfileVersion)); err != nil {
		return fmt.Errorf("store: insert llm call of batch %d: %w", c.BatchID, err)
	}
	return nil
}

// finishSegmentsTx sets the segments of the batch to carded, or to skipped with
// the reason "llm:<reason>", and clears the retry fields.
//
// @created-by T021
// @spec FR-010
func finishSegmentsTx(ctx context.Context, tx *sql.Tx, r CardResult) error {
	status, reason := "carded", ""
	if len(r.Cards) == 0 {
		status, reason = "skipped", "llm:"+r.SkipReason
	}
	for _, g := range r.Batch.Segments {
		if _, err := tx.ExecContext(ctx,
			`UPDATE segments SET status = ?, skip_reason = NULLIF(?, ''),
				next_attempt_at = NULL, last_error = NULL WHERE id = ?`,
			status, reason, g.ID); err != nil {
			return fmt.Errorf("store: finish segment %d: %w", g.ID, err)
		}
	}
	return nil
}
