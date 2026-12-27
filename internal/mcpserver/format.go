package mcpserver

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/shod/memortex/internal/store"
)

// summaryLimit is the most runes a short card summary keeps.
const summaryLimit = 400

// toShortCard converts a store row to a ShortCard: the summary is cut at 400
// runes with "…" and the date is YYYY-MM-DD in UTC.
//
// @created-by T009
// @modified-by T010
// @spec FR-001
func toShortCard(row store.ShortCardRow) ShortCard {
	summary := row.Summary
	if r := []rune(summary); len(r) > summaryLimit {
		summary = string(r[:summaryLimit]) + "…"
	}
	return ShortCard{
		ID:      row.ID,
		Title:   row.Title,
		Summary: summary,
		Type:    row.Type,
		Project: row.Project,
		Date:    row.OccurredAt.UTC().Format("2006-01-02"),
		Scope:   row.Scope,
	}
}

// formatShortCard renders a short card as a header line and an indented
// summary line, without a trailing newline. A card without a project leaves
// the project field out.
//
// @created-by T009
// @modified-by T010
// @modified-by T022
// @spec FR-001
func formatShortCard(c ShortCard) string {
	parts := []string{fmt.Sprintf("#%d %s", c.ID, c.Type)}
	if c.Project != "" {
		parts = append(parts, c.Project)
	}
	parts = append(parts, c.Date, staleTitle(c)+c.Title)
	return strings.Join(parts, " · ") + "\n   " + c.Summary + fileLine(c.Source, c.Path, c.Section) + markLines(c.SupersededBy, c.ConflictsWith) + feedbackText(c.Feedback)
}

// staleTitle returns the prefix "[stale <date>] " for a card of a deleted file, or "".
//
// @created-by T031
// @spec FR-016
func staleTitle(c ShortCard) string {
	if len(c.StaleSince) < len(time.DateOnly) {
		return ""
	}
	return "[stale " + c.StaleSince[:len(time.DateOnly)] + "] "
}

// fileLine renders the origin line of a markdown card: one indented line starting with a
// newline, "<source>:<path>#<section>", "" for a card without a path.
//
// @created-by T022
// @spec FR-014
func fileLine(source, path, section string) string {
	if path == "" {
		return ""
	}
	loc := path
	if section != "" {
		loc += "#" + section
	}
	if source != "" {
		loc = source + ":" + loc
	}
	return "\n   " + loc
}

// feedbackText renders the feedback line of a card: one indented line starting with a newline
// for a card marked wrong, "" otherwise.
//
// @created-by T037
func feedbackText(f *FeedbackMarks) string {
	if f == nil || !f.MarkedWrong {
		return ""
	}
	return fmt.Sprintf("\n   Marked wrong by feedback (useful %d, wrong %d).", f.Useful, f.Wrong)
}

// feedbackOf converts the store counters to the answer object; a card without marks gives nil.
//
// @created-by T037
func feedbackOf(m store.FeedbackMarks) *FeedbackMarks {
	if m.Useful == 0 && m.Wrong == 0 {
		return nil
	}
	return &FeedbackMarks{Useful: m.Useful, Wrong: m.Wrong, MarkedWrong: m.MarkedWrong}
}

// setFeedback copies the feedback marks of a card onto a short card.
//
// @created-by T037
func (c *ShortCard) setFeedback(m store.FeedbackMarks) {
	c.Feedback = feedbackOf(m)
}

// markLines renders the mark lines of a card: one indented line per kind, each
// starting with a newline, "" when the card has no marks (FR-009, FR-010).
//
// @created-by T022
// @spec FR-009
func markLines(supersededBy, conflictsWith []int64) string {
	var b strings.Builder
	if len(supersededBy) > 0 {
		b.WriteString("\n   Superseded by " + formatMarkIDs(supersededBy))
	}
	if len(conflictsWith) > 0 {
		b.WriteString("\n   Conflicts with " + formatMarkIDs(conflictsWith))
	}
	return b.String()
}

// formatMarkIDs renders ids as "#1, #2".
//
// @created-by T022
func formatMarkIDs(ids []int64) string {
	parts := make([]string, len(ids))
	for i, id := range ids {
		parts[i] = fmt.Sprintf("#%d", id)
	}
	return strings.Join(parts, ", ")
}

// setMarks copies the marks of a card onto a short card.
//
// @created-by T022
func (c *ShortCard) setMarks(m store.Marks) {
	c.SupersededBy, c.ConflictsWith = m.SupersededBy, m.ConflictsWith
}

// emptySearchText is the text of a search answer with no cards.
//
// @created-by T014
// @spec FR-001
func emptySearchText(query string) string {
	return `No cards found for "` + query + `".`
}

// atomJSON is the stored shape of one atom in cards.atoms_json.
type atomJSON struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

// decodeAtoms reads atoms_json. A broken or empty value gives no atoms and
// ok=false; the caller decides whether to log.
//
// @created-by T024
// @spec FR-002
func decodeAtoms(raw string) (atoms []Atom, ok bool) {
	atoms = []Atom{}
	if strings.TrimSpace(raw) == "" {
		return atoms, true
	}
	var list []atomJSON
	if err := json.Unmarshal([]byte(raw), &list); err != nil {
		return atoms, false
	}
	for _, a := range list {
		atoms = append(atoms, Atom(a))
	}
	return atoms, true
}

// formatCardText renders the text block of the get_card answer. The sections
// Atoms, Entities and Related are left out when empty.
//
// @created-by T024
// @spec FR-002
func formatCardText(c FullCard) string {
	var b strings.Builder
	pinned := "no"
	if c.Pinned {
		pinned = "yes"
	}
	parts := []string{fmt.Sprintf("#%d %s", c.ID, c.Type)}
	if c.Project != "" {
		parts = append(parts, c.Project)
	}
	parts = append(parts, c.Date, c.Title)
	b.WriteString(strings.Join(parts, " · "))
	b.WriteString(markLines(c.SupersededBy, c.ConflictsWith))
	b.WriteString(feedbackText(c.Feedback))
	fmt.Fprintf(&b, "\nImportance %d · pinned: %s\n%s\n", c.Importance, pinned, c.Summary)
	if len(c.Atoms) > 0 {
		b.WriteString("Atoms:\n")
		for _, a := range c.Atoms {
			fmt.Fprintf(&b, "- %s: %s\n", a.Type, a.Text)
		}
	}
	fmt.Fprintf(&b, "Keywords: %s\n", c.Keywords)
	if c.Origin != nil {
		// The name can be empty when the instance is not known yet; show the id then.
		name := c.Origin.Name
		if name == "" {
			name = c.Origin.ID
		}
		fmt.Fprintf(&b, "Origin: %s\n", name)
	}
	if len(c.Entities) > 0 {
		items := make([]string, 0, len(c.Entities))
		for _, e := range c.Entities {
			items = append(items, e.Kind+" "+e.Name)
		}
		fmt.Fprintf(&b, "Entities: %s\n", strings.Join(items, "; "))
	}
	if len(c.Related) > 0 {
		b.WriteString("Related:\n")
		for _, r := range c.Related {
			b.WriteString(formatShortCard(r) + "\n")
		}
	}
	if c.Path != "" {
		loc := c.Path
		if c.Section != "" {
			loc += "#" + c.Section
		}
		fmt.Fprintf(&b, "File: %s\n", loc)
	}
	b.WriteString(frontmatterText(c.Frontmatter))
	fmt.Fprintf(&b, "Source: %s · %s %s · %q · %s", c.Source.Source, c.Source.RecordKind,
		c.Source.RecordID, c.Source.RecordTitle, c.Source.Location)
	return b.String()
}

// frontmatterText renders the frontmatter block of a markdown card: a "Frontmatter:" line and
// one "  key: value" line per key, keys sorted. A list is joined with ", ", a nested value is
// shown as JSON. It returns "" for an empty map.
//
// @created-by T038
// @spec FR-022
func frontmatterText(fm map[string]any) string {
	if len(fm) == 0 {
		return ""
	}
	keys := slices.Sorted(maps.Keys(fm))
	var b strings.Builder
	b.WriteString("Frontmatter:\n")
	for _, k := range keys {
		fmt.Fprintf(&b, "  %s: %s\n", k, frontmatterValue(fm[k]))
	}
	return b.String()
}

// frontmatterValue renders one frontmatter value as one line of text.
//
// @created-by T038
func frontmatterValue(v any) string {
	if list, ok := v.([]any); ok {
		parts := make([]string, len(list))
		for i, x := range list {
			parts[i] = frontmatterValue(x)
		}
		return strings.Join(parts, ", ")
	}
	switch x := v.(type) {
	case string:
		return x
	case map[string]any:
		raw, err := json.Marshal(x)
		if err != nil {
			return ""
		}
		return string(raw)
	}
	return fmt.Sprint(v)
}

// withScopeSuffix adds " (scope: <s>)" to the end of the first line of a text block when the
// effective scope is not all. The text keeps the rest of its lines.
//
// @created-by T013
// @spec FR-003
func withScopeSuffix(text, scope string) string {
	if scope == "" || scope == scopeAll {
		return text
	}
	first, rest, found := strings.Cut(text, "\n")
	first += " (scope: " + scope + ")"
	if !found {
		return first
	}
	return first + "\n" + rest
}

// emptyRecentText is the text of a recent answer with no cards.
//
// @created-by T026
// @spec FR-003
func emptyRecentText(days int, project string) string {
	return fmt.Sprintf("No cards in the last %d days%s.", days, projectSuffix(project))
}

// projectSuffix is " in project <slug>", or nothing for all projects.
//
// @created-by T026
// @spec FR-003
func projectSuffix(project string) string {
	if project == "" {
		return ""
	}
	return " in project " + project
}

// formatProjectSummaryText renders the text block of the get_project_summary
// answer.
//
// @created-by T018
// @spec FR-011
func formatProjectSummaryText(a ProjectSummaryAnswer) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Project %s (%s)", a.Project.Slug, a.Project.Name)
	if a.Project.Path != "" {
		b.WriteString(" · " + a.Project.Path)
	}
	b.WriteString("\n")
	if a.Cards == 0 {
		b.WriteString("No cards yet\n")
		return b.String()
	}
	fmt.Fprintf(&b, "Active %s … %s · %d cards\n", a.FirstActivity, a.LastActivity, a.Cards)
	if len(a.Technologies) > 0 {
		b.WriteString("Technologies: " + strings.Join(a.Technologies, ", ") + "\n")
	}
	if len(a.Agreements) > 0 {
		b.WriteString("Agreements:\n")
		for _, c := range a.Agreements {
			b.WriteString(formatShortCard(c) + "\n")
		}
	}
	if a.LastKnown != nil {
		b.WriteString("Latest work (last known):\n" + formatShortCard(*a.LastKnown) + "\n")
	} else if len(a.LatestWork) > 0 {
		b.WriteString("Latest work (30 days):\n")
		for _, c := range a.LatestWork {
			b.WriteString(formatShortCard(c) + "\n")
		}
	}
	return b.String()
}

// formatSimilarText renders the text block of the find_similar_features answer.
//
// @created-by T020
// @spec FR-030
// @spec FR-033
func formatSimilarText(a SimilarAnswer) string {
	if len(a.Groups) == 0 {
		return fmt.Sprintf("No similar work in other projects for %q.", a.Query)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Similar work in other projects for %q", a.Query)
	if a.Excluded != "" {
		fmt.Fprintf(&b, " (excluded: %s)", a.Excluded)
	}
	b.WriteString(":")
	for _, g := range a.Groups {
		b.WriteString("\n" + g.Project + ":")
		for _, c := range g.Cards {
			b.WriteString("\n" + formatShortCard(c))
		}
	}
	return b.String()
}

// formatDecisionsText renders the text block of the get_decisions answer.
//
// @created-by T027
// @spec FR-021
// @spec FR-022
func formatDecisionsText(a DecisionsAnswer) string {
	if len(a.Items) == 0 {
		if a.Module != "" {
			return fmt.Sprintf("no recorded decisions for %s, module %s", a.Project, a.Module)
		}
		return "no recorded decisions for " + a.Project
	}
	var b strings.Builder
	b.WriteString("Decisions of " + a.Project)
	if a.Module != "" {
		b.WriteString(" (module " + a.Module + ")")
	}
	b.WriteString(", newest first:")
	for _, it := range a.Items {
		fmt.Fprintf(&b, "\n#%d %s · %s · %s", it.CardID, it.Source, it.Date, it.Text)
		if it.Reason != "" {
			b.WriteString("\n   Reason: " + it.Reason)
		}
		if len(it.Rejected) > 0 {
			b.WriteString("\n   Rejected: " + formatRejected(it.Rejected))
		}
		b.WriteString(markLines(it.SupersededBy, it.ConflictsWith))
		b.WriteString(feedbackText(it.Feedback))
	}
	return b.String()
}

// rejectedReasonSep separates the option from its reason in a rejected atom.
const rejectedReasonSep = " Reason: "

// formatRejected renders rejected atom texts for the text block. An atom
// "<option> Reason: <reason>" becomes "<option> (<reason>)"; any other text
// stays as it is. The parts are joined with "; ".
//
// @created-by T027
// @spec FR-022
func formatRejected(texts []string) string {
	parts := make([]string, 0, len(texts))
	for _, t := range texts {
		if opt, reason, ok := strings.Cut(t, rejectedReasonSep); ok {
			t = opt + " (" + reason + ")"
		}
		parts = append(parts, t)
	}
	return strings.Join(parts, "; ")
}

// staleText formats the stale time of a card as UTC RFC 3339. A nil time (an active card)
// gives "".
//
// @created-by T031
// @spec FR-016
func staleText(t *time.Time) string {
	if t == nil {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}
