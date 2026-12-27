package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"
)

// ProfileRow is one row of prompt_profiles.
//
// @created-by T023
// @spec FR-017
type ProfileRow struct {
	ID          string
	Version     int
	ContentHash string
	Layer       string // builtin | pack:<id> | bundle
	State       string // active | disabled
	// Drift is 1 when the content changed without a higher profile_version. The drift check of
	// the caller computes it and ApplyProfiles writes it.
	//
	// @modified-by T050
	Drift int
}

// ProfileProblem is one profile problem, stored in profile_state.problems_json.
//
// @created-by T023
// @spec FR-017
type ProfileProblem struct {
	File    string `json:"file"`
	Line    int    `json:"line"`
	Column  int    `json:"column"`
	Message string `json:"message"`
}

// ProfilesInput is the full input of one profile registration: the loaded catalog and its problems.
//
// @created-by T023
// @spec FR-017
type ProfilesInput struct {
	BundleState string // none | ok | invalid
	Problems    []ProfileProblem
	Rows        []ProfileRow
	// Packs is the ids of the loaded packs, in load order.
	//
	// @created-by T039
	Packs []string
	// CustomTypes is the number of declared card types that are not built in.
	//
	// @created-by T039
	CustomTypes int
}

// ProfileStatus is the content of the single profile_state row, as shown by status.
//
// @created-by T023
// @spec FR-017
type ProfileStatus struct {
	BundleState   string // none | ok | invalid
	Problems      []ProfileProblem
	CheckedAt     *time.Time // nil before the first registration
	RequeuedTotal int
	// Packs is the ids of the packs of the last load.
	//
	// @created-by T039
	Packs []string
	// CustomTypes is the number of custom card types of the last load.
	//
	// @created-by T039
	CustomTypes int
}

// ApplyProfiles registers the loaded profiles and writes the state row in one writer
// transaction. A row of a known profile is updated, drift included; while the version and the
// hash are unchanged, its updated_at stays. A profile that is not in the input is removed.
// requeued_total is never written here.
//
// @created-by T023
// @modified-by T050
// @spec FR-017
// @spec FR-026
func (s *Store) ApplyProfiles(ctx context.Context, in ProfilesInput) error {
	if s.mode == ReadOnly {
		return ErrReadOnly
	}
	at := s.scopeStamp()
	problems := in.Problems
	if problems == nil {
		problems = []ProfileProblem{}
	}
	pj, err := json.Marshal(problems)
	if err != nil {
		return fmt.Errorf("store: encode profile problems: %w", err)
	}
	packs := in.Packs
	if packs == nil {
		packs = []string{}
	}
	pkj, err := json.Marshal(packs)
	if err != nil {
		return fmt.Errorf("store: encode profile packs: %w", err)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: begin profiles: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	keep := make([]string, 0, len(in.Rows))
	for _, r := range in.Rows {
		keep = append(keep, r.ID)
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO prompt_profiles(id, version, content_hash, layer, state, drift, updated_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?)
			 ON CONFLICT(id) DO UPDATE SET
			   updated_at = CASE WHEN prompt_profiles.version <> excluded.version
			                     OR prompt_profiles.content_hash <> excluded.content_hash
			                    THEN excluded.updated_at ELSE prompt_profiles.updated_at END,
			   version = excluded.version, content_hash = excluded.content_hash,
			   layer = excluded.layer, state = excluded.state, drift = excluded.drift`,
			r.ID, r.Version, r.ContentHash, r.Layer, r.State, r.Drift, at); err != nil {
			return fmt.Errorf("store: write profile %q: %w", r.ID, err)
		}
	}
	kj, err := json.Marshal(keep)
	if err != nil {
		return fmt.Errorf("store: encode profile ids: %w", err)
	}
	// The kept ids go in as one JSON array, so the statement text is fixed.
	if _, err := tx.ExecContext(ctx,
		`DELETE FROM prompt_profiles WHERE id NOT IN (SELECT value FROM json_each(?))`,
		string(kj)); err != nil {
		return fmt.Errorf("store: remove old profiles: %w", err)
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE profile_state SET bundle_state = ?, problems_json = ?, checked_at = ?,
		   packs_json = ?, custom_types = ? WHERE id = 1`,
		in.BundleState, string(pj), at, string(pkj), in.CustomTypes); err != nil {
		return fmt.Errorf("store: write profile state: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: commit profiles: %w", err)
	}
	return nil
}

// ListProfiles returns the registered profiles ordered by id.
//
// @created-by T023
// @spec FR-017
func (s *Store) ListProfiles(ctx context.Context) ([]ProfileRow, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, version, content_hash, layer, state, drift FROM prompt_profiles ORDER BY id`)
	if err != nil {
		return nil, fmt.Errorf("store: list profiles: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []ProfileRow
	for rows.Next() {
		var r ProfileRow
		if err := rows.Scan(&r.ID, &r.Version, &r.ContentHash, &r.Layer, &r.State, &r.Drift); err != nil {
			return nil, fmt.Errorf("store: scan profile: %w", err)
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list profiles: %w", err)
	}
	return out, nil
}

// ProfileState reads the single profile_state row for the status command.
//
// @created-by T023
// @spec FR-017
func (s *Store) ProfileState(ctx context.Context) (ProfileStatus, error) {
	var st ProfileStatus
	var problems, packs string
	var checked sql.NullString
	err := s.db.QueryRowContext(ctx,
		`SELECT bundle_state, problems_json, checked_at, requeued_total, packs_json, custom_types
		 FROM profile_state WHERE id = 1`).
		Scan(&st.BundleState, &problems, &checked, &st.RequeuedTotal, &packs, &st.CustomTypes)
	if err != nil {
		return ProfileStatus{}, fmt.Errorf("store: read profile state: %w", err)
	}
	if err := json.Unmarshal([]byte(packs), &st.Packs); err != nil {
		return ProfileStatus{}, fmt.Errorf("store: decode profile packs: %w", err)
	}
	if err := json.Unmarshal([]byte(problems), &st.Problems); err != nil {
		return ProfileStatus{}, fmt.Errorf("store: decode profile problems: %w", err)
	}
	if st.CheckedAt, err = parseScopeTime(checked); err != nil {
		return ProfileStatus{}, err
	}
	return st, nil
}

// ProfileSegment is one carded markdown segment with the profile of its cards. The drift pass
// reads it to find the segments that a profile change or a rule change affects.
//
// @created-by T044
// @spec FR-027
type ProfileSegment struct {
	SegmentID int64
	// ItemPath is the path of the markdown file (items.url), relative to the source folder.
	ItemPath string
	// ProfileID and ProfileVersion are the profile of the segment's card. When a segment has
	// several cards, the card with the lowest id decides (one row per segment).
	ProfileID      string
	ProfileVersion int
}

// ProfileCardSegments lists the carded segments of markdown sources with the profile id and
// version of their cards, ordered by segment id. One row per segment. A card stores only the
// first segment of its batch (cards.segment_id = cards.batch_id), so the other segments of the
// batch find their cards through the batch id: segments.batch_id is kept after a save. Every
// segment of a batch gets the profile of the batch, so the drift pass re-queues the whole batch.
//
// @created-by T044
// @modified-by REVIEW-FIX-7
// @spec FR-027
func (s *Store) ProfileCardSegments(ctx context.Context) ([]ProfileSegment, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT g.id, COALESCE(i.url, ''), c.profile_id, c.profile_version
		 FROM segments g
		 JOIN items i ON i.id = g.item_id
		 JOIN sources src ON src.id = i.source_id
		 JOIN cards c ON c.id = (SELECT MIN(c2.id) FROM cards c2
			   WHERE c2.item_id = g.item_id
			     AND (c2.segment_id = g.id OR (c2.batch_id IS NOT NULL AND c2.batch_id = g.batch_id)))
		 WHERE g.status = 'carded' AND src.kind = 'markdown'
		 ORDER BY g.id`)
	if err != nil {
		return nil, fmt.Errorf("store: list profile segments: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []ProfileSegment
	for rows.Next() {
		var p ProfileSegment
		if err := rows.Scan(&p.SegmentID, &p.ItemPath, &p.ProfileID, &p.ProfileVersion); err != nil {
			return nil, fmt.Errorf("store: scan profile segment: %w", err)
		}
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list profile segments: %w", err)
	}
	return out, nil
}

// RequeueSegments moves the given segments from carded to pending and keeps their cards (the
// new result replaces them on save). A segment in any other state does not change. It adds the
// number of re-queued segments to profile_state.requeued_total and returns that number.
//
// @created-by T044
// @spec FR-027
func (s *Store) RequeueSegments(ctx context.Context, ids []int64) (int, error) {
	if s.mode == ReadOnly {
		return 0, ErrReadOnly
	}
	if len(ids) == 0 {
		return 0, nil
	}
	// The ids go in as one JSON array, so the statement text is fixed.
	ij, err := json.Marshal(ids)
	if err != nil {
		return 0, fmt.Errorf("store: encode segment ids: %w", err)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("store: begin requeue: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	res, err := tx.ExecContext(ctx,
		`UPDATE segments SET status = 'pending', attempts = 0, next_attempt_at = NULL,
		   last_error = NULL, batch_id = NULL
		 WHERE status = 'carded' AND id IN (SELECT value FROM json_each(?))`, string(ij))
	if err != nil {
		return 0, fmt.Errorf("store: requeue segments: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("store: count requeued segments: %w", err)
	}
	if n > 0 {
		if _, err := tx.ExecContext(ctx,
			`UPDATE profile_state SET requeued_total = requeued_total + ? WHERE id = 1`, n); err != nil {
			return 0, fmt.Errorf("store: write requeued total: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("store: commit requeue: %w", err)
	}
	return int(n), nil
}
