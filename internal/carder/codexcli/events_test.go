package codexcli

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/shod/memortex/internal/carder"
)

const (
	haikuMsg = "The 'haiku' model is not supported when using Codex with a ChatGPT account."
	limitMsg = "You've hit your usage limit. Try again in 3 hours."
	authMsg  = "Not logged in. Run codex login."
	// The message of the schema fixture is a JSON text inside the event.
	schemaMsg = `{"type":"error","error":{"message":"Invalid schema for response_format ` +
		`'codex_output_schema': In context=(), 'required' is required to be supplied and to be an array ` +
		`including every key in properties. Missing 'skip_reason'.","type":"invalid_request_error",` +
		`"param":"text.format.schema","code":"invalid_json_schema"},"status":400}`
)

func readFixture(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	return data
}

// jsonLine gives one output line of the codex command.
func jsonLine(t *testing.T, event map[string]any) string {
	t.Helper()
	data, err := json.Marshal(event)
	if err != nil {
		t.Fatalf("marshal event: %v", err)
	}
	return string(data) + "\n"
}

func answerLine(t *testing.T, text string) string {
	t.Helper()
	return jsonLine(t, map[string]any{
		"type": "item.completed",
		"item": map[string]any{"type": "agent_message", "text": text},
	})
}

func usageLine(t *testing.T, in, out int) string {
	t.Helper()
	return jsonLine(t, map[string]any{
		"type":  "turn.completed",
		"usage": map[string]any{"input_tokens": in, "output_tokens": out},
	})
}

func errorLine(t *testing.T, msg string) string {
	t.Helper()
	return jsonLine(t, map[string]any{"type": "error", "message": msg})
}

func failedLine(t *testing.T, msg string) string {
	t.Helper()
	return jsonLine(t, map[string]any{"type": "turn.failed", "error": map[string]any{"message": msg}})
}

// assertResult compares two results. It does not print a long answer.
func assertResult(t *testing.T, got, want result) {
	t.Helper()
	if got.answer != want.answer {
		t.Errorf("answer = %.120q (%d bytes), want %.120q (%d bytes)",
			got.answer, len(got.answer), want.answer, len(want.answer))
	}
	if got.tokensIn != want.tokensIn || got.tokensOut != want.tokensOut {
		t.Errorf("tokens = %d/%d, want %d/%d", got.tokensIn, got.tokensOut, want.tokensIn, want.tokensOut)
	}
	if got.failed != want.failed {
		t.Errorf("failed = %v, want %v", got.failed, want.failed)
	}
	if got.errMsg != want.errMsg {
		t.Errorf("errMsg = %q, want %q", got.errMsg, want.errMsg)
	}
}

// @created-by T005
func TestReadEventsAnswerFixtures(t *testing.T) {
	t.Parallel()
	tests := []struct {
		fixture string
		parts   []string // each must be in the answer
	}{
		{fixture: "ok.jsonl", parts: []string{`"project_hint":"demo-app"`}},
		{fixture: "ok_with_nulls.jsonl", parts: []string{`"skip_reason":null`, `"project_hint":null`}},
		{fixture: "warning_then_ok.jsonl", parts: []string{`"project_hint":"demo-app"`}},
		{fixture: "garbage_lines.jsonl", parts: []string{`"project_hint":"demo-app"`}},
	}
	for _, tt := range tests {
		t.Run(tt.fixture, func(t *testing.T) {
			t.Parallel()
			got := readEvents(readFixture(t, tt.fixture))

			if !strings.HasPrefix(got.answer, `{"skip":false,`) || !strings.HasSuffix(got.answer, `}]}`) ||
				!json.Valid([]byte(got.answer)) {
				t.Errorf("answer is not the whole card JSON: %q", got.answer)
			}
			for _, part := range tt.parts {
				if !strings.Contains(got.answer, part) {
					t.Errorf("answer does not hold %s: %q", part, got.answer)
				}
			}
			assertResult(t, got, result{answer: got.answer, tokensIn: 11941, tokensOut: 208})
		})
	}
}

// @created-by T005
func TestReadEventsNoAnswerFixtures(t *testing.T) {
	t.Parallel()
	tests := []struct {
		fixture string
		want    result
	}{
		{fixture: "empty.jsonl", want: result{tokensIn: 11941, tokensOut: 208}},
		{fixture: "limit.jsonl", want: result{failed: true, errMsg: limitMsg}},
		{fixture: "auth.jsonl", want: result{failed: true, errMsg: authMsg}},
		{fixture: "schema_error.jsonl", want: result{failed: true, errMsg: schemaMsg}},
		{fixture: "provider_error.jsonl", want: result{failed: true, errMsg: haikuMsg}},
	}
	for _, tt := range tests {
		t.Run(tt.fixture, func(t *testing.T) {
			t.Parallel()
			assertResult(t, readEvents(readFixture(t, tt.fixture)), tt.want)
		})
	}
}

// @created-by T005
func TestReadEvents(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("a", 2<<20)
	crlf := bytes.ReplaceAll(readFixture(t, "provider_error.jsonl"), []byte("\r\n"), []byte("\n"))
	crlf = bytes.ReplaceAll(crlf, []byte("\n"), []byte("\r\n"))

	tests := []struct {
		name string
		in   string
		want result
	}{
		{name: "no output", in: ""},
		{
			name: "the last agent message wins",
			in:   answerLine(t, "first") + answerLine(t, "second") + usageLine(t, 3, 4),
			want: result{answer: "second", tokensIn: 3, tokensOut: 4},
		},
		{
			name: "only an error line",
			in:   errorLine(t, haikuMsg),
			want: result{failed: true, errMsg: haikuMsg},
		},
		{
			name: "only a turn.failed line",
			in:   failedLine(t, haikuMsg),
			want: result{failed: true, errMsg: haikuMsg},
		},
		{
			name: "a long answer line",
			in:   answerLine(t, long) + usageLine(t, 3, 4),
			want: result{answer: long, tokensIn: 3, tokensOut: 4},
		},
		{
			name: "CRLF line ends",
			in:   string(crlf),
			want: result{failed: true, errMsg: haikuMsg},
		},
		{
			name: "no line end after the last line",
			in:   strings.TrimSuffix(answerLine(t, "answer")+usageLine(t, 3, 4), "\n"),
			want: result{answer: "answer", tokensIn: 3, tokensOut: 4},
		},
		{
			name: "turn.completed with no usage",
			in:   answerLine(t, "answer") + jsonLine(t, map[string]any{"type": "turn.completed"}),
			want: result{answer: "answer"},
		},
		{
			name: "turn.failed with no message",
			in:   jsonLine(t, map[string]any{"type": "turn.failed", "error": map[string]any{}}),
			want: result{failed: true},
		},
		{
			name: "turn.failed with no error object",
			in:   jsonLine(t, map[string]any{"type": "turn.failed"}),
			want: result{failed: true},
		},
		{
			name: "an error with a message of another type",
			in:   `{"type":"error","message":{"text":"boom"}}`,
			want: result{failed: true},
		},
		{
			name: "turn.failed with an error of another type",
			in:   `{"type":"turn.failed","error":"plain text"}`,
			want: result{failed: true},
		},
		{
			name: "token counts of another type",
			in: answerLine(t, "answer") +
				`{"type":"turn.completed","usage":{"input_tokens":"12","output_tokens":4}}`,
			want: result{answer: "answer", tokensOut: 4},
		},
		{
			name: "an empty turn.failed keeps the earlier message",
			in:   errorLine(t, haikuMsg) + jsonLine(t, map[string]any{"type": "turn.failed"}),
			want: result{failed: true, errMsg: haikuMsg},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assertResult(t, readEvents([]byte(tt.in)), tt.want)
		})
	}
}

// A line over the limit is skipped; the lines around it are still read.
//
// @created-by T006
func TestReadEventsSkipsTooLongLine(t *testing.T) {
	t.Parallel()
	tooLong := answerLine(t, strings.Repeat("a", maxLineSize))
	got := readEvents([]byte(answerLine(t, "before") + tooLong + usageLine(t, 3, 4)))

	assertResult(t, got, result{answer: "before", tokensIn: 3, tokensOut: 4})
}

// An error event fails the call, also when an answer came before it.
//
// @created-by T005
func TestReadEventsErrorAfterAnswer(t *testing.T) {
	t.Parallel()
	got := readEvents([]byte(answerLine(t, "answer") + errorLine(t, haikuMsg)))
	if !got.failed || got.errMsg != haikuMsg {
		t.Errorf("failed = %v, errMsg = %q, want a failure with %q", got.failed, got.errMsg, haikuMsg)
	}
}

// @created-by T005
func TestMapEventErrorLimit(t *testing.T) {
	t.Parallel()
	tests := []struct{ name, in string }{
		{name: "fixture message", in: limitMsg},
		{name: "usage limit", in: "Usage LIMIT for this plan"},
		{name: "rate limit", in: "Rate limit exceeded"},
		{name: "limit reached", in: "weekly limit reached"},
		{name: "hit your limit", in: "You have hit your limit"},
		{name: "try again in with a limit word", in: "Quota exceeded. Please Try Again In 20 minutes"},
		{name: "try again in with rate_limit", in: "rate_limit_exceeded, try again in 2s"},
		{name: "limit wins over login", in: "usage limit reached, run codex login to change the account"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			before := time.Now()
			err := mapEventError(tt.in)
			after := time.Now()

			var limit *carder.LimitError
			if !errors.As(err, &limit) {
				t.Fatalf("mapEventError(%q) = %v, want a *carder.LimitError", tt.in, err)
			}
			from, to := before.Add(time.Hour-time.Minute), after.Add(time.Hour+time.Minute)
			if limit.RetryAt.Before(from) || limit.RetryAt.After(to) {
				t.Errorf("RetryAt = %v, want about 1 hour from now", limit.RetryAt)
			}
		})
	}
}

func assertCallError(t *testing.T, err error, kind, msg string) {
	t.Helper()
	var call *carder.CallError
	if !errors.As(err, &call) {
		t.Fatalf("error = %v, want a *carder.CallError", err)
	}
	if call.Kind != kind {
		t.Errorf("Kind = %q, want %q", call.Kind, kind)
	}
	if call.SafeMsg != msg {
		t.Errorf("SafeMsg = %q, want %q", call.SafeMsg, msg)
	}
}

// assertNotReady checks a not-ready error with the exact safe reason.
//
// @spec 043-codex-cli-provider/FR-012
func assertNotReady(t *testing.T, err error, reason string) {
	t.Helper()
	if !errors.Is(err, carder.ErrNotReady) {
		t.Fatalf("error = %v, want one that wraps carder.ErrNotReady", err)
	}
	if want := "provider not ready: " + reason; err.Error() != want {
		t.Errorf("error = %q, want %q", err, want)
	}
}

// The groups have a fixed order: limit, auth, schema, provider.
//
// @created-by T005
func TestMapEventErrorCall(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, in, kind, msg string
	}{
		{name: "fixture auth message", in: authMsg, kind: "auth", msg: authText},
		{name: "not logged in", in: "You are NOT LOGGED IN", kind: "auth", msg: authText},
		{name: "login", in: "Please login again", kind: "auth", msg: authText},
		{name: "unauthorized", in: "Unauthorized", kind: "auth", msg: authText},
		{name: "401", in: "unexpected status 401", kind: "auth", msg: authText},
		{name: "auth wins over schema", in: "401: invalid schema", kind: "auth", msg: authText},
		{name: "fixture schema message", in: schemaMsg, kind: "schema", msg: schemaText},
		{name: "invalid schema", in: "Invalid Schema for response_format", kind: "schema", msg: schemaText},
		{name: "invalid_json_schema", in: "code: invalid_json_schema", kind: "schema", msg: schemaText},
		{name: "fixture provider message", in: haikuMsg, kind: "provider", msg: haikuMsg},
		{name: "trims the message", in: "  stream disconnected \n", kind: "provider", msg: "stream disconnected"},
		{name: "empty message", in: "", kind: "provider", msg: noDetailText},
		{name: "blank message", in: " \n ", kind: "provider", msg: noDetailText},
		{name: "please log in", in: "Please log in again", kind: "auth", msg: authText},
		{name: "sign in", in: "Sign in to continue", kind: "auth", msg: authText},
		{name: "codex login", in: "Run `codex login` first", kind: "auth", msg: authText},
		{
			name: "401 inside a number", in: "model produced 14010 tokens",
			kind: "provider", msg: "model produced 14010 tokens",
		},
		{name: "401 inside an id", in: "request id 7f4012ab", kind: "provider", msg: "request id 7f4012ab"},
		{
			name: "login page", in: "see the login page of demo-app",
			kind: "provider", msg: "see the login page of demo-app",
		},
		{
			name: "try again without a limit word", in: "unexpected status 503, please try again in a few seconds",
			kind: "provider", msg: "unexpected status 503, please try again in a few seconds",
		},
		{
			name: "limit word inside another word", in: "could not generate, try again in a minute",
			kind: "provider", msg: "could not generate, try again in a minute",
		},
		{
			name: "quotes the content block", in: "bad input: <content>secret session text</content>",
			kind: "provider", msg: noDetailText,
		},
		{name: "quotes a marker in another case", in: "near </STDIN> text", kind: "provider", msg: noDetailText},
		{name: "quotes the meta block", in: "near <meta> demo", kind: "provider", msg: noDetailText},
		{name: "more than one line", in: "failed:\nsecret session text", kind: "provider", msg: noDetailText},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if tt.kind == "auth" {
				assertNotReady(t, mapEventError(tt.in), tt.msg)
				return
			}
			assertCallError(t, mapEventError(tt.in), tt.kind, tt.msg)
		})
	}
}

// @created-by T005
func TestMapEventErrorSafeMsg(t *testing.T) {
	t.Parallel()
	// The secret is built at run time so that the secrets scanner does not
	// flag this file.
	secret := "ghp_" + strings.Repeat("a1B2c3D4e5F6", 3)

	tests := []struct {
		name    string
		in      string
		wantLen int // exact length in characters; not checked when 0
	}{
		{name: "masks a secret", in: "stream failed: " + secret},
		{name: "masks a secret at the cut", in: strings.Repeat("a b ", 122) + secret},
		{name: "cuts a long message", in: strings.Repeat("a b ", 300), wantLen: carder.MaxSafeMsg},
		{name: "cuts by characters", in: strings.Repeat("é ", 600), wantLen: carder.MaxSafeMsg},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			err := mapEventError(tt.in)

			var call *carder.CallError
			if !errors.As(err, &call) {
				t.Fatalf("error = %v, want a *carder.CallError", err)
			}
			if call.Kind != "provider" || call.SafeMsg == "" {
				t.Errorf("Kind = %q, SafeMsg = %q, want kind provider with a message", call.Kind, call.SafeMsg)
			}
			// A part of the secret must not stay after the cut either.
			if strings.Contains(err.Error(), secret[:8]) {
				t.Error("the message shows the secret")
			}
			if tt.wantLen != 0 && utf8.RuneCountInString(call.SafeMsg) != tt.wantLen {
				t.Errorf("SafeMsg length = %d, want %d", utf8.RuneCountInString(call.SafeMsg), tt.wantLen)
			}
		})
	}
}
