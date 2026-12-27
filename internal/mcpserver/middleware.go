package mcpserver

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// reportTimeout is the time limit of one failure report to the daemon.
const reportTimeout = 2 * time.Second

// daemonNotRunningPrefix starts the record_outcome text for a daemon that does
// not run. That failure goes to stderr only: the report could not be sent.
const daemonNotRunningPrefix = "the memortex daemon does not run"

// unknownToolText is the FR-050 text: the name and the sorted list of the
// registered tools.
//
// @created-by T055
// @spec FR-050
func (s *Server) unknownToolText(name string) string {
	return fmt.Sprintf("unknown tool %q; available tools: %s", name, strings.Join(s.toolNames, ", "))
}

// failureMiddleware handles tools/call. An unknown tool gives an isError
// result and not a protocol error. A failed call writes one stderr line and is
// reported to the daemon in a background goroutine; the answer never waits.
//
// @created-by T055
// @spec FR-050
// @spec FR-052
func (s *Server) failureMiddleware(next mcp.MethodHandler) mcp.MethodHandler {
	return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
		if method != "tools/call" {
			return next(ctx, method, req)
		}
		name := ""
		if ctr, ok := req.(*mcp.CallToolRequest); ok && ctr.Params != nil {
			name = ctr.Params.Name
		}
		if !s.knownTool(name) {
			text := s.unknownToolText(name)
			s.reportFailure(ctx, name, text)
			return errorResult(text), nil
		}
		res, err := next(ctx, method, req)
		text, failed := failureText(res, err)
		if failed {
			s.reportFailure(ctx, name, text)
		}
		return res, err
	}
}

// knownTool reports whether name is a registered tool.
//
// @created-by T055
func (s *Server) knownTool(name string) bool {
	for _, n := range s.toolNames {
		if n == name {
			return true
		}
	}
	return false
}

// failureText returns the error text of a failed call.
//
// @created-by T055
func failureText(res mcp.Result, err error) (string, bool) {
	if err != nil {
		return err.Error(), true
	}
	ctr, ok := res.(*mcp.CallToolResult)
	if !ok || ctr == nil || !ctr.IsError {
		return "", false
	}
	var b strings.Builder
	for _, c := range ctr.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			b.WriteString(tc.Text)
		}
	}
	return b.String(), true
}

// reportFailure writes the stderr line when the report cannot be sent, and
// sends the report in the background. It sends no arguments.
//
// @created-by T055
// @spec FR-052
func (s *Server) reportFailure(parent context.Context, tool, text string) {
	line := func() { _, _ = fmt.Fprintf(s.stderr, "mcp tool failed tool=%s error=%s\n", tool, text) }
	writes := tool == "record_outcome" || tool == "record_note"
	if s.daemon == nil || (writes && strings.HasPrefix(text, daemonNotRunningPrefix)) {
		line()
		return
	}
	f := Failure{Tool: tool, At: s.now(), Error: text}
	d := s.daemon
	go func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(parent), reportTimeout)
		defer cancel()
		if err := d.ReportFailure(ctx, f); err != nil {
			line()
		}
	}()
}

// usageMaxIDs is the most card ids that one usage post carries.
//
// @created-by T041
// @spec FR-025
const usageMaxIDs = 50

// usageChunks cuts ids into slices of at most usageMaxIDs, in order. It returns
// no slice for no ids.
//
// @created-by T041
// @modified-by T044
// @spec FR-025
func usageChunks(ids []int64) [][]int64 {
	var out [][]int64
	for len(ids) > 0 {
		n := min(len(ids), usageMaxIDs)
		out = append(out, ids[:n:n])
		ids = ids[n:]
	}
	return out
}

// usageMiddleware handles tools/call. After a successful call of a tool that
// shows cards it posts the card ids to the daemon in a background goroutine.
// The answer never waits, and a failed post is silent (FR-025).
//
// @created-by T044
// @spec FR-025
func (s *Server) usageMiddleware(next mcp.MethodHandler) mcp.MethodHandler {
	return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
		res, err := next(ctx, method, req)
		if method != "tools/call" || err != nil || s.daemon == nil {
			return res, err
		}
		ctr, ok := res.(*mcp.CallToolResult)
		ctr2, isReq := req.(*mcp.CallToolRequest)
		if !ok || ctr == nil || ctr.IsError || !isReq || ctr2.Params == nil {
			return res, err
		}
		returned, opened := usageIDs(ctr2.Params.Name, ctr.StructuredContent)
		s.reportUsage(ctx, ctr2.Params.Name, returned, opened)
		return res, err
	}
}

// reportUsage posts the ids in chunks of at most usageMaxIDs, one goroutine for
// all posts. Errors are ignored: usage is best effort.
//
// @created-by T044
// @spec FR-025
func (s *Server) reportUsage(parent context.Context, tool string, returned, opened []int64) {
	var reports []UsageReport
	for _, c := range usageChunks(returned) {
		reports = append(reports, UsageReport{Tool: tool, Returned: c})
	}
	for _, c := range usageChunks(opened) {
		reports = append(reports, UsageReport{Tool: tool, Opened: c})
	}
	if len(reports) == 0 {
		return
	}
	d := s.daemon
	go func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(parent), reportTimeout)
		defer cancel()
		for _, r := range reports {
			_ = d.ReportUsage(ctx, r)
		}
	}()
}

// usageIDs reads the card ids from the typed structured result of a tool. The
// first list is the returned ids (search-like tools), the second the opened
// ids (get_card). A tool without card ids gives none.
//
// @created-by T044
// @spec FR-025
func usageIDs(tool string, sc any) (returned, opened []int64) {
	// Usage is best effort: a bad result (for example a typed nil pointer)
	// gives no ids and never breaks the answer.
	defer func() {
		if recover() != nil {
			returned, opened = nil, nil
		}
	}()
	if raw, ok := sc.(json.RawMessage); ok {
		sc = decodeUsageResult(tool, raw)
	}
	switch v := sc.(type) {
	case SearchAnswer:
		return shortIDs(v.Cards), nil
	case *SearchAnswer:
		return shortIDs(v.Cards), nil
	case RecentAnswer:
		return shortIDs(v.Cards), nil
	case *RecentAnswer:
		return shortIDs(v.Cards), nil
	case DecisionsAnswer:
		return decisionIDs(v), nil
	case *DecisionsAnswer:
		return decisionIDs(*v), nil
	case SimilarAnswer:
		return similarIDs(v), nil
	case *SimilarAnswer:
		return similarIDs(*v), nil
	case ProjectSummaryAnswer:
		return summaryIDs(v), nil
	case *ProjectSummaryAnswer:
		return summaryIDs(*v), nil
	case FullCard:
		return nil, []int64{v.ID}
	case *FullCard:
		return nil, []int64{v.ID}
	}
	return nil, nil
}

// decodeUsageResult reads the raw structured result of a tool into its typed
// answer. The SDK stores the result of a typed tool as raw JSON. An unknown
// tool or bad JSON gives nil.
//
// @created-by T044
func decodeUsageResult(tool string, raw json.RawMessage) any {
	var v any
	switch tool {
	case "search", "search_context":
		v = &SearchAnswer{}
	case "recent":
		v = &RecentAnswer{}
	case "get_decisions":
		v = &DecisionsAnswer{}
	case "find_similar_features":
		v = &SimilarAnswer{}
	case "get_project_summary":
		v = &ProjectSummaryAnswer{}
	case "get_card":
		v = &FullCard{}
	default:
		return nil
	}
	if err := json.Unmarshal(raw, v); err != nil {
		return nil
	}
	return v
}

// shortIDs returns the ids of cards, without repeats.
//
// @created-by T044
func shortIDs(cards ...[]ShortCard) []int64 {
	var ids []int64
	seen := map[int64]bool{}
	for _, list := range cards {
		for _, c := range list {
			if c.ID != 0 && !seen[c.ID] {
				seen[c.ID] = true
				ids = append(ids, c.ID)
			}
		}
	}
	return ids
}

// decisionIDs returns the card ids of a get_decisions answer, without repeats.
//
// @created-by T044
func decisionIDs(a DecisionsAnswer) []int64 {
	var ids []int64
	seen := map[int64]bool{}
	for _, it := range a.Items {
		if it.CardID != 0 && !seen[it.CardID] {
			seen[it.CardID] = true
			ids = append(ids, it.CardID)
		}
	}
	return ids
}

// similarIDs returns the card ids of a find_similar_features answer.
//
// @created-by T044
func similarIDs(a SimilarAnswer) []int64 {
	lists := make([][]ShortCard, len(a.Groups))
	for i, g := range a.Groups {
		lists[i] = g.Cards
	}
	return shortIDs(lists...)
}

// summaryIDs returns the card ids of a get_project_summary answer.
//
// @created-by T044
func summaryIDs(a ProjectSummaryAnswer) []int64 {
	lists := [][]ShortCard{a.Agreements, a.LatestWork}
	if a.LastKnown != nil {
		lists = append(lists, []ShortCard{*a.LastKnown})
	}
	return shortIDs(lists...)
}
