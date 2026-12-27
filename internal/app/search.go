package app

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/mcpserver"
	"github.com/shod/memortex/internal/search"
	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/pkg/apiproto"
)

const searchDateLayout = "2006-01-02"

// searchJSONRow is one element of the --json output (contracts/cli.md "search").
//
// @created-by T049
// @spec FR-005
type searchJSONRow struct {
	Rank       int     `json:"rank"`
	Score      float64 `json:"score"`
	CardID     int64   `json:"card_id"`
	Title      string  `json:"title"`
	Summary    string  `json:"summary"`
	Type       string  `json:"type"`
	Project    string  `json:"project"`
	OccurredAt string  `json:"occurred_at"`
	// Scope is "personal" or "team".
	//
	// @created-by T022
	Scope string `json:"scope"`
	// SupersededBy and ConflictsWith are the contradiction marks; they are
	// left out when empty (FR-010).
	//
	// @created-by T023
	SupersededBy  []int64 `json:"superseded_by,omitempty"`
	ConflictsWith []int64 `json:"conflicts_with,omitempty"`
	// Feedback holds the feedback marks; it is left out when the card has none.
	//
	// @created-by T037
	Feedback *apiproto.Feedback `json:"feedback,omitempty"`
	// Path, Section and Source describe a markdown card; they are left out for other cards.
	//
	// @created-by T022
	Path    string `json:"path,omitempty"`
	Section string `json:"section,omitempty"`
	// StaleSince is the UTC RFC 3339 time when the file went away; left out for an active card.
	//
	// @created-by T031
	StaleSince string `json:"stale_since,omitempty"`
	Source     string `json:"source,omitempty"`
}

// searchFlagString returns the value of a string flag of the command.
//
// @created-by T049
// @spec FR-005
func searchFlagString(fs *flag.FlagSet, name string) string {
	if fs == nil {
		return ""
	}
	if f := fs.Lookup(name); f != nil {
		return f.Value.String()
	}
	return ""
}

// parseSearchDay parses a YYYY-MM-DD flag value as midnight UTC.
//
// @created-by T049
// @spec FR-005
func parseSearchDay(flagName, value string) (time.Time, error) {
	d, err := time.Parse(searchDateLayout, value)
	if err != nil {
		return time.Time{}, fmt.Errorf("--%s: %q is not a date (want YYYY-MM-DD)", flagName, value)
	}
	return d.UTC(), nil
}

// buildSearchQuery turns the flags and the arguments into a search query. A
// returned error is a usage error.
//
// @created-by T049
// @modified-by T022
// @spec FR-005, FR-023
func buildSearchQuery(fs *flag.FlagSet, args []string) (search.Query, error) {
	text := strings.TrimSpace(strings.Join(args, " "))
	if text == "" {
		return search.Query{}, errors.New("search: the query is empty")
	}
	q := search.Query{
		Text:         text,
		Namespace:    searchFlagString(fs, "namespace"),
		Project:      searchFlagString(fs, "project"),
		Type:         searchFlagString(fs, "type"),
		Scope:        searchFlagString(fs, "scope"),
		ExcludeStale: searchFlagString(fs, "no-stale") == "true",
	}
	if !search.ValidScope(q.Scope) {
		return search.Query{}, fmt.Errorf("invalid --scope %q: want personal, team or all", q.Scope)
	}
	if v := searchFlagString(fs, "limit"); v != "" && v != "0" {
		var n int
		if _, err := fmt.Sscanf(v, "%d", &n); err != nil || n < 0 {
			return search.Query{}, fmt.Errorf("--limit: %q is not a valid number", v)
		}
		q.Limit = n
	}
	if v := searchFlagString(fs, "since"); v != "" {
		from, err := parseSearchDay("since", v)
		if err != nil {
			return search.Query{}, err
		}
		q.From = from
	}
	if v := searchFlagString(fs, "until"); v != "" {
		until, err := parseSearchDay("until", v)
		if err != nil {
			return search.Query{}, err
		}
		q.To = until.AddDate(0, 0, 1)
	}
	return q, nil
}

// searchCommand runs the "search" command: it opens the store read-only and
// prints the ranked cards as text rows or JSON.
//
// @created-by T049
// @modified-by T032
// @spec FR-005
// @spec FR-025
func searchCommand(ctx context.Context, env cmdEnv, args []string) int {
	q, err := buildSearchQuery(env.Flags, args)
	if err != nil {
		_, _ = fmt.Fprintln(env.Stderr, err)
		return ExitUsage
	}
	asJSON := false
	if env.Flags != nil {
		if f := env.Flags.Lookup("json"); f != nil {
			if g, ok := f.Value.(flag.Getter); ok {
				asJSON, _ = g.Get().(bool)
			}
		}
	}

	path := config.StorePath(env.Config.DataDir)
	if _, err := os.Stat(path); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			_, _ = fmt.Fprintf(env.Stderr, "store not found: %s\n", path)
		} else {
			fail(env.Stderr, fmt.Errorf("stat store %s: %w", path, err))
		}
		return ExitFailure
	}
	st, err := store.Open(ctx, path, store.ReadOnly, readOnlyInstanceOpts(env.Config)...)
	if err != nil {
		fail(env.Stderr, storeOpenError(path, err))
		return ExitFailure
	}
	defer func() { _ = st.Close() }()

	hidden, err := teamOnlyHidesAll(ctx, env.Config, st)
	if err != nil {
		fail(env.Stderr, fmt.Errorf("search: read scope state: %w", err))
		return ExitFailure
	}
	var results []search.Result
	if hidden {
		// Team-only mode without a valid allowlist: print no result (FR-025). The warning goes
		// to stderr, so the JSON output stays a valid empty list.
		_, _ = fmt.Fprintln(env.Stderr, mcpserver.ScopeWarningAllowlist)
	} else {
		results, err = search.New(st).Search(ctx, q)
		if err != nil {
			fail(env.Stderr, fmt.Errorf("search: %w", err))
			return ExitFailure
		}
	}
	ids := make([]int64, 0, len(results))
	for _, r := range results {
		ids = append(ids, r.CardID)
	}
	marks, err := st.LinkMarks(ctx, "", ids)
	if err != nil {
		fail(env.Stderr, fmt.Errorf("search: read marks: %w", err))
		return ExitFailure
	}
	fb, err := st.FeedbackMarksFor(ctx, ids)
	if err != nil {
		fail(env.Stderr, fmt.Errorf("search: read feedback marks: %w", err))
		return ExitFailure
	}
	if asJSON {
		err = writeSearchJSON(env.Stdout, results, marks, fb)
	} else {
		err = writeSearchText(env.Stdout, results, marks, fb)
	}
	if err != nil {
		fail(env.Stderr, err)
		return ExitFailure
	}
	return ExitOK
}

// teamOnlyHidesAll reports whether the read path hides every item: the instance is in team-only
// mode and the allowlist state is not ok. A missing allowlist counts as not ok (FR-025).
//
// @created-by T032
// @spec FR-025
func teamOnlyHidesAll(ctx context.Context, cfg config.Config, st *store.Store) (bool, error) {
	if !isTeamOnly(cfg) {
		return false, nil
	}
	state, err := st.ScopeState(ctx)
	if err != nil {
		return false, err
	}
	return state.BundleState != "ok", nil
}

// writeSearchJSON prints the results as a JSON list; no results give []. The
// marks of a card add superseded_by and conflicts_with.
//
// @created-by T049
// @modified-by T023
// @modified-by T022
// @spec FR-005
func writeSearchJSON(w io.Writer, results []search.Result, marks map[int64]store.Marks, fb map[int64]store.FeedbackMarks) error {
	rows := make([]searchJSONRow, 0, len(results))
	for i, r := range results {
		rows = append(rows, searchJSONRow{
			Rank: i + 1, Score: r.Score, CardID: r.CardID, Title: r.Title, Summary: r.Summary,
			Type: r.Type, Project: r.Project, OccurredAt: r.OccurredAt.UTC().Format(time.RFC3339), Scope: r.Scope,
			SupersededBy: marks[r.CardID].SupersededBy, ConflictsWith: marks[r.CardID].ConflictsWith,
			Feedback: searchFeedback(fb[r.CardID]),
			Path:     r.Path, Section: r.Section, Source: r.SourceName, StaleSince: searchStaleSince(r.StaleSince),
		})
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(rows)
}

// writeSearchText prints one row per result: rank, score, card id, type,
// project, date and title. A card with marks gets one indented line per mark.
//
// @created-by T049
// @modified-by T023
// @modified-by T022
// @spec FR-005
func writeSearchText(w io.Writer, results []search.Result, marks map[int64]store.Marks, fb map[int64]store.FeedbackMarks) error {
	for i, r := range results {
		_, err := fmt.Fprintf(w, "%2d  %.4f  #%d  %s  %s  %s  %s%s\n",
			i+1, r.Score, r.CardID, r.Type, r.Project, r.OccurredAt.UTC().Format(searchDateLayout), searchStalePrefix(r)+r.Title+searchSourceSuffix(r),
			searchMarkLines(marks[r.CardID])+searchFeedbackLine(fb[r.CardID]))
		if err != nil {
			return fmt.Errorf("write results: %w", err)
		}
	}
	return nil
}

// searchStalePrefix returns "[stale <date>] " for a card of a deleted file, or "".
//
// @created-by T031
// @spec FR-016
func searchStalePrefix(r search.Result) string {
	if r.StaleSince == nil {
		return ""
	}
	return "[stale " + r.StaleSince.UTC().Format(searchDateLayout) + "] "
}

// searchStaleSince formats the stale time as UTC RFC 3339 for the JSON output. A nil time gives "".
//
// @created-by T031
// @spec FR-016
func searchStaleSince(t *time.Time) string {
	if t == nil {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

// searchSourceSuffix renders the origin of a markdown card: " — <name>:<path>#<section>". The
// "markdown:" prefix of the source name is dropped and "#<section>" is left out for an empty
// section. A card without a path gives "".
//
// @created-by T022
// @spec FR-014
func searchSourceSuffix(r search.Result) string {
	if r.Path == "" {
		return ""
	}
	loc := r.Path
	if r.Section != "" {
		loc += "#" + r.Section
	}
	return " — " + strings.TrimPrefix(r.SourceName, "markdown:") + ":" + loc
}

// searchMarkLines renders the marks of a card as indented lines, each one
// starting with a newline; a card without marks gives "". The wording is the
// one of the MCP answers.
//
// @created-by T023
// @spec FR-009
func searchMarkLines(m store.Marks) string {
	var b strings.Builder
	if len(m.SupersededBy) > 0 {
		b.WriteString("\n   Superseded by " + searchMarkIDs(m.SupersededBy))
	}
	if len(m.ConflictsWith) > 0 {
		b.WriteString("\n   Conflicts with " + searchMarkIDs(m.ConflictsWith))
	}
	return b.String()
}

// searchMarkIDs renders ids as "#1, #2".
//
// @created-by T023
func searchMarkIDs(ids []int64) string {
	parts := make([]string, len(ids))
	for i, id := range ids {
		parts[i] = fmt.Sprintf("#%d", id)
	}
	return strings.Join(parts, ", ")
}

// searchFeedback converts the store counters to the JSON object; a card without marks gives nil.
//
// @created-by T037
func searchFeedback(m store.FeedbackMarks) *apiproto.Feedback {
	if m.Useful == 0 && m.Wrong == 0 {
		return nil
	}
	return &apiproto.Feedback{Useful: m.Useful, Wrong: m.Wrong, MarkedWrong: m.MarkedWrong}
}

// searchFeedbackLine renders the feedback line of a card marked wrong, starting with a newline;
// other cards give "". The wording is the one of the MCP answers.
//
// @created-by T037
func searchFeedbackLine(m store.FeedbackMarks) string {
	if !m.MarkedWrong {
		return ""
	}
	return fmt.Sprintf("\n   Marked wrong by feedback (useful %d, wrong %d).", m.Useful, m.Wrong)
}
