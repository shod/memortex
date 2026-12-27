package claudecode

import (
	"bytes"
	"encoding/json"
	"strings"
	"time"
)

// Block is one content block of a dialog line.
type Block struct {
	Kind      string
	Text      string
	ToolName  string
	ToolInput map[string]any
	ToolUseID string
	IsError   bool
	// Label is an optional short text for a tool call that has no known marker
	// shape. Claude Code blocks never set it.
	//
	// @created-by T008
	Label string
}

// Event is one parsed dialog line (research R14).
type Event struct {
	Type             string
	UUID             string
	SessionID        string
	Timestamp        time.Time
	Cwd              string
	GitBranch        string
	Version          string
	IsMeta           bool
	IsSidechain      bool
	IsCompactSummary bool
	Role             string
	Blocks           []Block
	// ItemStream is a sticky flag set by a dialect parser that has a second
	// event stream. The engine stores it as meta_json item_stream, like cwd
	// (research R3, FR-015a). The Claude Code parser never sets it.
	ItemStream bool
	// Meta holds extra item meta_json values from a dialect parser (for example
	// the Codex client). The engine stores each non-empty value once, like cwd,
	// and redacts it. The Claude Code parser never sets it. The engine reads the
	// map only; a parser may share one map between its events.
	//
	// @created-by T019
	// @spec FR-001, FR-026
	Meta map[string]string
}

// ignoredTypes lists the known line types the collector skips on purpose.
// They never count toward the format warning. Add new Claude Code types here.
var ignoredTypes = map[string]bool{
	"system":                true,
	"summary":               true,
	"file-history-snapshot": true,
	"queue-operation":       true,
	"progress":              true,
	"attachment":            true,

	// Service lines of Claude Code 2.1: request copies, cost, title, modes and
	// other metadata. The conversation is in the user and assistant lines.
	"api-request":        true,
	"api-request-blob":   true,
	"api-request-shape":  true,
	"cost-state":         true,
	"ai-title":           true,
	"last-prompt":        true,
	"mode":               true,
	"permission-mode":    true,
	"atis-latch":         true,
	"session-owner":      true,
	"tools-used":         true,
	"file-history-delta": true,
	"pr-link":            true,
}

// looseString and looseBool decode a JSON field and never fail: a value of
// another type becomes the zero value. One badly typed field must not turn a
// valid JSON line into a parse error (research R14).
type looseString string

func (s *looseString) UnmarshalJSON(b []byte) error {
	var v string
	if json.Unmarshal(b, &v) == nil {
		*s = looseString(v)
	}
	return nil
}

type looseBool bool

func (v *looseBool) UnmarshalJSON(b []byte) error {
	var x bool
	if json.Unmarshal(b, &x) == nil {
		*v = looseBool(x)
	}
	return nil
}

// rawHead holds the fields of a line that are small and are read in every case.
type rawHead struct {
	Type             json.RawMessage `json:"type"`
	UUID             looseString     `json:"uuid"`
	SessionID        looseString     `json:"sessionId"`
	Timestamp        looseString     `json:"timestamp"`
	Cwd              looseString     `json:"cwd"`
	GitBranch        looseString     `json:"gitBranch"`
	Version          looseString     `json:"version"`
	IsMeta           looseBool       `json:"isMeta"`
	IsSidechain      looseBool       `json:"isSidechain"`
	IsCompactSummary looseBool       `json:"isCompactSummary"`
}

// rawLine keeps message as raw bytes, so a message of a wrong type is a parse
// error of the message and not of the line (the slow path).
type rawLine struct {
	rawHead
	Message json.RawMessage `json:"message"`
}

// typedLine decodes message in the same pass as the head (the fast path of
// parseLine). The message and its content are not scanned again.
type typedLine struct {
	rawHead
	Message *rawMessage `json:"message"`
}

type rawMessage struct {
	Role    looseString     `json:"role"`
	Content json.RawMessage `json:"content"`
}

type rawBlock struct {
	Type      looseString     `json:"type"`
	Text      looseString     `json:"text"`
	Thinking  looseString     `json:"thinking"`
	ID        looseString     `json:"id"`
	Name      looseString     `json:"name"`
	Input     json.RawMessage `json:"input"`
	Content   any             `json:"content"`
	IsError   looseBool       `json:"is_error"`
	ToolUseID looseString     `json:"tool_use_id"`
}

// parseLine decodes one JSONL line. It never panics and never puts line
// content into an error. The Event is set only when the kind is LineOK.
//
// A line is first decoded with its message in one pass (research R4: a long
// open segment is parsed again on every change, so each pass over a large
// string costs time). When the message does not fit its type, the line is
// decoded again in the slow path, which has the exact rules for such lines.
//
// @created-by T046
func parseLine(line []byte) (Event, LineKind) {
	line = bytes.TrimSpace(line)
	if len(line) == 0 || line[0] != '{' {
		return Event{}, LineParseError
	}
	var tl typedLine
	if json.Unmarshal(line, &tl) == nil {
		return finishLine(tl.rawHead, tl.Message)
	}
	return parseLineSlow(line)
}

// parseLineSlow decodes a line whose message is kept as raw bytes. A message of
// a wrong type is a parse error only when the line is a user or assistant line.
//
// @created-by T046
func parseLineSlow(line []byte) (Event, LineKind) {
	var raw rawLine
	if err := json.Unmarshal(line, &raw); err != nil {
		return Event{}, LineParseError
	}
	var msg *rawMessage
	if !isNull(raw.Message) {
		msg = &rawMessage{}
		if err := json.Unmarshal(raw.Message, msg); err != nil {
			if ev, kind := finishLine(raw.rawHead, nil); kind != LineOK {
				return ev, kind
			}
			return Event{}, LineParseError
		}
	}
	return finishLine(raw.rawHead, msg)
}

// finishLine builds the Event from the decoded head and message. msg is nil
// when the line has no message.
//
// @created-by T046
func finishLine(raw rawHead, msg *rawMessage) (Event, LineKind) {
	var typ string
	if err := json.Unmarshal(raw.Type, &typ); err != nil || typ == "" {
		return Event{}, LineUnrecognized
	}
	if ignoredTypes[typ] {
		return Event{}, LineIgnored
	}
	if typ != "user" && typ != "assistant" {
		return Event{}, LineUnrecognized
	}
	ev := Event{
		Type:             typ,
		UUID:             string(raw.UUID),
		SessionID:        string(raw.SessionID),
		Cwd:              string(raw.Cwd),
		GitBranch:        string(raw.GitBranch),
		Version:          string(raw.Version),
		IsMeta:           bool(raw.IsMeta),
		IsSidechain:      bool(raw.IsSidechain),
		IsCompactSummary: bool(raw.IsCompactSummary),
	}
	if ts, err := time.Parse(time.RFC3339Nano, string(raw.Timestamp)); err == nil {
		ev.Timestamp = ts
	}
	if msg == nil {
		return ev, LineOK
	}
	ev.Role = string(msg.Role)
	blocks, ok := decodeContent(msg.Content)
	if !ok {
		return Event{}, LineParseError
	}
	ev.Blocks = blocks
	return ev, LineOK
}

func isNull(raw json.RawMessage) bool {
	t := bytes.TrimSpace(raw)
	return len(t) == 0 || bytes.Equal(t, []byte("null"))
}

// decodeContent reads message.content: a string or an array of blocks.
func decodeContent(raw json.RawMessage) ([]Block, bool) {
	if isNull(raw) {
		return nil, true
	}
	switch bytes.TrimSpace(raw)[0] {
	case '"':
		var s string
		if err := json.Unmarshal(raw, &s); err != nil {
			return nil, false
		}
		return []Block{{Kind: "text", Text: s}}, true
	case '[':
		var items []rawBlock
		if err := json.Unmarshal(raw, &items); err != nil {
			return nil, false
		}
		blocks := make([]Block, 0, len(items))
		for _, it := range items {
			if b, ok := convertBlock(it); ok {
				blocks = append(blocks, b)
			}
		}
		return blocks, true
	default:
		return nil, false
	}
}

// convertBlock maps a raw block to a Block. Unknown block types are skipped.
func convertBlock(it rawBlock) (Block, bool) {
	switch it.Type {
	case "text":
		return Block{Kind: "text", Text: string(it.Text)}, true
	case "thinking":
		return Block{Kind: "thinking", Text: string(it.Thinking)}, true
	case "tool_use":
		b := Block{Kind: "tool_use", ToolName: string(it.Name), ToolUseID: string(it.ID)}
		if !isNull(it.Input) {
			var in map[string]any
			if err := json.Unmarshal(it.Input, &in); err == nil {
				b.ToolInput = in
			}
		}
		return b, true
	case "tool_result":
		return Block{
			Kind:      "tool_result",
			Text:      resultText(it.Content),
			ToolUseID: string(it.ToolUseID),
			IsError:   bool(it.IsError),
		}, true
	default:
		return Block{}, false
	}
}

// resultText reads tool_result content: a string or an array of text blocks.
// The value is decoded together with its block, so a large result string is
// scanned once. Any other shape, or an array with an item that is not an
// object, gives an empty text.
//
// @modified-by T046
func resultText(content any) string {
	switch v := content.(type) {
	case string:
		return v
	case []any:
		parts := make([]string, 0, len(v))
		for _, item := range v {
			if item == nil {
				continue
			}
			obj, ok := item.(map[string]any)
			if !ok {
				return ""
			}
			if typ, _ := obj["type"].(string); typ == "text" {
				text, _ := obj["text"].(string)
				parts = append(parts, text)
			}
		}
		return strings.Join(parts, "\n")
	default:
		return ""
	}
}
