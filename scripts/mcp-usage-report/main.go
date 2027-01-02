// Command mcp-usage-report reads the local session files of Claude Code and reports how
// agents use the memortex MCP tools. It is a maintainer script, not a part of the product.
// It only reads files and uses no network and no LLM.
//
// Usage:
//
//	go run ./scripts/mcp-usage-report -date 2027-01-20 [-days 14] [-root <folder>]
//
// The report has two columns: the days before the date, and the same number of days that
// start at the date. Days are in UTC. The default root is .claude/projects in the home
// folder. The output holds numbers and tool names only.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"
)

const (
	defaultDays = 14
	// maxDays keeps the date arithmetic in a safe range.
	maxDays   = 3650
	otherTool = "other"

	exitOK    = 0
	exitError = 1
	exitUsage = 2

	usage = `Usage: go run ./scripts/mcp-usage-report -date YYYY-MM-DD [-days N] [-root FOLDER]
  -date  first day of the second period, in UTC (required)
  -days  length of each period, from 1 to 3650 (default 14)
  -root  folder with the session files (default: .claude/projects in the home folder)
`

	limits = `Limits:
- No data of Claude Desktop chats and Codex.
- A change of the model or of CLAUDE.md can change the result.
- A compaction is not detected.
`
)

// toolName is the form of a tool name that can be printed.
var toolName = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)

// main runs the report with the arguments of the process.
//
// @created-by T001
// @modified-by T002
func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr, time.Now()))
}

// run reads the arguments, scans the session files and writes the report. It returns the
// exit code. No message holds a value of an argument or a text of a file.
//
// @created-by T002
// @spec AC-FR-01, AC-FR-02, AC-FR-03, AC-FR-04, AC-FR-05
func run(args []string, stdout, stderr io.Writer, now time.Time) int {
	flags := flag.NewFlagSet("mcp-usage-report", flag.ContinueOnError)
	// The messages of the package repeat the bad value, so they are dropped.
	flags.SetOutput(io.Discard)
	date := flags.String("date", "", "")
	days := flags.Int("days", defaultDays, "")
	rootFlag := flags.String("root", "", "")

	badUsage := func(message string) int {
		_, _ = io.WriteString(stderr, message+"\n"+usage)
		return exitUsage
	}
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			_, _ = io.WriteString(stdout, usage)
			return exitOK
		}
		return badUsage("bad flag or flag value")
	}
	if flags.NArg() > 0 {
		return badUsage("unexpected argument")
	}
	middle, err := time.Parse(time.DateOnly, *date)
	if err != nil {
		return badUsage("-date is required, as YYYY-MM-DD")
	}
	if *days < 1 || *days > maxDays {
		return badUsage("-days is out of range")
	}

	root := *rootFlag
	if root == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			_, _ = fmt.Fprintln(stderr, "cannot find the home folder")
			return exitError
		}
		root = filepath.Join(home, ".claude", "projects")
	}
	periods := [periodCount]span{
		{start: middle.AddDate(0, 0, -*days), end: middle},
		{start: middle, end: middle.AddDate(0, 0, *days)},
	}
	result, err := scan(scanOptions{root: root, periods: periods})
	if err != nil {
		_, _ = fmt.Fprintln(stderr, err) // errScan holds no path
		return exitError
	}
	if err := write(stdout, periods, result, now); err != nil {
		_, _ = fmt.Fprintln(stderr, "cannot write the report")
		return exitError
	}
	return exitOK
}

// sessionCount counts the sessions of one kind in one period.
//
// @created-by T002
type sessionCount struct {
	sessions         int
	withRead         int
	repeatedDecision int // two or more get_decisions answers for one project
}

func (c *sessionCount) add(read, repeated bool) {
	c.sessions++
	if read {
		c.withRead++
	}
	if repeated {
		c.repeatedDecision++
	}
}

// toolCount counts the calls of one tool.
type toolCount struct{ calls, failed int }

// totals holds the numbers of one period.
//
// @created-by T002
type totals struct {
	main, subagent, all sessionCount
	tools               map[string]toolCount
	firstReads          []int // position of the first read call of each session that has one
	cards               int
	repeatedCards       int
	searchAnswers       int // readable answers of successful search calls
	emptyAnswers        int
	unreadable          int
}

// count returns the totals of one period.
//
// @created-by T002
// @spec AC-FR-02, AC-FR-04
func count(sessions []sessionRecord, period int) totals {
	t := totals{tools: map[string]toolCount{}}
	for _, s := range sessions {
		record := s.periods[period]
		if !record.active {
			continue
		}
		read, repeated := t.addCalls(record.calls)
		if s.subagent {
			t.subagent.add(read, repeated)
		} else {
			t.main.add(read, repeated)
		}
		t.all.add(read, repeated)
	}
	return t
}

// addCalls adds the calls of one session. It tells if the session has a read call, and if
// it got get_decisions of the same project two or more times.
func (t *totals) addCalls(calls []callRecord) (read, repeated bool) {
	seenCards := map[int64]bool{}
	seenProjects := map[string]bool{}
	for _, call := range calls {
		name := call.tool
		if !toolName.MatchString(name) {
			name = otherTool
		}
		tool := t.tools[name]
		tool.calls++
		if call.failed {
			tool.failed++
		}
		t.tools[name] = tool

		if call.read && !read {
			read = true
			t.firstReads = append(t.firstReads, call.position)
		}
		if call.unreadable {
			t.unreadable++
		}
		if !call.answered || call.failed || call.unreadable {
			continue
		}
		switch call.tool {
		case toolGetDecisions:
			repeated = repeated || seenProjects[call.project]
			seenProjects[call.project] = true
		case toolSearch, toolSearchContext, toolFindSimilar:
			t.addAnswer(call.cardIDs, seenCards)
		}
	}
	return read, repeated
}

// addAnswer adds the cards of one search answer. seen holds the cards of the earlier
// answers, so the same card twice in one answer is not a repeat.
func (t *totals) addAnswer(ids []int64, seen map[int64]bool) {
	t.searchAnswers++
	if len(ids) == 0 {
		t.emptyAnswers++
	}
	t.cards += len(ids)
	for _, id := range ids {
		if seen[id] {
			t.repeatedCards++
		}
	}
	for _, id := range ids {
		seen[id] = true
	}
}

// share formats a part of a base as a count with a percentage.
func share(part, base int) string {
	if base == 0 {
		return fmt.Sprintf("%d (n/a)", part)
	}
	return fmt.Sprintf("%d (%.1f%%)", part, float64(part)*100/float64(base))
}

// median formats the median; for an even count it is the mean of the two middle values.
func median(values []int) string {
	if len(values) == 0 {
		return "n/a"
	}
	sorted := slices.Sorted(slices.Values(values))
	n := len(sorted)
	return strconv.FormatFloat(float64(sorted[(n-1)/2]+sorted[n/2])/2, 'f', -1, 64)
}

// write writes the report as plain text with one column for each period.
//
// @created-by T002
// @spec AC-FR-02, AC-FR-03, AC-FR-05
func write(out io.Writer, periods [periodCount]span, result scanResult, now time.Time) error {
	var byPeriod [periodCount]totals
	for i := range byPeriod {
		byPeriod[i] = count(result.sessions, i)
	}

	var table strings.Builder
	columns := tabwriter.NewWriter(&table, 0, 0, 2, ' ', 0)
	line := func(label, before, after string) {
		_, _ = fmt.Fprintf(columns, "%s\t%s\t%s\n", label, before, after)
	}
	row := func(label string, value func(totals) string) {
		line("  "+label, value(byPeriod[0]), value(byPeriod[1]))
	}
	section := func(title string) { line(title, "", "") }
	number := func(value func(totals) int) func(totals) string {
		return func(t totals) string { return strconv.Itoa(value(t)) }
	}
	dates := func(p span) string {
		return p.start.Format(time.DateOnly) + " to " + p.end.AddDate(0, 0, -1).Format(time.DateOnly)
	}

	line("period", "before", "after")
	line("days", dates(periods[0]), dates(periods[1]))

	section("Sessions (share of the same kind)")
	for _, kind := range []struct {
		name string
		of   func(totals) sessionCount
	}{
		{"main", func(t totals) sessionCount { return t.main }},
		{"subagent", func(t totals) sessionCount { return t.subagent }},
		{"all", func(t totals) sessionCount { return t.all }},
	} {
		row(kind.name+" sessions", number(func(t totals) int { return kind.of(t).sessions }))
		row(kind.name+" sessions with a read call",
			func(t totals) string { return share(kind.of(t).withRead, kind.of(t).sessions) })
	}
	row("median position of the first read call", func(t totals) string { return median(t.firstReads) })

	section("Tool calls")
	names := map[string]bool{}
	for _, t := range byPeriod {
		for name := range t.tools {
			names[name] = true
		}
	}
	for _, name := range slices.Sorted(maps.Keys(names)) {
		row(name, func(t totals) string {
			return fmt.Sprintf("%d (%d failed)", t.tools[name].calls, t.tools[name].failed)
		})
	}

	section("Repeated get_decisions (same project)")
	row("main sessions, share of main sessions",
		func(t totals) string { return share(t.main.repeatedDecision, t.main.sessions) })
	row("all sessions, share of all sessions",
		func(t totals) string { return share(t.all.repeatedDecision, t.all.sessions) })

	section("Search answers")
	row("cards in readable search answers", number(func(t totals) int { return t.cards }))
	row("repeated cards", func(t totals) string { return share(t.repeatedCards, t.cards) })
	row("readable search answers", number(func(t totals) int { return t.searchAnswers }))
	row("empty search answers", number(func(t totals) int { return t.emptyAnswers }))
	row("unreadable search and decisions answers", number(func(t totals) int { return t.unreadable }))

	if err := columns.Flush(); err != nil {
		return err
	}

	var report strings.Builder
	report.WriteString("Use of the memortex MCP tools (days in UTC)\n\n")
	if periods[1].end.After(now) {
		report.WriteString("Warning: the second period is not complete.\n\n")
	}
	// A section line has empty columns: drop the spaces that fill them.
	for row := range strings.Lines(table.String()) {
		report.WriteString(strings.TrimRight(row, " \n") + "\n")
	}
	fmt.Fprintf(&report, "\nSkipped lines: %d\nSkipped files: %d\n\n%s",
		result.skippedLines, result.skippedFiles, limits)
	_, err := io.WriteString(out, report.String())
	return err
}
