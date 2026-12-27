package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"sort"
	"strings"
	"time"
)

// ScopeRepo is one row of scope_repos.
//
// @created-by T013
// @spec FR-016
type ScopeRepo struct {
	ID       int64
	RootPath string
	Origin   string // "" when the repository has no origin remote
	Scope    string // personal | team
	Reason   string
}

// ScopeProblem is one allowlist problem, stored in scope_state.problems_json.
//
// @created-by T013
type ScopeProblem struct {
	File    string `json:"file"`
	Line    int    `json:"line"`
	Column  int    `json:"column"`
	Message string `json:"message"`
}

// ScopeTarget is the computed scope of one repository.
//
// @created-by T013
type ScopeTarget struct {
	ID     int64
	Origin string // origin read now; "" = none
	Scope  string // personal | team
	Reason string
}

// ScopeInput is the full input of one scope recompute.
//
// @created-by T013
type ScopeInput struct {
	BundleState string // none | ok | invalid
	BundlePath  string
	// BundleID is the id of bundle.yaml. ApplyScope stores it only when BundleState is ok.
	BundleID string
	Message  string
	Problems []ScopeProblem
	Repos    []ScopeTarget
	// Folders are the computed scopes of the markdown source folders. ScopeTarget.ID is the
	// scope_folders id and ScopeTarget.Origin is not used.
	//
	// @created-by T039
	Folders []ScopeTarget
}

// ScopeFolder is one row of scope_folders: the root folder of one markdown source.
//
// @created-by T039
// @spec FR-026
type ScopeFolder struct {
	ID       int64
	SourceID int64
	RootPath string
	Scope    string // personal | team
	Reason   string
}

// ScopeResult counts the rows that one recompute changed.
//
// @created-by T013
type ScopeResult struct {
	Repos    int
	Items    int
	Cards    int
	Entities int
	Links    int
}

// ScopeHook runs inside the open scope transaction, after the repository and folder scopes are
// written and after the core item, segment, card, entity and link steps, so it sees the new card
// scope. The core steps run again after the hook, so the items and cards whose module scope the
// hook changed follow in the same pass. itemIDs lists the items that the pass recomputes; it is
// empty when the pass recomputes all items. An error rolls the whole pass back.
//
// @created-by T028
// @spec FR-026b
type ScopeHook func(ctx context.Context, tx *sql.Tx, itemIDs []int64) error

// ScopeOption changes one ApplyScope call.
//
// @created-by T028
type ScopeOption func(*scopeOptions)

// scopeOptions are the settings of one ApplyScope call.
type scopeOptions struct {
	hook    ScopeHook
	modules []string
}

// WithScopeHook makes ApplyScope call hook inside its transaction, after the core item, segment
// and card steps (the hook sees the new card scope) and before the second run of those steps. A
// nil hook is ignored.
//
// @created-by T028
// @spec FR-026b
func WithScopeHook(hook ScopeHook) ScopeOption {
	return func(o *scopeOptions) { o.hook = hook }
}

// WithScopeModules gives ApplyScope the names of the modules that are in this build. Before the
// item steps read module_items, ApplyScope sets scope = 'personal' for the rows of every other
// module, so the items and cards of a module that this build lacks become personal (fail closed,
// FR-026b). The rows of a listed module are not changed by this step: its own hook decides. A nil
// or empty list, and a call with no option, make every module row personal.
//
// @created-by T068
// @spec FR-026b
func WithScopeModules(modules []string) ScopeOption {
	return func(o *scopeOptions) { o.modules = modules }
}

// demoteMissingModulesSQL sets the module rows of every module that is not in the build to
// personal. ?1 is a JSON array of the module names in the build. The query is constant (no string
// concatenation); the names are read with json_each.
const demoteMissingModulesSQL = `UPDATE module_items SET scope = 'personal'
	WHERE scope <> 'personal' AND module NOT IN (SELECT j.value FROM json_each(?1) j)`

// demoteMissingModulesTx runs demoteMissingModulesSQL inside the scope transaction.
//
// @created-by T068
// @spec FR-026b
func demoteMissingModulesTx(ctx context.Context, tx *sql.Tx, modules []string) error {
	if modules == nil {
		modules = []string{}
	}
	names, err := json.Marshal(modules)
	if err != nil {
		return fmt.Errorf("store: encode module names: %w", err)
	}
	if _, err := tx.ExecContext(ctx, demoteMissingModulesSQL, string(names)); err != nil {
		return fmt.Errorf("store: demote rows of missing modules: %w", err)
	}
	return nil
}

// DemoteMissingModules sets the module rows of every module that is not in names to personal and
// moves that scope to the items, segments, cards, entities and links in one writer transaction.
// The daemon calls it once at start, before the API and MCP serve requests, so the rows of a
// module that this build lacks are not readable as team until the first scope pass (fail closed,
// FR-026b). A nil or empty names list makes every module row personal.
//
// @created-by T068
// @spec FR-026b
func (s *Store) DemoteMissingModules(ctx context.Context, names []string) error {
	if s.mode == ReadOnly {
		return ErrReadOnly
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: begin module demotion: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := demoteMissingModulesTx(ctx, tx, names); err != nil {
		return err
	}
	var res ScopeResult
	if err := runAllScopeSteps(ctx, tx, &res); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: commit module demotion: %w", err)
	}
	return nil
}

// ScopeStatus is the content of the single scope_state row, as shown by status.
//
// @created-by T014
// @spec FR-021
type ScopeStatus struct {
	BundleState  string // none | ok | invalid
	BundlePath   string
	BundleID     string // "" unless the state is ok
	Message      string
	Problems     []ScopeProblem
	LastOKReadAt *time.Time // nil until the bundle was read with state ok
	CheckedAt    *time.Time // nil before the first recompute
}

// ScopeCardCounts is the number of cards per scope.
//
// @created-by T014
type ScopeCardCounts struct {
	Personal int
	Team     int
}

// UpsertScopeRepo returns the id of the repository with this root, creating it
// as personal when it is new. The root and the origin are stored as given; the
// caller redacts them.
//
// @created-by T014
// @spec FR-016
func (s *Store) UpsertScopeRepo(ctx context.Context, root, origin string) (int64, error) {
	if s.mode == ReadOnly {
		return 0, ErrReadOnly
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("store: begin scope repo: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	id, err := s.upsertScopeRepoTx(ctx, tx, root, origin)
	if err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("store: commit scope repo: %w", err)
	}
	return id, nil
}

// upsertScopeRepoTx is UpsertScopeRepo inside an open transaction. A new repository
// starts as personal (the column default); an existing one is not changed here,
// because only ApplyScope sets scope, origin and reason of a known repository.
//
// @created-by T020
// @spec FR-016
func (s *Store) upsertScopeRepoTx(ctx context.Context, tx *sql.Tx, root, origin string) (int64, error) {
	id, _, err := s.upsertScopeRepoNewTx(ctx, tx, root, origin)
	return id, err
}

// upsertScopeRepoNewTx is upsertScopeRepoTx that also reports whether it inserted a new row.
// A markdown write uses the flag as its "new repository fact" signal for the scope runner.
//
// @created-by T043
// @modified-by phase-6-review
// @spec FR-026
func (s *Store) upsertScopeRepoNewTx(ctx context.Context, tx *sql.Tx, root, origin string) (int64, bool, error) {
	at := s.scopeStamp()
	r, err := tx.ExecContext(ctx,
		`INSERT INTO scope_repos(root_path, origin, reason, first_seen_at, checked_at)
		 VALUES (?, NULLIF(?, ''), 'no bundle', ?, ?)
		 ON CONFLICT(root_path) DO NOTHING`, root, origin, at, at)
	if err != nil {
		return 0, false, fmt.Errorf("store: insert scope repo: %w", err)
	}
	n, err := r.RowsAffected()
	if err != nil {
		return 0, false, fmt.Errorf("store: insert scope repo: %w", err)
	}
	var id int64
	if err := tx.QueryRowContext(ctx, `SELECT id FROM scope_repos WHERE root_path = ?`, root).Scan(&id); err != nil {
		return 0, false, fmt.Errorf("store: read scope repo: %w", err)
	}
	return id, n > 0, nil
}

// applyRepoFactsTx stores the repository facts of a file update: items.repo_id,
// the item_repos rows and the sticky touched_outside flag. It never sets a scope: new
// repositories are personal until ApplyScope runs. It never replaces a stored repo_id: the
// first repository stays, and a later working-folder repository only joins item_repos, so a
// personal repository keeps the session personal (fail closed). It reports whether the pass
// added a new fact.
//
// @created-by T020
// @modified-by review-phase-3
// @spec FR-016
func (s *Store) applyRepoFactsTx(ctx context.Context, tx *sql.Tx, itemID int64, u FileUpdate) (bool, error) {
	added := false
	link := func(repoID int64) error {
		r, err := tx.ExecContext(ctx,
			`INSERT OR IGNORE INTO item_repos(item_id, repo_id) VALUES (?, ?)`, itemID, repoID)
		if err != nil {
			return fmt.Errorf("store: link item %d to repository %d: %w", itemID, repoID, err)
		}
		if n, _ := r.RowsAffected(); n > 0 {
			added = true
		}
		return nil
	}
	if u.RepoRoot != "" {
		repoID, err := s.upsertScopeRepoTx(ctx, tx, u.RepoRoot, u.Origin)
		if err != nil {
			return false, err
		}
		r, err := tx.ExecContext(ctx,
			`UPDATE items SET repo_id = ? WHERE id = ? AND repo_id IS NULL`, repoID, itemID)
		if err != nil {
			return false, fmt.Errorf("store: set repository of item %d: %w", itemID, err)
		}
		if n, _ := r.RowsAffected(); n > 0 {
			added = true
		}
		if err := link(repoID); err != nil {
			return false, err
		}
	}
	for _, t := range u.TouchedRoots {
		if t.Root == "" {
			continue
		}
		repoID, err := s.upsertScopeRepoTx(ctx, tx, t.Root, t.Origin)
		if err != nil {
			return false, err
		}
		if err := link(repoID); err != nil {
			return false, err
		}
	}
	if u.TouchedOutside {
		r, err := tx.ExecContext(ctx,
			`UPDATE items SET touched_outside = 1 WHERE id = ? AND touched_outside = 0`, itemID)
		if err != nil {
			return false, fmt.Errorf("store: set touched_outside of item %d: %w", itemID, err)
		}
		if n, _ := r.RowsAffected(); n > 0 {
			added = true
		}
	}
	return added, nil
}

// refreshLinkScope sets the scope of one link from its two cards: team only when
// both are team. It is the one insert-time link rule; every link insert path calls it
// after its INSERT, so a new link and an upserted one both get the right scope.
//
// @created-by T020
// @spec FR-016
func refreshLinkScope(ctx context.Context, ex execer, src, dst int64) error {
	if _, err := ex.ExecContext(ctx,
		`UPDATE card_links SET scope = `+linkScopeExpr+`
		 WHERE src_card_id = ? AND dst_card_id = ? AND scope <> `+linkScopeExpr, src, dst); err != nil {
		return fmt.Errorf("store: set scope of link %d->%d: %w", src, dst, err)
	}
	return nil
}

// demoteEntityForCard makes an entity personal when the card linked to it is
// personal. A team card never changes the entity.
//
// @created-by T020
// @spec FR-016
func demoteEntityForCard(ctx context.Context, ex execer, cardID, entityID int64) error {
	if _, err := ex.ExecContext(ctx,
		`UPDATE entities SET scope = 'personal'
		 WHERE id = ? AND scope <> 'personal'
		   AND (SELECT c.scope FROM cards c WHERE c.id = ?) = 'personal'`, entityID, cardID); err != nil {
		return fmt.Errorf("store: set scope of entity %d: %w", entityID, err)
	}
	return nil
}

// ListScopeRepos returns all known repositories ordered by id.
//
// @created-by T014
func (s *Store) ListScopeRepos(ctx context.Context) ([]ScopeRepo, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, root_path, COALESCE(origin, ''), scope, reason FROM scope_repos ORDER BY id`)
	if err != nil {
		return nil, fmt.Errorf("store: list scope repos: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []ScopeRepo
	for rows.Next() {
		var r ScopeRepo
		if err := rows.Scan(&r.ID, &r.RootPath, &r.Origin, &r.Scope, &r.Reason); err != nil {
			return nil, fmt.Errorf("store: scan scope repo: %w", err)
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list scope repos: %w", err)
	}
	return out, nil
}

// UpsertScopeFolder returns the id of the folder row of the markdown source, creating it as
// personal when it is new. The root is stored as given; the caller redacts it.
//
// An existing row keeps its scope and reason: only ApplyScope changes them. The root of an
// existing row is refreshed when it differs.
//
// @created-by T039
// @modified-by T042
// @spec FR-026
func (s *Store) UpsertScopeFolder(ctx context.Context, sourceID int64, root string) (int64, error) {
	if s.mode == ReadOnly {
		return 0, ErrReadOnly
	}
	at := s.scopeStamp()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("store: begin scope folder: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO scope_folders(source_id, root_path, reason, first_seen_at, checked_at)
		 VALUES (?, ?, 'no match', ?, ?)
		 ON CONFLICT(source_id) DO UPDATE SET root_path = excluded.root_path
		 WHERE scope_folders.root_path <> excluded.root_path`, sourceID, root, at, at); err != nil {
		return 0, fmt.Errorf("store: upsert scope folder of source %d: %w", sourceID, err)
	}
	var id int64
	if err := tx.QueryRowContext(ctx, `SELECT id FROM scope_folders WHERE source_id = ?`, sourceID).Scan(&id); err != nil {
		return 0, fmt.Errorf("store: read scope folder of source %d: %w", sourceID, err)
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("store: commit scope folder: %w", err)
	}
	return id, nil
}

// ListScopeFolders returns all folder rows ordered by id.
//
// @created-by T039
// @modified-by T042
// @spec FR-026
func (s *Store) ListScopeFolders(ctx context.Context) ([]ScopeFolder, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, source_id, root_path, scope, reason FROM scope_folders ORDER BY id`)
	if err != nil {
		return nil, fmt.Errorf("store: list scope folders: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []ScopeFolder
	for rows.Next() {
		var f ScopeFolder
		if err := rows.Scan(&f.ID, &f.SourceID, &f.RootPath, &f.Scope, &f.Reason); err != nil {
			return nil, fmt.Errorf("store: scan scope folder: %w", err)
		}
		out = append(out, f)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list scope folders: %w", err)
	}
	return out, nil
}

// setItemFolderTx sets items.folder_id from the scope folder of the source (NULL when the
// source has none). ApplyDocUpdate and MoveDoc share it.
//
// @created-by T042
// @spec FR-026
func setItemFolderTx(ctx context.Context, tx *sql.Tx, itemID, sourceID int64) error {
	if _, err := tx.ExecContext(ctx,
		`UPDATE items SET folder_id = (SELECT f.id FROM scope_folders f WHERE f.source_id = ?)
		 WHERE id = ? AND folder_id IS NOT (SELECT f.id FROM scope_folders f WHERE f.source_id = ?)`,
		sourceID, itemID, sourceID); err != nil {
		return fmt.Errorf("store: set folder of item %d: %w", itemID, err)
	}
	return nil
}

// scopeStamp is the current time as UTC RFC 3339.
func (s *Store) scopeStamp() string {
	return s.now().UTC().Format(time.RFC3339)
}

// Scope target expressions. Each one is a full CASE over one row, so the same text
// serves the SET and the WHERE of an UPDATE and unchanged rows are never written.
const (
	// itemScopeExpr: a Claude Code item is team when its repository is team, it touched
	// nothing outside, and no extra repository of the item is personal. A markdown item is
	// team when its folder or its repository is team.
	// A derived item of a module is team only when its module_items row says team (no row means
	// personal). All branches use primary key lookups.
	//
	// @modified-by T042
	// @modified-by T028
	itemScopeExpr = `CASE WHEN (SELECT k.kind FROM sources k WHERE k.id = items.source_id) = 'claude_code'
		AND (SELECT r.scope FROM scope_repos r WHERE r.id = items.repo_id) = 'team'
		AND items.touched_outside = 0
		AND NOT EXISTS (SELECT 1 FROM item_repos ir JOIN scope_repos r2 ON r2.id = ir.repo_id
			WHERE ir.item_id = items.id AND r2.scope <> 'team')
		THEN 'team'
		WHEN (SELECT k.kind FROM sources k WHERE k.id = items.source_id) = 'markdown'
		AND ((SELECT f.scope FROM scope_folders f WHERE f.id = items.folder_id) = 'team'
			OR (SELECT r.scope FROM scope_repos r WHERE r.id = items.repo_id) = 'team')
		THEN 'team'
		WHEN (SELECT mi.scope FROM module_items mi WHERE mi.item_id = items.id) = 'team'
		THEN 'team' ELSE 'personal' END`

	// entityScopeExpr: team only when the entity has cards and every card is team.
	entityScopeExpr = `CASE WHEN EXISTS (SELECT 1 FROM card_entities ce WHERE ce.entity_id = entities.id)
		AND NOT EXISTS (SELECT 1 FROM card_entities ce JOIN cards c ON c.id = ce.card_id
			WHERE ce.entity_id = entities.id AND c.scope <> 'team')
		THEN 'team' ELSE 'personal' END`

	// linkScopeExpr: team only when both cards are team.
	linkScopeExpr = `CASE WHEN (SELECT c.scope FROM cards c WHERE c.id = card_links.src_card_id) = 'team'
		AND (SELECT c.scope FROM cards c WHERE c.id = card_links.dst_card_id) = 'team'
		THEN 'team' ELSE 'personal' END`
)

// Scope propagation statements from items to segments and cards. ApplyScope runs them on all
// rows; refreshItemScopeTx adds an item filter.
const (
	segmentsScopeSQL = `UPDATE segments SET scope = (SELECT i.scope FROM items i WHERE i.id = segments.item_id)
				WHERE scope <> (SELECT i.scope FROM items i WHERE i.id = segments.item_id)`
	cardsScopeSQL = `UPDATE cards SET scope = (SELECT i.scope FROM items i WHERE i.id = cards.item_id)
				WHERE scope <> (SELECT i.scope FROM items i WHERE i.id = cards.item_id)`
	itemsScopeSQL = `UPDATE items SET scope = ` + itemScopeExpr + ` WHERE scope <> ` + itemScopeExpr
)

// scopeStep is one named scope statement with the number of times it takes the same id argument.
type scopeStep struct {
	name string
	sql  string
	args int
}

// runScopeStepsTx runs the steps with the same id for every argument, in order.
func runScopeStepsTx(ctx context.Context, tx *sql.Tx, steps []scopeStep, id int64, what string) error {
	for _, st := range steps {
		args := make([]any, st.args)
		for i := range args {
			args[i] = id
		}
		if _, err := tx.ExecContext(ctx, st.sql, args...); err != nil {
			return fmt.Errorf("store: refresh scope of %s of %s %d: %w", st.name, what, id, err)
		}
	}
	return nil
}

// refreshItemScopeTx computes the scope of one item with itemScopeExpr and copies it to the
// segments and cards of the item, with the same statements that ApplyScope uses. It writes no
// scope_changes row. Entities and links that touch a card of the item follow with the same
// expressions as ApplyScope.
//
// @created-by phase-6-review
// @spec FR-027
func refreshItemScopeTx(ctx context.Context, tx *sql.Tx, itemID int64) error {
	return refreshItemScope(ctx, tx, itemID, false, nil)
}

// refreshItemScope is refreshItemScopeTx with an option: forceTeam sets the item to team instead
// of computing its scope. The admitted write of a Claude Code session uses it. A non-nil hook
// runs inside tx with the id of the item, after the item, segment, card, entity and link steps,
// so it sees the new card scope. The steps run again after the hook, so the item follows a
// change that the hook made to its module row. A derived item that the hook writes sets its own
// item and card scope (UpsertDerivedCardTx); the next ApplyScope pass refreshes its entities and
// links.
//
// @created-by T029
// @modified-by T028
// @spec FR-019
// @spec FR-026b
func refreshItemScope(ctx context.Context, tx *sql.Tx, itemID int64, forceTeam bool, hook ScopeHook) error {
	if err := runItemScopeSteps(ctx, tx, itemID, forceTeam); err != nil {
		return err
	}
	if hook == nil {
		return nil
	}
	if err := hook(ctx, tx, []int64{itemID}); err != nil {
		return fmt.Errorf("store: scope hook of item %d: %w", itemID, err)
	}
	return runItemScopeSteps(ctx, tx, itemID, forceTeam)
}

// runItemScopeSteps runs the item, segment, card, entity and link steps for one item.
func runItemScopeSteps(ctx context.Context, tx *sql.Tx, itemID int64, forceTeam bool) error {
	itemStep := itemsScopeSQL + ` AND id = ?`
	if forceTeam {
		itemStep = `UPDATE items SET scope = 'team' WHERE scope <> 'team' AND id = ?`
	}
	return runScopeStepsTx(ctx, tx, []scopeStep{
		{"item", itemStep, 1},
		{"segments", segmentsScopeSQL + ` AND item_id = ?`, 1},
		{"cards", cardsScopeSQL + ` AND item_id = ?`, 1},
		{"entities", `UPDATE entities SET scope = ` + entityScopeExpr + ` WHERE scope <> ` + entityScopeExpr +
			` AND id IN (SELECT ce.entity_id FROM card_entities ce JOIN cards c ON c.id = ce.card_id WHERE c.item_id = ?)`, 1},
		{"links", `UPDATE card_links SET scope = ` + linkScopeExpr + ` WHERE scope <> ` + linkScopeExpr +
			` AND (src_card_id IN (SELECT id FROM cards WHERE item_id = ?)
				OR dst_card_id IN (SELECT id FROM cards WHERE item_id = ?))`, 2},
	}, itemID, "item")
}

// runAllScopeSteps runs the item, segment, card, entity and link steps on all rows and adds the
// number of changed rows to res.
func runAllScopeSteps(ctx context.Context, tx *sql.Tx, res *ScopeResult) error {
	steps := []struct {
		dst  *int // nil: the count is not reported
		name string
		sql  string
	}{
		{&res.Items, "items", itemsScopeSQL},
		{nil, "segments", segmentsScopeSQL},
		{&res.Cards, "cards", cardsScopeSQL},
		{&res.Entities, "entities", `UPDATE entities SET scope = ` + entityScopeExpr + ` WHERE scope <> ` + entityScopeExpr},
		{&res.Links, "links", `UPDATE card_links SET scope = ` + linkScopeExpr + ` WHERE scope <> ` + linkScopeExpr},
	}
	for _, st := range steps {
		r, err := tx.ExecContext(ctx, st.sql)
		if err != nil {
			return fmt.Errorf("store: scope %s: %w", st.name, err)
		}
		if st.dst == nil {
			continue
		}
		n, err := r.RowsAffected()
		if err != nil {
			return fmt.Errorf("store: scope %s count: %w", st.name, err)
		}
		*st.dst += int(n)
	}
	return nil
}

// ApplyScope recomputes the scope of repositories, items, segments, cards,
// entities and links in one writer transaction and writes scope_state. Rows whose
// scope does not change are not written, so a second run with the same input is a
// no-op. The counts in the result cover only rows that changed. A hook from WithScopeHook runs
// after the repository and folder scopes and after the item, segment, card, entity and link
// steps, so it sees the new card scope. The steps then run again, so the rows that the hook
// changed follow in the same pass. The second run writes only rows that the hook changed, and
// the counts add both runs (a row that changes in both runs counts twice). The hook error rolls
// everything back.
//
// @created-by T014
// @modified-by T028
// @modified-by T068
// @spec FR-016
// @spec FR-021
// @spec FR-026b
func (s *Store) ApplyScope(ctx context.Context, in ScopeInput, opts ...ScopeOption) (ScopeResult, error) {
	if s.mode == ReadOnly {
		return ScopeResult{}, ErrReadOnly
	}
	var o scopeOptions
	for _, opt := range opts {
		opt(&o)
	}
	at := s.scopeStamp()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return ScopeResult{}, fmt.Errorf("store: begin scope: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var res ScopeResult
	if res.Repos, err = applyRepoTargets(ctx, tx, in.Repos, at); err != nil {
		return ScopeResult{}, err
	}
	if _, err = applyFolderTargets(ctx, tx, in.Folders, at); err != nil {
		return ScopeResult{}, err
	}
	// Fail closed: the module rows of a module that is not in the build become personal before
	// the item steps read them.
	if err := demoteMissingModulesTx(ctx, tx, o.modules); err != nil {
		return ScopeResult{}, err
	}
	if err := runAllScopeSteps(ctx, tx, &res); err != nil {
		return ScopeResult{}, err
	}
	if o.hook != nil {
		// An empty id list means all items.
		if err := o.hook(ctx, tx, nil); err != nil {
			return ScopeResult{}, fmt.Errorf("store: scope hook: %w", err)
		}
		if err := runAllScopeSteps(ctx, tx, &res); err != nil {
			return ScopeResult{}, err
		}
	}

	// Fail closed: only a valid bundle has a trusted id.
	bundleID := ""
	if in.BundleState == "ok" {
		bundleID = in.BundleID
	}
	problems := in.Problems
	if problems == nil {
		problems = []ScopeProblem{}
	}
	pj, err := json.Marshal(problems)
	if err != nil {
		return ScopeResult{}, fmt.Errorf("store: encode scope problems: %w", err)
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE scope_state SET bundle_state = ?, bundle_path = NULLIF(?, ''), bundle_id = NULLIF(?, ''),
			message = NULLIF(?, ''), problems_json = ?, checked_at = ?,
			last_ok_read_at = CASE WHEN ? = 'ok' THEN ? ELSE last_ok_read_at END
		 WHERE id = 1`,
		in.BundleState, in.BundlePath, bundleID, in.Message, string(pj), at, in.BundleState, at); err != nil {
		return ScopeResult{}, fmt.Errorf("store: write scope state: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return ScopeResult{}, fmt.Errorf("store: commit scope: %w", err)
	}
	return res, nil
}

// applyRepoTargets writes the computed scope of each repository, adds one
// scope_changes row for each repository whose scope changed, and returns that count.
func applyRepoTargets(ctx context.Context, tx *sql.Tx, targets []ScopeTarget, at string) (int, error) {
	changed := 0
	for _, t := range targets {
		var oldScope, root string
		err := tx.QueryRowContext(ctx, `SELECT scope, root_path FROM scope_repos WHERE id = ?`, t.ID).
			Scan(&oldScope, &root)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return 0, fmt.Errorf("store: read scope repo %d: %w", t.ID, err)
		}
		if _, err := tx.ExecContext(ctx,
			`UPDATE scope_repos SET origin = NULLIF(?, ''), scope = ?, reason = ?, checked_at = ? WHERE id = ?`,
			t.Origin, t.Scope, t.Reason, at, t.ID); err != nil {
			return 0, fmt.Errorf("store: update scope repo %d: %w", t.ID, err)
		}
		if oldScope == t.Scope {
			continue
		}
		key := t.Origin
		if key == "" {
			key = root
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO scope_changes(source_kind, source_key, old_scope, new_scope, reason, changed_at)
			 VALUES ('repo', ?, ?, ?, ?, ?)`, key, oldScope, t.Scope, t.Reason, at); err != nil {
			return 0, fmt.Errorf("store: record scope change: %w", err)
		}
		changed++
	}
	return changed, nil
}

// applyFolderTargets writes the computed scope of each markdown source folder and adds one
// scope_changes row (source_kind 'folder', the folder root as key) for each folder whose scope
// changed. It returns that count.
//
// @created-by T042
// @spec FR-027
func applyFolderTargets(ctx context.Context, tx *sql.Tx, targets []ScopeTarget, at string) (int, error) {
	changed := 0
	for _, t := range targets {
		var oldScope, root string
		err := tx.QueryRowContext(ctx, `SELECT scope, root_path FROM scope_folders WHERE id = ?`, t.ID).
			Scan(&oldScope, &root)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return 0, fmt.Errorf("store: read scope folder %d: %w", t.ID, err)
		}
		if _, err := tx.ExecContext(ctx,
			`UPDATE scope_folders SET scope = ?, reason = ?, checked_at = ? WHERE id = ?`,
			t.Scope, t.Reason, at, t.ID); err != nil {
			return 0, fmt.Errorf("store: update scope folder %d: %w", t.ID, err)
		}
		if oldScope == t.Scope {
			continue
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO scope_changes(source_kind, source_key, old_scope, new_scope, reason, changed_at)
			 VALUES ('folder', ?, ?, ?, ?, ?)`, root, oldScope, t.Scope, t.Reason, at); err != nil {
			return 0, fmt.Errorf("store: record folder scope change: %w", err)
		}
		changed++
	}
	return changed, nil
}

// ScopeState reads the single scope_state row for the status command.
//
// @created-by T014
// @spec FR-021
func (s *Store) ScopeState(ctx context.Context) (ScopeStatus, error) {
	var st ScopeStatus
	var path, id, msg, lastOK, checked sql.NullString
	var problems string
	err := s.db.QueryRowContext(ctx,
		`SELECT bundle_state, bundle_path, bundle_id, message, problems_json, last_ok_read_at, checked_at
		 FROM scope_state WHERE id = 1`).Scan(&st.BundleState, &path, &id, &msg, &problems, &lastOK, &checked)
	if err != nil {
		return ScopeStatus{}, fmt.Errorf("store: read scope state: %w", err)
	}
	st.BundlePath, st.BundleID, st.Message = path.String, id.String, msg.String
	if err := json.Unmarshal([]byte(problems), &st.Problems); err != nil {
		return ScopeStatus{}, fmt.Errorf("store: decode scope problems: %w", err)
	}
	if st.LastOKReadAt, err = parseScopeTime(lastOK); err != nil {
		return ScopeStatus{}, err
	}
	if st.CheckedAt, err = parseScopeTime(checked); err != nil {
		return ScopeStatus{}, err
	}
	return st, nil
}

// parseScopeTime parses a nullable RFC 3339 column.
func parseScopeTime(v sql.NullString) (*time.Time, error) {
	if !v.Valid {
		return nil, nil
	}
	t, err := time.Parse(time.RFC3339, v.String)
	if err != nil {
		return nil, fmt.Errorf("store: parse scope time %q: %w", v.String, err)
	}
	return &t, nil
}

// cardCountsByScopeSQL counts the cards per scope.
const cardCountsByScopeSQL = `SELECT COALESCE(SUM(scope = 'personal'), 0), COALESCE(SUM(scope = 'team'), 0) FROM cards`

// CardCountsByScope returns the number of personal and team cards.
//
// @created-by T014
// @spec FR-021
func (s *Store) CardCountsByScope(ctx context.Context) (ScopeCardCounts, error) {
	var c ScopeCardCounts
	err := s.db.QueryRowContext(ctx, cardCountsByScopeSQL).
		Scan(&c.Personal, &c.Team)
	if err != nil {
		return ScopeCardCounts{}, fmt.Errorf("store: count cards by scope: %w", err)
	}
	return c, nil
}

// ScopeItemCounts is the number of items per scope.
//
// @created-by T041
// @spec FR-031
type ScopeItemCounts struct {
	Personal int
	Team     int
}

// ItemCountsByScope returns the number of personal and team items.
//
// @created-by T041
// @modified-by T043
// @spec FR-031
func (s *Store) ItemCountsByScope(ctx context.Context) (ScopeItemCounts, error) {
	var c ScopeItemCounts
	err := s.db.QueryRowContext(ctx,
		`SELECT COALESCE(SUM(scope = 'personal'), 0), COALESCE(SUM(scope = 'team'), 0) FROM items`).
		Scan(&c.Personal, &c.Team)
	if err != nil {
		return ScopeItemCounts{}, fmt.Errorf("store: count items by scope: %w", err)
	}
	return c, nil
}

// ItemScopeCountsBySource returns the number of personal and team items of each source. A stale
// item (items.stale_at is set: its file is gone) is not counted, like the file count of the
// status. A source without live items has no entry.
//
// @created-by T003
func (s *Store) ItemScopeCountsBySource(ctx context.Context) (map[int64]ScopeItemCounts, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT source_id, COALESCE(SUM(scope = 'personal'), 0), COALESCE(SUM(scope = 'team'), 0)
		 FROM items WHERE stale_at IS NULL GROUP BY source_id`)
	if err != nil {
		return nil, fmt.Errorf("store: count items by source and scope: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[int64]ScopeItemCounts{}
	for rows.Next() {
		var id int64
		var c ScopeItemCounts
		if err := rows.Scan(&id, &c.Personal, &c.Team); err != nil {
			return nil, fmt.Errorf("store: scan item counts by source: %w", err)
		}
		out[id] = c
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: count items by source and scope: %w", err)
	}
	return out, nil
}

// ScopeDeletionsSince returns the number of scope_deletions rows with deleted_at at or after since.
// deleted_at is UTC RFC 3339, so the text comparison keeps the time order.
//
// @created-by T041
// @modified-by T043
// @spec FR-033
func (s *Store) ScopeDeletionsSince(ctx context.Context, since time.Time) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM scope_deletions WHERE deleted_at >= ?`,
		since.UTC().Format(time.RFC3339)).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("store: count scope deletions: %w", err)
	}
	return n, nil
}

// PurgeResult counts what one PurgePersonal run deleted.
//
// Items, Cards and Entities are the numbers of deleted rows of those tables. Segments, links and
// the search rows go with them and are not counted. Sources has one entry per source that lost
// items, in the order of the scope_deletions rows that were written; it is empty when the run
// found nothing to delete.
//
// @created-by T025
// @spec FR-024
type PurgeResult struct {
	Items    int
	Cards    int
	Entities int
	Sources  []PurgedSource
}

// PurgedSource is one scope_deletions row written by PurgePersonal.
//
// Kind is "repo" or "folder". Key is the repository origin, or its root path when it has no
// origin, or the folder root path. Reason is the reason of the scope row at purge time.
//
// @created-by T025
// @spec FR-024
type PurgedSource struct {
	Kind   string
	Key    string
	Reason string
	Items  int
	Cards  int
}

// PersonalCounts is the number of rows with scope personal in each scoped table.
//
// @created-by T025
// @spec FR-023
type PersonalCounts struct {
	Items    int
	Segments int
	Cards    int
	Entities int
	Links    int
}

// Total is the sum of all counts. The team-only start check uses it: more than 0 is an error.
//
// @created-by T025
// @spec FR-023
func (c PersonalCounts) Total() int {
	return c.Items + c.Segments + c.Cards + c.Entities + c.Links
}

// PurgePersonal deletes every personal row of items, segments, cards, entities and card_links,
// with their search rows, in one transaction. A segment of a queued batch is handled by batch_id,
// never by its own id alone: when a personal segment sits in a batch of a kept item, the other
// segments of that batch that wait for the carder go back to pending without a batch, so no team
// text is lost. It deletes the personal cards first and recomputes the entity scope, so an entity
// that a team card still uses stays. It writes one scope_deletions row per source that lost items. A second run finds
// nothing and writes nothing.
//
// @created-by T025
// @modified-by T028
// @spec FR-024
func (s *Store) PurgePersonal(ctx context.Context) (PurgeResult, error) {
	if s.mode == ReadOnly {
		return PurgeResult{}, ErrReadOnly
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return PurgeResult{}, fmt.Errorf("store: begin purge: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	// The audit rows are computed first: the delete removes the rows that they count.
	sources, err := purgedSourcesTx(ctx, tx)
	if err != nil {
		return PurgeResult{}, err
	}
	var res PurgeResult
	// Requeue the kept segments of a batch that holds a personal segment (fail closed: the
	// personal segment goes, the team text waits for a new batch).
	if _, err := tx.ExecContext(ctx,
		`UPDATE segments SET batch_id = NULL, status = 'pending'
		 WHERE scope <> 'personal' AND status IN ('processing', 'pending', 'failed')
		   AND batch_id IN (SELECT p.batch_id FROM segments p
		                    WHERE p.scope = 'personal' AND p.batch_id IS NOT NULL)`); err != nil {
		return PurgeResult{}, fmt.Errorf("store: requeue segments of mixed batches: %w", err)
	}
	steps := []struct {
		dst  *int // nil: the count is not reported
		name string
		sql  string
	}{
		{&res.Cards, "cards", `DELETE FROM cards WHERE scope = 'personal'
			OR item_id IN (SELECT id FROM items WHERE scope = 'personal')`},
		// The personal cards are gone: an entity that a kept team card still uses is team now.
		// Recompute before the delete, so that it keeps its links to the team cards.
		{nil, "entity scope", `UPDATE entities SET scope = ` + entityScopeExpr + ` WHERE scope <> ` + entityScopeExpr},
		{nil, "segments", `DELETE FROM segments WHERE scope = 'personal'`},
		{&res.Items, "items", `DELETE FROM items WHERE scope = 'personal'`},
		// Only an entity that is still personal or has no card is deleted.
		{&res.Entities, "entities", `DELETE FROM entities WHERE scope = 'personal'`},
		{nil, "links", `DELETE FROM card_links WHERE scope = 'personal'`},
	}
	for _, st := range steps {
		r, err := tx.ExecContext(ctx, st.sql)
		if err != nil {
			return PurgeResult{}, fmt.Errorf("store: purge %s: %w", st.name, err)
		}
		if st.dst == nil {
			continue
		}
		n, err := r.RowsAffected()
		if err != nil {
			return PurgeResult{}, fmt.Errorf("store: purge %s count: %w", st.name, err)
		}
		*st.dst = int(n)
	}
	if err := deleteOrphanCardRowsTx(ctx, tx); err != nil {
		return PurgeResult{}, err
	}
	at := s.scopeStamp()
	for _, p := range sources {
		if err := recordScopeDeletionTx(ctx, tx, at, p); err != nil {
			return PurgeResult{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return PurgeResult{}, fmt.Errorf("store: commit purge: %w", err)
	}
	res.Sources = sources
	return res, nil
}

// purgedSourcesTx groups the personal items by source, before the purge deletes them. The key is
// the origin of the repository, else its root path, else the root path of the folder. An item
// with no repository and no folder has no source and gets no audit row. The result is ordered by
// kind and key.
//
// @created-by T028
// @spec FR-024
func purgedSourcesTx(ctx context.Context, tx *sql.Tx) ([]PurgedSource, error) {
	rows, err := tx.QueryContext(ctx,
		`SELECT CASE WHEN r.id IS NOT NULL THEN 'repo' ELSE 'folder' END AS kind,
		        COALESCE(r.origin, r.root_path, f.root_path) AS skey,
		        COALESCE(r.reason, f.reason) AS sreason,
		        COUNT(*),
		        SUM((SELECT COUNT(*) FROM cards c WHERE c.item_id = i.id))
		 FROM items i
		 LEFT JOIN scope_repos r ON r.id = i.repo_id
		 LEFT JOIN scope_folders f ON f.id = i.folder_id
		 WHERE i.scope = 'personal' AND (r.id IS NOT NULL OR f.id IS NOT NULL)
		 GROUP BY 1, 2, 3
		 ORDER BY 1, 2`)
	if err != nil {
		return nil, fmt.Errorf("store: group purged items by source: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []PurgedSource
	for rows.Next() {
		var p PurgedSource
		if err := rows.Scan(&p.Kind, &p.Key, &p.Reason, &p.Items, &p.Cards); err != nil {
			return nil, fmt.Errorf("store: scan purged source: %w", err)
		}
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: group purged items by source: %w", err)
	}
	return out, nil
}

// recordScopeDeletionTx inserts one scope_deletions row. The caller passes the key and the
// reason redacted; the store does not look at them.
//
// @created-by T028
// @spec FR-024
func recordScopeDeletionTx(ctx context.Context, ex execer, at string, p PurgedSource) error {
	if _, err := ex.ExecContext(ctx,
		`INSERT INTO scope_deletions(source_kind, source_key, reason, items, cards, deleted_at)
		 VALUES (?, ?, ?, ?, ?, ?)`, p.Kind, p.Key, p.Reason, p.Items, p.Cards, at); err != nil {
		return fmt.Errorf("store: record scope deletion: %w", err)
	}
	return nil
}

// RecordScopeDeletion writes one scope_deletions row with the store clock as deleted_at. The
// purge writes its rows inside its own transaction; this method is for a caller that drops
// items by other means and still needs the audit row. Kind is "repo" or "folder".
//
// @created-by T028
// @spec FR-024
func (s *Store) RecordScopeDeletion(ctx context.Context, p PurgedSource) error {
	if s.mode == ReadOnly {
		return ErrReadOnly
	}
	return recordScopeDeletionTx(ctx, s.db, s.scopeStamp(), p)
}

// deleteOrphanCardRowsTx removes the feedback and usage rows of cards that no longer exist.
// These rows are keyed by card uid, so no foreign key removes them with the card.
//
// @created-by T028
// @spec FR-024
func deleteOrphanCardRowsTx(ctx context.Context, tx *sql.Tx) error {
	for _, q := range []string{
		`DELETE FROM card_feedback WHERE NOT EXISTS (SELECT 1 FROM cards c WHERE c.uid = card_feedback.card_uid)`,
		`DELETE FROM card_feedback_counts WHERE NOT EXISTS (SELECT 1 FROM cards c WHERE c.uid = card_feedback_counts.card_uid)`,
		`DELETE FROM card_usage WHERE NOT EXISTS (SELECT 1 FROM cards c WHERE c.uid = card_usage.card_uid)`,
	} {
		if _, err := tx.ExecContext(ctx, q); err != nil {
			return fmt.Errorf("store: delete orphan card rows: %w", err)
		}
	}
	return nil
}

// CountPersonal counts the rows with scope personal in each scoped table.
//
// @created-by T025
// @modified-by T028
// @spec FR-023
func (s *Store) CountPersonal(ctx context.Context) (PersonalCounts, error) {
	var c PersonalCounts
	err := s.db.QueryRowContext(ctx,
		`SELECT (SELECT COUNT(*) FROM items WHERE scope = 'personal'),
		        (SELECT COUNT(*) FROM segments WHERE scope = 'personal'),
		        (SELECT COUNT(*) FROM cards WHERE scope = 'personal'),
		        (SELECT COUNT(*) FROM entities WHERE scope = 'personal'),
		        (SELECT COUNT(*) FROM card_links WHERE scope = 'personal')`).
		Scan(&c.Items, &c.Segments, &c.Cards, &c.Entities, &c.Links)
	if err != nil {
		return PersonalCounts{}, fmt.Errorf("store: count personal rows: %w", err)
	}
	return c, nil
}

// DropItem deletes an item and every row derived from it (segments of all its batches, cards,
// links, entity links, search rows) in one transaction. An unknown item is not an error. It
// writes no scope_deletions row: only the purge does. The reason is a fixed code for error
// text, never collected text.
//
// @created-by T024
// @modified-by T028
// @spec FR-021
func (s *Store) DropItem(ctx context.Context, itemID int64, reason string) error {
	if s.mode == ReadOnly {
		return ErrReadOnly
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: begin drop item %d (%s): %w", itemID, reason, err)
	}
	defer func() { _ = tx.Rollback() }()
	// The foreign keys remove the segments, the cards, their links and entity links; the card
	// trigger removes the search rows.
	if _, err := tx.ExecContext(ctx, `DELETE FROM items WHERE id = ?`, itemID); err != nil {
		return fmt.Errorf("store: drop item %d (%s): %w", itemID, reason, err)
	}
	if err := deleteOrphanCardRowsTx(ctx, tx); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: commit drop item %d (%s): %w", itemID, reason, err)
	}
	return nil
}

// SourceRow is one source in the list_sources reply and one source of a card. Counts are
// limited to the scope of the call.
//
// @created-by T034
// @spec FR-028
type SourceRow struct {
	Kind      string // repo | folder
	Name      string // origin; else the folder name; else the stored (redacted) root of a repo
	Scope     string // personal | team
	Rule      string // the stored reason: pattern <p>, folder <n>, bundle repository, no match
	Items     int    // items of this source inside the scope
	Cards     int    // cards of this source inside the scope
	CheckedAt string // UTC RFC 3339 of the last recompute that read this source
}

// SourceList is the result of ListScopeSources. Total counts only the sources inside the scope
// (and of the requested kind), not the rows cut by the limit.
//
// @created-by T034
// @spec FR-028
type SourceList struct {
	Sources []SourceRow
	Total   int
}

// SourceExplain is the stored fact of one source for explain_scope. Indexed is false when
// the daemon has not seen the source; the other fields are then empty.
//
// @created-by T034
// @spec FR-027
type SourceExplain struct {
	Indexed   bool
	Kind      string // repo | folder
	Scope     string // personal | team
	Origin    string // repo only; "" when the repository has no origin
	Reason    string // the stored rule
	CheckedAt string // UTC RFC 3339
}

// ListScopeSources lists the repository and folder sources inside the scope (personal, team or
// all), team first, then by name. kind is repo, folder or "" for both. limit is applied as
// given; the caller validates it. Total is not cut by the limit.
//
// @created-by T037
// @spec FR-028
func (s *Store) ListScopeSources(ctx context.Context, scope, kind string, limit int) (SourceList, error) {
	rows, err := s.queryScopeSources(ctx, scope, kind, 0)
	if err != nil {
		return SourceList{}, err
	}
	out := SourceList{Sources: rows, Total: len(rows)}
	if limit < len(rows) {
		out.Sources = rows[:max(limit, 0)]
	}
	return out, nil
}

// ExplainScopeSource returns the stored scope, origin, reason and checked_at of a source. The
// source is found by its stored (redacted) root, as a repository first and then as a folder;
// when root is empty or unknown, by origin.
//
// @created-by T037
// @spec FR-027
func (s *Store) ExplainScopeSource(ctx context.Context, root, origin string) (SourceExplain, error) {
	if root != "" {
		var e SourceExplain
		var org sql.NullString
		err := s.db.QueryRowContext(ctx,
			`SELECT origin, scope, reason, checked_at FROM scope_repos WHERE root_path = ?`, root).
			Scan(&org, &e.Scope, &e.Reason, &e.CheckedAt)
		if err == nil {
			e.Indexed, e.Kind, e.Origin = true, "repo", org.String
			return e, nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return SourceExplain{}, fmt.Errorf("store: explain repo by root: %w", err)
		}
		err = s.db.QueryRowContext(ctx,
			`SELECT scope, reason, checked_at FROM scope_folders WHERE root_path = ?`, root).
			Scan(&e.Scope, &e.Reason, &e.CheckedAt)
		if err == nil {
			e.Indexed, e.Kind = true, "folder"
			return e, nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return SourceExplain{}, fmt.Errorf("store: explain folder by root: %w", err)
		}
	}
	if origin == "" {
		return SourceExplain{}, nil
	}
	e := SourceExplain{Indexed: true, Kind: "repo", Origin: origin}
	err := s.db.QueryRowContext(ctx,
		`SELECT scope, reason, checked_at FROM scope_repos WHERE origin = ?`, origin).
		Scan(&e.Scope, &e.Reason, &e.CheckedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return SourceExplain{}, nil
	}
	if err != nil {
		return SourceExplain{}, fmt.Errorf("store: explain repo by origin: %w", err)
	}
	return e, nil
}

// CardScopeSources lists the sources of a card (repositories and folder of its item) that are
// inside the scope, in the order of ListScopeSources.
//
// @created-by T037
// @spec FR-027
func (s *Store) CardScopeSources(ctx context.Context, cardID int64, scope string) ([]SourceRow, error) {
	if cardID <= 0 {
		return nil, nil
	}
	return s.queryScopeSources(ctx, scope, "", cardID)
}

// Constant queries of queryScopeSources. ?1 is the scope (” or 'all' = no filter), ?2 the kind
// (” = both) and ?3 a card id (0 = every source). The counts use the same scope filter on the
// items and on the cards.
const (
	scopeSourceReposSQL = `
SELECT r.origin, r.root_path, r.scope, r.reason, r.checked_at,
  (SELECT COUNT(*) FROM items i
    WHERE (i.repo_id = r.id OR i.id IN (SELECT ir.item_id FROM item_repos ir WHERE ir.repo_id = r.id))
      AND (?1 IN ('', 'all') OR i.scope = ?1)),
  (SELECT COUNT(*) FROM cards c JOIN items i ON i.id = c.item_id
    WHERE (i.repo_id = r.id OR i.id IN (SELECT ir.item_id FROM item_repos ir WHERE ir.repo_id = r.id))
      AND (?1 IN ('', 'all') OR (i.scope = ?1 AND c.scope = ?1)))
FROM scope_repos r
WHERE (?1 IN ('', 'all') OR r.scope = ?1)
  AND (?2 IN ('', 'repo'))
  AND (?3 = 0 OR r.id IN (
        SELECT i.repo_id FROM cards c JOIN items i ON i.id = c.item_id WHERE c.id = ?3
        UNION
        SELECT ir.repo_id FROM cards c JOIN item_repos ir ON ir.item_id = c.item_id WHERE c.id = ?3))`

	scopeSourceFoldersSQL = `
SELECT f.root_path, f.scope, f.reason, f.checked_at,
  (SELECT COUNT(*) FROM items i
    WHERE i.folder_id = f.id AND (?1 IN ('', 'all') OR i.scope = ?1)),
  (SELECT COUNT(*) FROM cards c JOIN items i ON i.id = c.item_id
    WHERE i.folder_id = f.id AND (?1 IN ('', 'all') OR (i.scope = ?1 AND c.scope = ?1)))
FROM scope_folders f
WHERE (?1 IN ('', 'all') OR f.scope = ?1)
  AND (?2 IN ('', 'folder'))
  AND (?3 = 0 OR f.id IN (
        SELECT i.folder_id FROM cards c JOIN items i ON i.id = c.item_id WHERE c.id = ?3))`
)

// queryScopeSources reads the repository and folder sources inside the scope, with the counts
// inside the scope, and sorts them: team first, then by name.
//
// @created-by T037
func (s *Store) queryScopeSources(ctx context.Context, scope, kind string, cardID int64) ([]SourceRow, error) {
	out := []SourceRow{}
	repos, err := s.db.QueryContext(ctx, scopeSourceReposSQL, scope, kind, cardID)
	if err != nil {
		return nil, fmt.Errorf("store: list repo sources: %w", err)
	}
	defer func() { _ = repos.Close() }()
	for repos.Next() {
		var origin sql.NullString
		var root string
		r := SourceRow{Kind: "repo"}
		if err := repos.Scan(&origin, &root, &r.Scope, &r.Rule, &r.CheckedAt, &r.Items, &r.Cards); err != nil {
			return nil, fmt.Errorf("store: scan repo source: %w", err)
		}
		r.Name = root
		if origin.Valid && origin.String != "" {
			r.Name = origin.String
		}
		out = append(out, r)
	}
	if err := repos.Err(); err != nil {
		return nil, fmt.Errorf("store: list repo sources: %w", err)
	}
	folders, err := s.db.QueryContext(ctx, scopeSourceFoldersSQL, scope, kind, cardID)
	if err != nil {
		return nil, fmt.Errorf("store: list folder sources: %w", err)
	}
	defer func() { _ = folders.Close() }()
	for folders.Next() {
		var root string
		r := SourceRow{Kind: "folder"}
		if err := folders.Scan(&root, &r.Scope, &r.Rule, &r.CheckedAt, &r.Items, &r.Cards); err != nil {
			return nil, fmt.Errorf("store: scan folder source: %w", err)
		}
		r.Name = path.Base(strings.ReplaceAll(root, "\\", "/"))
		out = append(out, r)
	}
	if err := folders.Err(); err != nil {
		return nil, fmt.Errorf("store: list folder sources: %w", err)
	}
	sort.SliceStable(out, func(a, b int) bool {
		if (out[a].Scope == "team") != (out[b].Scope == "team") {
			return out[a].Scope == "team"
		}
		if out[a].Name != out[b].Name {
			return out[a].Name < out[b].Name
		}
		return out[a].Kind < out[b].Kind
	})
	return out, nil
}
