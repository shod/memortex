package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	// periodCount is the number of compared periods: before and after the date.
	periodCount = 2
	// defaultMaxLine is the longest line that the reader holds in memory.
	defaultMaxLine = 64 << 20
	scanWorkers    = 4
	toolPrefix     = "mcp__memortex__"
)

// Names of the tools whose answers the reader parses.
const (
	toolSearch        = "search"
	toolSearchContext = "search_context"
	toolFindSimilar   = "find_similar_features"
	toolGetDecisions  = "get_decisions"
)

// readTools lists the memortex tools that only read (requirement 4).
//
// @created-by T001
var readTools = map[string]bool{
	toolSearch: true, toolSearchContext: true, toolFindSimilar: true, toolGetDecisions: true,
	"get_card": true, "recent": true, "about_me": true, "get_project_summary": true, "list_due": true,
}

// errScan is the only error of the reader. It holds no path.
var errScan = errors.New("cannot read the session folder")

// span is a time range: start is inside, end is outside.
//
// @created-by T001
type span struct {
	start, end time.Time
}

// scanOptions holds the input of scan.
//
// @created-by T001
type scanOptions struct {
	root    string
	periods [periodCount]span // in time order
	maxLine int               // bytes without the line end; 0 means defaultMaxLine
}

// callRecord is one memortex tool call and its answer.
//
// @created-by T001
type callRecord struct {
	tool     string // name without the server prefix, as the file holds it: check it before output
	position int    // 1-based, among all tool calls of the session in the period
	read     bool   // the tool is a read tool
	answered bool   // the file holds an answer
	failed   bool   // the answer has is_error
	// unreadable is set for a successful answer of a search tool or get_decisions that
	// the reader could not parse.
	unreadable bool
	cardIDs    []int64 // cards of a readable answer of a search tool, in answer order
	project    string  // project of a readable get_decisions answer; never print it
}

// periodRecord is the part of a session in one period.
//
// @created-by T001
type periodRecord struct {
	active    bool         // the session has an assistant entry in the period
	toolCalls int          // all tool calls, of any server
	calls     []callRecord // memortex calls in file order
}

// sessionRecord is one session file that is active in at least one period.
//
// @created-by T001
type sessionRecord struct {
	subagent bool
	periods  [periodCount]periodRecord
}

// scanResult is the output of scan.
//
// @created-by T001
type scanResult struct {
	sessions     []sessionRecord // in the walk order of the files, the same in each run
	skippedLines int             // bad lines and lines over the limit
	skippedFiles int             // files and folders that could not be read
}

// fileResult is what one worker reads from one file.
type fileResult struct {
	session      sessionRecord
	skippedLines int
	failed       bool
}

// scan reads all session files below the root of the options.
//
// @created-by T001
// @modified-by T001
// @spec AC-FR-01, AC-FR-04
func scan(opts scanOptions) (scanResult, error) {
	root, err := os.OpenRoot(opts.root)
	if err != nil {
		return scanResult{}, errScan
	}
	defer func() { _ = root.Close() }() // read-only handle

	var skipped int
	paths, err := sessionFiles(root, opts.periods[0].start, &skipped)
	if err != nil {
		return scanResult{}, errScan
	}
	result := readFiles(root, paths, opts)
	result.skippedFiles += skipped
	return result, nil
}

// readFiles reads the files at the paths below the root with a few workers and collects
// their records in the order of the paths.
//
// @created-by T001
// @spec AC-FR-01
func readFiles(root *os.Root, paths []string, opts scanOptions) scanResult {
	if opts.maxLine <= 0 {
		opts.maxLine = defaultMaxLine
	}
	files := make([]fileResult, len(paths))
	jobs := make(chan int)
	var wg sync.WaitGroup
	for range scanWorkers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			reader := &lineReader{src: bufio.NewReaderSize(nil, 64<<10), max: opts.maxLine}
			for i := range jobs {
				files[i] = readSession(root, paths[i], opts.periods, reader)
			}
		}()
	}
	for i := range paths {
		jobs <- i
	}
	close(jobs)
	wg.Wait()

	var result scanResult
	for i, file := range files {
		if file.failed {
			result.skippedFiles++
			continue
		}
		result.skippedLines += file.skippedLines
		s := file.session
		if !s.periods[0].active && !s.periods[1].active {
			continue
		}
		s.subagent = isSubagent(paths[i])
		result.sessions = append(result.sessions, s)
	}
	return result
}

// sessionFiles returns the session files that were changed at since or later, in path order.
func sessionFiles(root *os.Root, since time.Time, skipped *int) ([]string, error) {
	var paths []string
	err := fs.WalkDir(root.FS(), ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			if path == "." {
				return errScan
			}
			*skipped++
			return nil
		}
		if d.IsDir() || !strings.HasSuffix(d.Name(), ".jsonl") {
			return nil
		}
		// A link or a special file is not opened: a named pipe would block the report.
		if !d.Type().IsRegular() {
			*skipped++
			return nil
		}
		info, err := d.Info()
		if err != nil {
			*skipped++
			return nil //nolint:nilerr // the file is counted as skipped
		}
		if !info.ModTime().Before(since) {
			paths = append(paths, path)
		}
		return nil
	})
	return paths, err
}

// isSubagent tells if a folder below the project folder is named "subagents".
func isSubagent(path string) bool {
	parts := strings.Split(path, "/")
	return len(parts) > 2 && slices.Contains(parts[1:len(parts)-1], "subagents")
}

// lineReader returns the lines of a file and never holds a line over max.
type lineReader struct {
	src *bufio.Reader
	buf []byte
	max int
}

// next returns the next line without its end. tooLong marks a line that was dropped.
// The line is valid until the next call. The error is io.EOF after the last line.
func (r *lineReader) next() (line []byte, tooLong bool, err error) {
	r.buf = r.buf[:0]
	read := false
	for {
		chunk, err := r.src.ReadSlice('\n')
		read = read || len(chunk) > 0
		if !tooLong {
			r.buf = append(r.buf, bytes.TrimSuffix(chunk, []byte("\n"))...)
			if len(r.buf) > r.max {
				tooLong = true
				r.buf = r.buf[:0]
			}
		}
		switch {
		case errors.Is(err, bufio.ErrBufferFull):
			continue
		case err == nil, errors.Is(err, io.EOF) && read:
			return r.buf, tooLong, nil
		default:
			return nil, false, err
		}
	}
}

// entry is one line of a session file.
type entry struct {
	Type      string `json:"type"`
	Timestamp string `json:"timestamp"`
	Message   struct {
		Content json.RawMessage `json:"content"`
	} `json:"message"`
}

// block is one block of the content of a message.
type block struct {
	Type      string          `json:"type"`
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	ToolUseID string          `json:"tool_use_id"`
	IsError   bool            `json:"is_error"`
	Content   json.RawMessage `json:"content"`
	Text      string          `json:"text"`
}

// blocks decodes a content list. A content that is a string, is null or is missing has no
// blocks. ok is false for a list that does not decode.
//
// @modified-by T002
func blocks(content json.RawMessage) (list []block, ok bool) {
	if len(content) == 0 || content[0] != '[' {
		return nil, true
	}
	if json.Unmarshal(content, &list) != nil {
		return nil, false
	}
	return list, true
}

// callRef points to a call that waits for its answer.
type callRef struct{ period, index int }

// sessionReader collects the record of one file.
type sessionReader struct {
	periods [periodCount]span
	out     fileResult
	seen    map[string]bool    // tool_use IDs that were counted
	pending map[string]callRef // memortex calls without an answer
}

func readSession(root *os.Root, path string, periods [periodCount]span, reader *lineReader) fileResult {
	file, err := root.Open(path)
	if err != nil {
		return fileResult{failed: true}
	}
	defer func() { _ = file.Close() }() // read-only handle

	s := &sessionReader{periods: periods, seen: map[string]bool{}, pending: map[string]callRef{}}
	reader.src.Reset(file)
	for {
		line, tooLong, err := reader.next()
		switch {
		case errors.Is(err, io.EOF):
			return s.out
		case err != nil:
			return fileResult{failed: true}
		case tooLong:
			s.out.skippedLines++
		default:
			s.line(line)
		}
	}
}

// line handles one line. It decodes JSON only when the bytes show that the line can matter.
// The byte checks look for quoted values only, so the spacing of the JSON does not matter.
func (s *sessionReader) line(line []byte) {
	line = bytes.TrimSpace(line)
	if len(line) == 0 {
		return
	}
	// A cut line is found without a decode.
	if line[0] != '{' || line[len(line)-1] != '}' {
		s.out.skippedLines++
		return
	}
	if !bytes.Contains(line, []byte(`"assistant"`)) && !s.answers(line) {
		return
	}
	var e entry
	if err := json.Unmarshal(line, &e); err != nil {
		s.out.skippedLines++
		return
	}
	switch e.Type {
	case "assistant":
		s.assistant(e)
	case "user":
		s.user(e)
	}
}

// answers tells if the line can hold the answer of a waiting call.
func (s *sessionReader) answers(line []byte) bool {
	if len(s.pending) == 0 || !bytes.Contains(line, []byte(`"tool_result"`)) {
		return false
	}
	for id := range s.pending {
		if bytes.Contains(line, []byte(id)) {
			return true
		}
	}
	return false
}

// assistant counts the tool calls of a line. A bad content list skips the whole line.
//
// @modified-by T002
func (s *sessionReader) assistant(e entry) {
	// The list is decoded first: a bad line changes nothing but the count of skipped lines.
	content, ok := blocks(e.Message.Content)
	if !ok {
		s.out.skippedLines++
		return
	}
	if e.Timestamp == "" {
		return
	}
	at, err := time.Parse(time.RFC3339Nano, e.Timestamp)
	if err != nil {
		s.out.skippedLines++
		return
	}
	period := slices.IndexFunc(s.periods[:], func(p span) bool {
		return !at.Before(p.start) && at.Before(p.end)
	})
	if period >= 0 {
		s.out.session.periods[period].active = true
	}
	for _, b := range content {
		if b.Type != "tool_use" || b.ID == "" || s.seen[b.ID] {
			continue
		}
		s.seen[b.ID] = true
		if period < 0 {
			continue
		}
		record := &s.out.session.periods[period]
		record.toolCalls++
		tool, ok := strings.CutPrefix(b.Name, toolPrefix)
		if !ok {
			continue
		}
		s.pending[b.ID] = callRef{period: period, index: len(record.calls)}
		record.calls = append(record.calls, callRecord{tool: tool, position: record.toolCalls, read: readTools[tool]})
	}
}

// user reads the answers of waiting calls. A bad content list skips the whole line.
//
// @modified-by T002
func (s *sessionReader) user(e entry) {
	content, ok := blocks(e.Message.Content)
	if !ok {
		s.out.skippedLines++
		return
	}
	for _, b := range content {
		ref, ok := s.pending[b.ToolUseID]
		if b.Type != "tool_result" || !ok {
			continue
		}
		delete(s.pending, b.ToolUseID)
		call := &s.out.session.periods[ref.period].calls[ref.index]
		call.answered = true
		call.failed = b.IsError
		if !call.failed {
			parseAnswer(call, b.Content)
		}
	}
}

// answerTexts returns the texts of an answer: the string, or the text of each block.
// A list that does not decode has no texts: the answer is unreadable, and no line is skipped.
//
// @modified-by T002
func answerTexts(content json.RawMessage) []string {
	var text string
	if json.Unmarshal(content, &text) == nil {
		return []string{text}
	}
	var texts []string
	list, _ := blocks(content)
	for _, b := range list {
		if b.Text != "" {
			texts = append(texts, b.Text)
		}
	}
	return texts
}

// parseAnswer fills the card IDs or the project of a call, or marks the answer as unreadable.
// Other tools have nothing to parse.
func parseAnswer(call *callRecord, content json.RawMessage) {
	var parse func(*callRecord, []byte) bool
	switch call.tool {
	case toolSearch, toolSearchContext:
		parse = parseCards
	case toolFindSimilar:
		parse = parseGroups
	case toolGetDecisions:
		parse = parseDecisions
	default:
		return
	}
	for _, text := range answerTexts(content) {
		if parse(call, []byte(text)) {
			return
		}
	}
	call.unreadable = true
}

type card struct {
	ID int64 `json:"id"`
}

func parseCards(call *callRecord, data []byte) bool {
	var answer struct {
		Cards json.RawMessage `json:"cards"`
	}
	var cards []card
	if json.Unmarshal(data, &answer) != nil || json.Unmarshal(answer.Cards, &cards) != nil {
		return false
	}
	for _, c := range cards {
		call.cardIDs = append(call.cardIDs, c.ID)
	}
	return true
}

func parseGroups(call *callRecord, data []byte) bool {
	var answer struct {
		Groups json.RawMessage `json:"groups"`
	}
	var groups []struct {
		Cards []card `json:"cards"`
	}
	if json.Unmarshal(data, &answer) != nil || json.Unmarshal(answer.Groups, &groups) != nil {
		return false
	}
	for _, g := range groups {
		for _, c := range g.Cards {
			call.cardIDs = append(call.cardIDs, c.ID)
		}
	}
	return true
}

func parseDecisions(call *callRecord, data []byte) bool {
	var answer struct {
		Project *string         `json:"project"`
		Items   json.RawMessage `json:"items"`
	}
	if json.Unmarshal(data, &answer) != nil || answer.Project == nil || answer.Items == nil {
		return false
	}
	call.project = *answer.Project
	return true
}
