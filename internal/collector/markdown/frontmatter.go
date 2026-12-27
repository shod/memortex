package markdown

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/shod/memortex/internal/store"
)

// maxFrontmatterBytes is the largest frontmatter block that is parsed (R7).
const maxFrontmatterBytes = 64 * 1024

// maxFrontmatterDepth limits nesting (and alias expansion) while the YAML
// tree is converted to Go values.
const maxFrontmatterDepth = 64

// maxFrontmatterNodes limits the number of values produced while the YAML tree
// is converted. Every value counts, also each copy made through an alias, so a
// small "alias bomb" (each level lists the level before it many times) stops
// early. The depth limit alone does not bound the width.
//
// @modified-by phase-5-review
const maxFrontmatterNodes = 10000

// yamlErrorLine finds the line number in a yaml.v3 error text.
var yamlErrorLine = regexp.MustCompile(`line (\d+)`)

// Problem describes why a frontmatter block could not be used. Line and
// Column are 1-based positions in the file.
//
// @created-by T033
type Problem struct {
	Line    int
	Column  int
	Message string
}

// SplitFrontmatter splits a document into its frontmatter map and its body.
//
// A file whose first line is "---" (after an optional BOM) has frontmatter up
// to the next line that is "---" or "...". YAML types are kept; a date stays
// text. When the file has no block, the map is nil and the body is the whole
// file. When the block is not usable, the map is nil and the problem has a
// 1-based position in the whole file; the body is the text after the block, or
// the whole file when the block does not close.
//
// @created-by T033
// @modified-by T036
func SplitFrontmatter(raw string) (fm map[string]any, body string, problem *Problem) {
	text := strings.TrimPrefix(raw, utf8BOM)
	first, rest, _ := strings.Cut(text, "\n")
	if strings.TrimRight(first, " \t\r") != "---" {
		return nil, raw, nil
	}

	// Find the closing line; track the byte length of the block.
	blockEnd := -1
	bodyStart := 0
	pos := 0
	for pos <= len(rest) {
		line, _, more := strings.Cut(rest[pos:], "\n")
		next := pos + len(line)
		if more {
			next++
		}
		trimmed := strings.TrimRight(line, " \t\r")
		if trimmed == "---" || trimmed == "..." {
			blockEnd = pos
			bodyStart = next
			break
		}
		if !more {
			break
		}
		pos = next
	}
	if blockEnd < 0 {
		return nil, raw, &Problem{Line: 1, Column: 1, Message: "frontmatter block is not closed"}
	}

	block := rest[:blockEnd]
	body = rest[bodyStart:]
	if len(block) > maxFrontmatterBytes {
		return nil, body, &Problem{Line: 1, Column: 1, Message: "frontmatter block is larger than 64 KB"}
	}

	var root yaml.Node
	if err := yaml.Unmarshal([]byte(block), &root); err != nil {
		return nil, body, yamlProblem(err)
	}
	if root.Kind == 0 {
		return map[string]any{}, body, nil
	}
	doc := &root
	if doc.Kind == yaml.DocumentNode && len(doc.Content) > 0 {
		doc = doc.Content[0]
	}
	if doc.Kind != yaml.MappingNode {
		return nil, body, &Problem{
			Line:    doc.Line + 1,
			Column:  max(doc.Column, 1),
			Message: "frontmatter must be a key-value map",
		}
	}
	budget := maxFrontmatterNodes
	value, err := nodeValue(doc, 0, &budget)
	if err != nil {
		return nil, body, yamlProblem(err)
	}
	return value.(map[string]any), body, nil
}

// yamlProblem converts a parser error to a Problem. Block line 1 is file line
// 2, so the parsed line gets an offset of 1.
func yamlProblem(err error) *Problem {
	msg := strings.TrimPrefix(err.Error(), "yaml: ")
	line := 1
	if m := yamlErrorLine.FindStringSubmatch(msg); m != nil {
		if n, convErr := strconv.Atoi(m[1]); convErr == nil {
			line = n
		}
	}
	// yaml.v3 prints the context mark of "did not find expected ..." errors
	// as a 0-based line; every other error has a 1-based line.
	if strings.Contains(msg, "did not find expected") {
		line++
	}
	// Drop "line N: " and anything after a quote: the parser can quote text.
	if i := strings.Index(msg, ": "); i >= 0 && strings.HasPrefix(msg, "line ") {
		msg = msg[i+2:]
	}
	if i := strings.IndexAny(msg, "\"'`"); i >= 0 {
		msg = strings.TrimSpace(msg[:i])
	}
	if msg == "" {
		msg = "invalid YAML"
	}
	return &Problem{Line: line + 1, Column: 1, Message: msg}
}

// nodeValue converts a YAML node to Go values: map[string]any, []any and
// scalars. Timestamps stay text. budget is the number of values that may still
// be produced; every call, also one through an alias, uses one.
//
// @modified-by phase-5-review
func nodeValue(n *yaml.Node, depth int, budget *int) (any, error) {
	if depth > maxFrontmatterDepth {
		return nil, errors.New("yaml: line " + strconv.Itoa(n.Line) + ": nesting is too deep")
	}
	*budget--
	if *budget < 0 {
		return nil, errors.New("yaml: line " + strconv.Itoa(n.Line) + ": frontmatter is too large after alias expansion")
	}
	switch n.Kind {
	case yaml.AliasNode:
		return nodeValue(n.Alias, depth+1, budget)
	case yaml.MappingNode:
		out := make(map[string]any, len(n.Content)/2)
		for i := 0; i+1 < len(n.Content); i += 2 {
			v, err := nodeValue(n.Content[i+1], depth+1, budget)
			if err != nil {
				return nil, err
			}
			out[n.Content[i].Value] = v
		}
		return out, nil
	case yaml.SequenceNode:
		out := make([]any, 0, len(n.Content))
		for _, c := range n.Content {
			v, err := nodeValue(c, depth+1, budget)
			if err != nil {
				return nil, err
			}
			out = append(out, v)
		}
		return out, nil
	case yaml.ScalarNode:
		if n.Tag == "!!timestamp" {
			return n.Value, nil
		}
		var v any
		if err := n.Decode(&v); err != nil {
			return nil, err
		}
		return v, nil
	default:
		return nil, nil
	}
}

// warnFrontmatter is the warning kind for a file with a broken frontmatter block.
const warnFrontmatter = "md_frontmatter"

// maskValue masks every key and string value of a frontmatter tree, also inside
// lists and maps. Numbers, booleans and nil stay as they are. A string value is
// masked with its key (the nearest map key), so a rule that needs the key, such
// as env_secret for "password: x", fires like it does for the same line in a
// body.
//
// @created-by T037
// @modified-by phase-5-review
// @spec FR-029
func maskValue(v any, key string, mask func(string) string) any {
	switch t := v.(type) {
	case string:
		return maskField(key, t, mask)
	case []any:
		out := make([]any, len(t))
		for i, e := range t {
			out[i] = maskValue(e, key, mask)
		}

		return out
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, e := range t {
			out[mask(k)] = maskValue(e, k, mask)
		}

		return out
	default:
		return v
	}
}

// maskField masks a string value in the context of its key. It masks the line
// "<key>: <value>" like a body would be masked. When the masked line still
// starts with the masked key and ": ", the rest is the masked value. When the
// line changed in any other way, the whole value is replaced by a placeholder
// (fail closed). A last pass masks the value alone, to catch the rules that the
// "<key>: " prefix can hide.
//
// @created-by phase-5-review
// @spec FR-029
func maskField(key, value string, mask func(string) string) string {
	if key == "" {
		return mask(value)
	}

	line := key + ": " + value
	masked := mask(line)

	if masked == line {
		return mask(value)
	}

	if prefix := mask(key) + ": "; strings.HasPrefix(masked, prefix) {
		return mask(masked[len(prefix):])
	}

	return redactedPlaceholder
}

// redactedPlaceholder replaces a value when its masked form cannot be split from
// the key.
const redactedPlaceholder = "[REDACTED]"

// frontmatterMeta builds items.meta_json and the title of a file from its
// frontmatter. The title is empty when the frontmatter has no usable title. pos
// is "line:col" of a frontmatter problem, or empty.
//
// @created-by T037
// @modified-by phase-5-review
// @spec FR-034
func (c *Collector) frontmatterMeta(fm map[string]any, problem *Problem) (meta, title, pos string) {
	if problem != nil {
		pos = fmt.Sprintf("%d:%d", problem.Line, problem.Column)

		return encodeMeta(map[string]any{"frontmatter_error": pos}), "", pos
	}

	if fm == nil {
		return "{}", "", ""
	}

	masked, _ := maskValue(fm, "", c.mask).(map[string]any)
	if t, ok := masked["title"].(string); ok {
		title = strings.TrimSpace(t)
	}

	return encodeMeta(map[string]any{"frontmatter": masked}), title, ""
}

// encodeMeta encodes the meta map; an encoding error gives an empty object.
//
// @created-by T037
func encodeMeta(m map[string]any) string {
	raw, err := json.Marshal(m)
	if err != nil {
		return "{}"
	}

	return string(raw)
}

// markFrontmatterDirty tells that the running pass read, moved or dropped a
// file, so the md_frontmatter warning must be checked at the end of the pass.
//
// @created-by T037
func (c *Collector) markFrontmatterDirty() {
	c.mu.Lock()
	c.fmDirty = true
	c.mu.Unlock()
}

// syncFrontmatterWarning sets the md_frontmatter warning from the store: it
// raises it when an active file has a frontmatter error and clears it when none
// has. It runs on the first pass after start and on a pass that read, moved or
// dropped a file. The detail is "<masked path>:<line>:<col>" of the first file
// by path, plus "(+N more)".
//
// @created-by T037
// @spec FR-034
func (c *Collector) syncFrontmatterWarning(ctx context.Context) error {
	c.mu.Lock()
	need := c.fmDirty || !c.fmChecked
	c.mu.Unlock()

	if !need {
		return nil
	}

	found, err := c.opts.Store.FrontmatterErrors(ctx, c.opts.SourceID)
	if err != nil {
		return fmt.Errorf("markdown: list frontmatter errors: %w", err)
	}

	if len(found) > 0 {
		msg := c.mask(found[0])
		if len(found) > 1 {
			msg += fmt.Sprintf(" (+%d more)", len(found)-1)
		}

		err = c.opts.Store.RaiseWarning(ctx, store.SourceWarning{
			SourceID: c.opts.SourceID, Kind: warnFrontmatter, Message: msg, RaisedAt: c.now(),
		})
		if err != nil {
			return fmt.Errorf("markdown: raise %s warning: %w", warnFrontmatter, err)
		}
	} else if err := c.opts.Store.ClearWarning(ctx, c.opts.SourceID, warnFrontmatter); err != nil {
		return fmt.Errorf("markdown: clear %s warning: %w", warnFrontmatter, err)
	}

	c.mu.Lock()
	c.fmDirty, c.fmChecked = false, true
	c.mu.Unlock()

	return nil
}
