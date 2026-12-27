package codex

import (
	"encoding/json"
	"net/url"
	"strconv"
	"strings"

	"github.com/shod/memortex/internal/collector/claudecode"
)

// parser is the Codex line parser. It keeps the session state between the
// lines of one pass (research R5).
//
// @created-by T010
// @modified-by T011
type parser struct {
	sessionID  string
	cwd        string
	version    string
	originator string // session_meta.originator, for example "Codex Desktop"
	source     string // session_meta.source, for example "vscode"
	itemStream bool
}

var _ claudecode.LineParser = (*parser)(nil)

// clientMeta returns the client values for the item meta_json: originator and
// client_source. It returns nil when both are empty. The map is new for each
// call, so a later change of the parser state does not reach older events.
//
// @created-by T019
// @spec FR-001
func (p *parser) clientMeta() map[string]string {
	if p.originator == "" && p.source == "" {
		return nil
	}
	m := make(map[string]string, 2)
	if p.originator != "" {
		m["originator"] = p.originator
	}
	if p.source != "" {
		m["client_source"] = p.source
	}
	return m
}

// lineHead is the head of every line. The payload is not part of it: a large
// payload (for example a session_meta with long base_instructions) is never
// copied. Each line is decoded twice: first this head, then the payload fields
// that its type needs (contracts/codex-format.md "Line classes").
//
// @created-by T011
type lineHead struct {
	Type      string `json:"type"`
	Timestamp string `json:"timestamp"`
	Ordinal   *int64 `json:"ordinal"`
}

// metaLine decodes the payload of a session_meta line. Fields that are not
// listed (base_instructions and others) are skipped without a copy.
//
// @created-by T011
type metaLine struct {
	Payload struct {
		ID         string `json:"id"`
		Cwd        string `json:"cwd"`
		Originator string `json:"originator"`
		Source     string `json:"source"`
		CLIVersion string `json:"cli_version"`
	} `json:"payload"`
}

// contextLine decodes the payload of a turn_context line.
//
// @created-by T011
type contextLine struct {
	Payload struct {
		Cwd string `json:"cwd"`
	} `json:"payload"`
}

// eventLine decodes the payload head of an event_msg line. The item fields
// are the ones that update the parser state; the mapping of the whole item
// belongs to mapEvents.
//
// @created-by T011
type eventLine struct {
	Payload struct {
		Type string `json:"type"`
		Item struct {
			Type string `json:"type"`
			Cwd  string `json:"cwd"`
		} `json:"item"`
	} `json:"payload"`
}

// newParser returns a parser that starts from the stored seed values.
//
// @created-by T010
func newParser(seed claudecode.ParserSeed) *parser {
	return &parser{
		sessionID:  seed.SessionID,
		cwd:        seed.Cwd,
		version:    seed.Version,
		itemStream: seed.ItemStream,
	}
}

// Parse classifies one line and returns its events. It decodes the lineHead
// first and the payload only for the types that need it.
//
// @created-by T010
// @modified-by T011
func (p *parser) Parse(line []byte, start int64) ([]claudecode.Event, claudecode.LineKind) {
	var env lineHead
	if err := json.Unmarshal(line, &env); err != nil {
		return nil, claudecode.LineParseError
	}
	switch env.Type {
	case "":
		return nil, claudecode.LineUnrecognized
	case "session_meta":
		p.readMeta(line)
		return nil, claudecode.LineIgnored
	case "turn_context":
		p.readContext(line)
		return nil, claudecode.LineIgnored
	case "response_item", "world_state", "token_usage_record":
		return nil, claudecode.LineIgnored
	case "event_msg":
		return p.parseEventMsg(env, line, start)
	default:
		return nil, claudecode.LineUnrecognized
	}
}

// readMeta takes the session id, cwd, version and client from a session_meta
// line. A field that the line does not have keeps its value.
//
// @created-by T011
func (p *parser) readMeta(line []byte) {
	var m metaLine
	if json.Unmarshal(line, &m) != nil {
		return
	}
	setIf(&p.sessionID, m.Payload.ID)
	setIf(&p.cwd, m.Payload.Cwd)
	setIf(&p.version, m.Payload.CLIVersion)
	setIf(&p.originator, m.Payload.Originator)
	setIf(&p.source, m.Payload.Source)
}

// readContext takes the cwd from a turn_context line.
//
// @created-by T011
func (p *parser) readContext(line []byte) {
	var c contextLine
	if json.Unmarshal(line, &c) != nil {
		return
	}
	setIf(&p.cwd, c.Payload.Cwd)
}

// parseEventMsg classifies an event_msg line by its payload type. Types that
// give no events are ignored; unknown types are ignored too (contracts/
// codex-format.md).
//
// @created-by T011
func (p *parser) parseEventMsg(env lineHead, line []byte, start int64) ([]claudecode.Event, claudecode.LineKind) {
	var e eventLine
	if json.Unmarshal(line, &e) != nil {
		return nil, claudecode.LineParseError
	}
	switch e.Payload.Type {
	case "item_completed":
		p.itemStream = true
		if cwd := fileURIToPath(e.Payload.Item.Cwd); cwd != "" {
			p.cwd = cwd
		}
	case "user_message", "agent_message":
		if p.itemStream {
			return nil, claudecode.LineIgnored
		}
	case "exec_command_end", "patch_apply_end", "plan_update":
	default:
		return nil, claudecode.LineIgnored
	}
	return p.mapEvents(env, line, start), claudecode.LineOK
}

// lineID returns the id of the n-th event of a line (n starts at 1): o<ordinal>,
// or b<start> when the line has no ordinal. The second event gets "#2".
//
// @created-by T010
// @modified-by T011
func lineID(line []byte, start int64, n int) string {
	var env lineHead
	id := "b" + strconv.FormatInt(start, 10)
	if json.Unmarshal(line, &env) == nil && env.Ordinal != nil {
		id = "o" + strconv.FormatInt(*env.Ordinal, 10)
	}
	if n > 1 {
		id += "#" + strconv.Itoa(n)
	}
	return id
}

// fileURIToPath decodes the file:/// URI of a CommandExecution cwd to a local
// path. A drive path gets backslashes on every OS. A value that is not a file
// URI gives "".
//
// @created-by T011
func fileURIToPath(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "file" || u.Path == "" {
		return ""
	}
	path := u.Path
	if len(path) >= 3 && path[0] == '/' && path[2] == ':' && isLetter(path[1]) {
		return strings.ReplaceAll(path[1:], "/", `\`)
	}
	return path
}

// isLetter tells whether c is an ASCII letter.
//
// @created-by T011
func isLetter(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
}

// setIf copies v to dst when v is not empty.
//
// @created-by T011
func setIf(dst *string, v string) {
	if v != "" {
		*dst = v
	}
}
