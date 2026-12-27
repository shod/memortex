package contradict

import (
	"context"
	"fmt"
	"strings"

	"github.com/shod/memortex/internal/search"
	"github.com/shod/memortex/internal/store"
)

// candidateLimit is the number of BM25 hits that the search returns before the filters.
//
// @created-by T013
const candidateLimit = 10

// CandidateSource is the part of *store.Store that the candidate search uses.
//
// @created-by T013
type CandidateSource interface {
	SearchCandidates(ctx context.Context, q store.CandidateQuery) ([]store.Candidate, error)
	StoredVerdicts(ctx context.Context, newerUID string) ([]store.PairVerdict, error)
	GetCard(ctx context.Context, id int64) (store.Card, error)
}

// FindCandidates returns the older decision cards to compare with the scanned card
// newer, best BM25 match first, at most maxPairs.
//
// projectSlug is the slug of the project of newer; an empty slug or maxPairs <= 0 gives
// no candidates. A candidate is a decision of the same project that is older than newer
// (same occurred_at: the lower id is older), is not newer itself, has no stored verdict
// with the same two text hashes, and has no rejected verdict.
//
// @created-by T013
// @spec FR-001, FR-004, FR-005, FR-011
func FindCandidates(ctx context.Context, src CandidateSource, newer store.Card, projectSlug string, maxPairs int) ([]store.Card, error) {
	if projectSlug == "" || maxPairs <= 0 {
		return nil, nil
	}
	match, ok := search.BuildMatch(newer.Title + " " + newer.Keywords)
	if !ok {
		return nil, nil
	}
	hits, err := src.SearchCandidates(ctx, store.CandidateQuery{
		Match:       match,
		ProjectSlug: projectSlug,
		CardType:    "decision",
		To:          newer.OccurredAt,
		Limit:       candidateLimit,
	})
	if err != nil {
		return nil, fmt.Errorf("contradict: search candidates of card %d: %w", newer.ID, err)
	}
	stored, err := src.StoredVerdicts(ctx, newer.UID)
	if err != nil {
		return nil, fmt.Errorf("contradict: stored verdicts of card %d: %w", newer.ID, err)
	}
	newerHash := store.TextHash(newer.Title, newer.Summary)

	var out []store.Card
	for _, hit := range hits {
		if len(out) >= maxPairs {
			break
		}
		if hit.CardID == newer.ID || hit.Type != "decision" || !isOlder(hit, newer) {
			continue
		}
		older, err := src.GetCard(ctx, hit.CardID)
		if err != nil {
			return nil, fmt.Errorf("contradict: load candidate card %d: %w", hit.CardID, err)
		}
		if older.UID == "" || older.UID == newer.UID {
			continue
		}
		if skipByVerdict(stored, older, newerHash) {
			continue
		}
		out = append(out, older)
	}
	return out, nil
}

// isOlder reports whether the candidate is older than the scanned card.
func isOlder(hit store.Candidate, newer store.Card) bool {
	if hit.OccurredAt.Equal(newer.OccurredAt) {
		return hit.CardID < newer.ID
	}
	return hit.OccurredAt.Before(newer.OccurredAt)
}

// skipByVerdict reports whether a stored verdict blocks the pair: a rejected verdict
// always does, any other verdict does when both text hashes are unchanged.
func skipByVerdict(stored []store.PairVerdict, older store.Card, newerHash string) bool {
	olderHash := store.TextHash(older.Title, older.Summary)
	for _, v := range stored {
		if v.OlderUID != older.UID {
			continue
		}
		if v.Verdict == "rejected" {
			return true
		}
		if strings.EqualFold(v.OlderHash, olderHash) && strings.EqualFold(v.NewerHash, newerHash) {
			return true
		}
	}
	return false
}
