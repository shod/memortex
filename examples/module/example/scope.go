package example

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/shod/memortex/ext"
)

// errScopeRefused is the error of the scope hook while a test asks for a failure.
var errScopeRefused = errors.New("example: scope hook refused")

// scopeFollower is one derived card whose scope differs from the scope of its repository.
type scopeFollower struct {
	externalID, title, summary, keywords, occurredAt, scope string
}

// onScopeApply runs inside the core scope transaction, after the repository scopes are written.
// The external id of a derived card of this module is a repository root, and the scope of the
// card follows the scope of that repository (personal when the repository is unknown). The hook
// sets the new scope through UpsertDerivedCard, so the core item and card steps that follow see
// it. An error rolls the whole scope change back.
//
// @created-by T028
// @spec FR-026b
func (m *module) onScopeApply(ctx context.Context, tx ext.Tx, _ ext.ScopeChange) error {
	m.scopeCalls.Add(1)
	if m.failScope.Load() {
		return errScopeRefused
	}
	rows, err := tx.QueryContext(ctx,
		`SELECT i.external_id, c.title, c.summary, c.keywords, c.occurred_at, COALESCE(r.scope, 'personal')
		   FROM module_items m
		   JOIN items i ON i.id = m.item_id
		   JOIN cards c ON c.item_id = i.id AND c.seq = 0
		   LEFT JOIN scope_repos r ON r.root_path = i.external_id
		  WHERE m.module = ? AND m.scope <> COALESCE(r.scope, 'personal')`, moduleName)
	if err != nil {
		return err
	}
	var followers []scopeFollower
	for rows.Next() {
		var f scopeFollower
		if err := rows.Scan(&f.externalID, &f.title, &f.summary, &f.keywords, &f.occurredAt, &f.scope); err != nil {
			_ = rows.Close()
			return err
		}
		followers = append(followers, f)
	}
	if err := rows.Close(); err != nil {
		return err
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, f := range followers {
		at, err := time.Parse(time.RFC3339Nano, f.occurredAt)
		if err != nil {
			return fmt.Errorf("example: read the time of a card: %w", err)
		}
		var keywords []string
		if f.keywords != "" {
			keywords = strings.Split(f.keywords, ", ")
		}
		if _, err := tx.UpsertDerivedCard(ctx, ext.DerivedCard{
			Kind: "example", ExternalID: f.externalID, Title: f.title, Summary: f.summary,
			Keywords: keywords, OccurredAt: at, Scope: f.scope,
		}); err != nil {
			return err
		}
	}
	return nil
}
