package codexcli

import (
	"bytes"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"time"

	"github.com/shod/memortex/internal/carder"
)

// maxLineSize is the longest output line that readEvents decodes. A longer line
// comes from a broken command and is skipped.
//
// @created-by T006
const maxLineSize = 16 << 20

// limitRetry is the wait after a usage or rate limit; no reset time is parsed.
//
// @created-by T006
const limitRetry = time.Hour

// Fixed texts of the call errors.
//
// @created-by T006
const (
	authText     = "sign in to Codex: run codex login"
	schemaText   = "codex rejected the answer schema"
	noDetailText = "codex reported an error"
)

// The word lists of research R7. Each one is matched in lower case.
var (
	// authWords matches the words of a login error as separate words, so a number
	// or an id that holds "401" does not match.
	authWords = regexp.MustCompile(`\b(not logged in|codex login|log in|please login|sign in|unauthorized|401)\b`)
	// limitWords makes "try again in" a limit notice.
	limitWords = regexp.MustCompile(`(^|[^a-z])(limit(s|ed)?|quota|rate)($|[^a-z])`)
	// inputMarkers show that a message quotes the input of the call.
	inputMarkers = []string{"<stdin>", "</stdin>", "<meta>", "</meta>", "<content>", "</content>"}
)

// result is what the provider reads from the JSON lines of one codex call.
//
// @created-by T005
type result struct {
	answer    string // text of the last agent_message item; empty when none
	tokensIn  int    // usage.input_tokens of turn.completed; 0 when absent
	tokensOut int    // usage.output_tokens of turn.completed; 0 when absent
	errMsg    string // message of an error or turn.failed event; empty when none
	failed    bool   // an error or turn.failed event was seen: the call failed
}

// event holds the fields of one output line that the provider uses.
//
// @created-by T006
type event struct {
	Type    string `json:"type"`
	Message string `json:"message"`
	Error   struct {
		Message string `json:"message"`
	} `json:"error"`
	Item struct {
		Type string `json:"type"`
		Text string `json:"text"`
	} `json:"item"`
	Usage struct {
		InputTokens  int `json:"input_tokens"`
		OutputTokens int `json:"output_tokens"`
	} `json:"usage"`
}

// readEvents reads the output of the codex command. It ignores each line that
// it does not know.
//
// @created-by T005
// @modified-by T006
func readEvents(out []byte) result {
	var res result
	for line := range bytes.SplitSeq(out, []byte("\n")) {
		if len(line) > maxLineSize {
			continue
		}
		var ev event
		// A field with another type stays empty and the other fields are read, so
		// an error event of a changed shape still fails the call.
		var typeErr *json.UnmarshalTypeError
		if err := json.Unmarshal(line, &ev); err != nil && !errors.As(err, &typeErr) {
			continue
		}
		res.add(&ev)
	}
	return res
}

// add puts one event into the result.
//
// @created-by T006
func (r *result) add(ev *event) {
	switch ev.Type {
	case "item.completed":
		if ev.Item.Type == "agent_message" {
			r.answer = ev.Item.Text
		}
	case "turn.completed":
		r.tokensIn, r.tokensOut = ev.Usage.InputTokens, ev.Usage.OutputTokens
	case "error":
		r.fail(ev.Message)
	case "turn.failed":
		r.fail(ev.Error.Message)
	}
}

// fail marks the call as failed. An empty message keeps the earlier one.
//
// @created-by T006
func (r *result) fail(msg string) {
	r.failed = true
	if msg != "" {
		r.errMsg = msg
	}
}

// mapEventError turns the message of an error event into the error of the call:
// a *carder.LimitError, a *carder.CallError or, for a missing login, an error
// that wraps carder.ErrNotReady. The order of the checks is fixed.
//
// @created-by T005
// @modified-by T006
func mapEventError(msg string) error {
	lower := strings.ToLower(msg)
	switch {
	case carder.IsLimitText(msg) || (strings.Contains(lower, "try again in") && limitWords.MatchString(lower)):
		return &carder.LimitError{RetryAt: time.Now().Add(limitRetry)}
	case authWords.MatchString(lower):
		return carder.NotReady(authText)
	case containsAny(lower, "invalid schema", "invalid_json_schema"):
		return &carder.CallError{Kind: "schema", SafeMsg: schemaText}
	}
	return &carder.CallError{Kind: "provider", SafeMsg: providerText(msg)}
}

// providerText returns the redacted, cut message of the codex command when it
// has a safe shape: one line that quotes no input block (FR-014). Each other
// message gives a fixed text.
//
// @created-by T006
func providerText(msg string) string {
	trimmed := strings.TrimSpace(msg)
	if strings.ContainsAny(trimmed, "\r\n") || quotesInput(trimmed) {
		return noDetailText
	}
	if safe := carder.SafeText(trimmed); safe != "" {
		return safe
	}
	return noDetailText
}

// quotesInput reports whether s holds a marker of the input of the call.
//
// @created-by T011
func quotesInput(s string) bool {
	return containsAny(strings.ToLower(s), inputMarkers...)
}

// containsAny reports whether s holds one of the words.
//
// @created-by T006
func containsAny(s string, words ...string) bool {
	for _, w := range words {
		if strings.Contains(s, w) {
			return true
		}
	}
	return false
}
