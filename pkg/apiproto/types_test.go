package apiproto

import (
	"encoding/json"
	"errors"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"
)

// jsonKeys marshals v and returns the top-level keys.
func jsonKeys(t *testing.T, v any) map[string]json.RawMessage {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	m := map[string]json.RawMessage{}
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func wantKeys(t *testing.T, v any, keys ...string) {
	t.Helper()
	m := jsonKeys(t, v)
	for _, k := range keys {
		if _, ok := m[k]; !ok {
			t.Errorf("%T: missing key %q in %v", v, k, m)
		}
	}
	if len(m) != len(keys) {
		t.Errorf("%T: got %d keys, want %d: %v", v, len(m), len(keys), m)
	}
}

func TestSnakeCaseFieldNames(t *testing.T) {
	end := Time{time.Now()}
	wantKeys(t, Status{LastSyncAt: &end}, "state", "version", "started_at", "pid", "cards_total",
		"queue", "carder", "paused", "api", "last_sync_at", "warnings", "mcp_failures")
	// @created-by T003
	wantKeys(t, Status{Info: &DaemonInfo{}}, "state", "version", "started_at", "pid", "cards_total",
		"queue", "carder", "paused", "api", "warnings", "mcp_failures", "info")
	wantKeys(t, DaemonInfo{SyncDir: "x"}, "config_path", "config_exists", "data_dir", "log_path",
		"token_path", "api_port", "instance_name", "sync_dir")
	wantKeys(t, DaemonInfo{}, "config_path", "config_exists", "data_dir", "log_path",
		"token_path", "api_port", "instance_name")
	wantKeys(t, CarderStatus{ResumeAt: &end}, "state", "resume_at", "today_cards", "today_usd")
	wantKeys(t, WarningDTO{}, "source", "kind", "message", "raised_at")
	wantKeys(t, ShortCard{}, "id", "title", "summary", "type", "project", "date")
	wantKeys(t, SearchHit{}, "id", "title", "summary", "type", "project", "date", "score", "bm25", "age_days")
	wantKeys(t, SearchAnswer{}, "query", "hits")
	wantKeys(t, CardPage{}, "cards", "next_cursor")
	wantKeys(t, FullCard{}, "id", "title", "summary", "type", "project", "date", "atoms", "keywords",
		"importance", "pinned", "entities", "related", "source", "origin")
	wantKeys(t, CardOrigin{}, "id", "name", "own")
	wantKeys(t, CardSource{}, "name", "record_kind", "external_id", "record_title", "path_or_url")
	wantKeys(t, Graph{}, "nodes", "edges")
	wantKeys(t, GraphNode{}, "id", "kind", "label", "type")
	wantKeys(t, GraphEdge{}, "from", "to", "kind")
	wantKeys(t, Source{}, "id", "name", "kind", "enabled", "interval_s", "warnings")
	wantKeys(t, SyncInfo{Error: "x", FinishedAt: &end}, "started_at", "finished_at", "status", "items_new",
		"segments_new", "cards_created", "parse_errors", "error")
	wantKeys(t, QueueSummary{}, "counts", "failed")
	wantKeys(t, QueueCounts{}, "open", "pending", "processing", "carded", "skipped", "failed")
	wantKeys(t, FailedSegment{}, "segment_id", "source", "item_title", "attempts", "last_error", "updated_at")
	wantKeys(t, CostSummary{}, "today", "month", "limits", "days")
	wantKeys(t, CostMonth{}, "from_day", "usd", "cards")
	wantKeys(t, CostLimits{}, "daily_usd", "daily_cards")
	wantKeys(t, Setting{Min: 0, Max: 1, Values: []any{"a"}}, "key", "type", "value", "default", "min", "max", "values", "label")
	wantKeys(t, ProjectList{}, "projects")
	wantKeys(t, SyncAnswer{}, "started", "busy", "paused")
	wantKeys(t, Event{Data: json.RawMessage(`{}`)}, "id", "name", "time", "data")
	wantKeys(t, ErrorBody{}, "error")
	wantKeys(t, APIError{Fields: []FieldProblem{{}}}, "code", "message", "fields")
	wantKeys(t, FieldProblem{}, "name", "problem")
}

func TestTimeIsRFC3339UTC(t *testing.T) {
	zone := time.FixedZone("x", 2*3600)
	in := Time{time.Date(2026, 11, 7, 11, 30, 12, 0, zone)}
	b, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := string(b), `"2026-11-07T09:30:12Z"`; got != want {
		t.Fatalf("got %s, want %s", got, want)
	}
	var out Time
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	if !out.Equal(in.Time) {
		t.Fatalf("round trip: got %v, want %v", out, in)
	}
	// An optional time is absent when nil, and keeps the form when set.
	m := jsonKeys(t, Status{StartedAt: in})
	if string(m["started_at"]) != `"2026-11-07T09:30:12Z"` {
		t.Fatalf("started_at = %s", m["started_at"])
	}
	if _, ok := m["last_sync_at"]; ok {
		t.Fatal("last_sync_at must be omitted when nil")
	}
}

func TestRoundTrip(t *testing.T) {
	at := Time{time.Date(2026, 11, 3, 10, 12, 0, 0, time.UTC)}
	in := SearchAnswer{Query: "q", Hits: []SearchHit{{
		ShortCard: ShortCard{ID: 412, Title: "t", Summary: "s", Type: "decision", Project: "acme-store", Date: at},
		Score:     7.91, BM25: -8.2, AgeDays: 4.1,
	}}}
	b, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	var out SearchAnswer
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(in, out) {
		t.Fatalf("round trip differs:\n in %+v\nout %+v", in, out)
	}

	full := FullCard{
		ShortCard: ShortCard{ID: 1, Date: at},
		Atoms:     []Atom{{Type: "cmd", Text: "go test"}},
		Keywords:  []string{"a", "b"},
		Entities:  []EntityRef{{Kind: "tool", Name: "sqlite"}},
		Related:   []ShortCard{{ID: 2, Date: at}},
		Source:    CardSource{Name: "claude-code", RecordKind: "session", ExternalID: "x", RecordTitle: "r", PathOrURL: "/p"},
	}
	b, err = json.Marshal(full)
	if err != nil {
		t.Fatal(err)
	}
	var full2 FullCard
	if err := json.Unmarshal(b, &full2); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(full, full2) {
		t.Fatalf("full card differs:\n in %+v\nout %+v", full, full2)
	}
}

// TestProjectListEmptyEncodesAsArray checks that an empty list is [] and not null.
//
// @created-by T004
// @spec FR-001
func TestProjectListEmptyEncodesAsArray(t *testing.T) {
	b, err := json.Marshal(ProjectList{Projects: []string{}})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := string(b), `{"projects":[]}`; got != want {
		t.Fatalf("got %s, want %s", got, want)
	}
}

func TestEventNames(t *testing.T) {
	got := []string{
		EventHello, EventSyncStarted, EventSyncFinished, EventSegmentQueued, EventCardCreated,
		EventBudgetExhausted, EventFormatWarning, EventRetentionWarning, EventDropped,
		EventFeedbackRecorded, EventQualityBuilt,
	}
	want := []string{
		"hello", "sync.started", "sync.finished", "segment.queued", "card.created",
		"budget.exhausted", "format.warning", "retention.warning", "dropped",
		"feedback.recorded", "quality.built",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestErrorCodesAndStatus(t *testing.T) {
	cases := map[string]int{
		CodeUnauthorized: 401, CodeForbiddenOrigin: 403, CodeMisdirectedHost: 421, CodeNotFound: 404,
		CodeMethodNotAllowed: 405, CodeBadRequest: 400, CodeInvalidSettings: 422, CodeTooLarge: 413,
		CodeTooManyStreams: 503, CodeUnavailable: 503, CodeInternal: 500, CodePaused: http.StatusConflict,
		CodeConflict: http.StatusConflict,
	}
	for code, want := range cases {
		if got := StatusFor(code); got != want {
			t.Errorf("%s: got %d, want %d", code, got, want)
		}
	}
	if StatusFor("nope") != 500 {
		t.Error("unknown code must give 500")
	}
}

func TestAPIErrorWireAndMessage(t *testing.T) {
	raw := `{"error":{"code":"invalid_settings","message":"some settings are not valid",` +
		`"fields":[{"name":"budget.daily_usd","problem":"out of range 0..1000"}]}}`
	var body ErrorBody
	if err := json.Unmarshal([]byte(raw), &body); err != nil {
		t.Fatal(err)
	}
	var err error = &body.Error
	var ae *APIError
	if !errors.As(err, &ae) || ae.HTTPStatus() != 422 {
		t.Fatalf("bad error: %v", err)
	}
	msg := err.Error()
	if !strings.Contains(msg, "invalid_settings") || !strings.Contains(msg, "budget.daily_usd") {
		t.Fatalf("message = %q", msg)
	}
	if strings.Contains(msg, "1000") {
		t.Fatalf("message must not carry problem text or values: %q", msg)
	}
	b, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != raw {
		t.Fatalf("got %s\nwant %s", b, raw)
	}
}

// TestStatusLogDir checks that Status.LogDir uses the log_dir key and is left out when empty.
//
// @created-by T023
// @spec FR-024
func TestStatusLogDir(t *testing.T) {
	m := jsonKeys(t, Status{LogDir: `C:\logs`})
	if string(m["log_dir"]) != `"C:\\logs"` {
		t.Fatalf("log_dir = %s", m["log_dir"])
	}
	if _, ok := jsonKeys(t, Status{})["log_dir"]; ok {
		t.Fatal("log_dir must be omitted when empty")
	}
	b, err := json.Marshal(Status{LogDir: "/var/log/brain"})
	if err != nil {
		t.Fatal(err)
	}
	var out Status
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	if out.LogDir != "/var/log/brain" {
		t.Fatalf("round trip LogDir = %q", out.LogDir)
	}
}

// TestOutcomeRoundTrip checks the outcome wire shapes (T040).
//
// @created-by T040
// @spec FR-041
func TestOutcomeRoundTrip(t *testing.T) {
	req := OutcomeRequest{
		Project:   "stargazer",
		Summary:   "Feature 031 done.",
		Decisions: []OutcomeDecision{{Text: "Use emulator", Reason: "no network"}},
		Rejected:  []OutcomeRejected{{Option: "mock by hand", Reason: "too much code"}},
		Problems:  []OutcomeProblem{{Problem: "flaky test", Fix: "fixed font"}},
		Tags:      []string{"module:auth"},
	}
	b, err := json.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	var got OutcomeRequest
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, req) {
		t.Fatalf("request round trip: got %+v, want %+v", got, req)
	}
	wantKeys(t, req, "project", "summary", "decisions", "rejected", "problems", "tags")

	ans := OutcomeAnswer{OutcomeCardID: 402, DecisionCardIDs: []int64{403, 404}, Duplicate: true}
	wantKeys(t, ans, "outcome_card_id", "decision_card_ids", "duplicate")
	ab, err := json.Marshal(ans)
	if err != nil {
		t.Fatal(err)
	}
	var gotAns OutcomeAnswer
	if err := json.Unmarshal(ab, &gotAns); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(gotAns, ans) {
		t.Fatalf("answer round trip: got %+v, want %+v", gotAns, ans)
	}
}

// TestOutcomePlainStrings checks that list items may be plain strings (T040).
//
// @created-by T040
// @spec FR-041
func TestOutcomePlainStrings(t *testing.T) {
	in := `{"project":"p","summary":"s","decisions":["d1",{"text":"d2","reason":"r"}],"rejected":["o1"],"problems":["p1"]}`
	var got OutcomeRequest
	if err := json.Unmarshal([]byte(in), &got); err != nil {
		t.Fatal(err)
	}
	want := OutcomeRequest{
		Project:   "p",
		Summary:   "s",
		Decisions: []OutcomeDecision{{Text: "d1"}, {Text: "d2", Reason: "r"}},
		Rejected:  []OutcomeRejected{{Option: "o1"}},
		Problems:  []OutcomeProblem{{Problem: "p1"}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

// TestCardOriginWire pins the wire form of the card origin (FR-017).
//
// @created-by T039
// @spec FR-017
func TestCardOriginWire(t *testing.T) {
	b, err := json.Marshal(CardOrigin{ID: "01J000000000000000000000C9", Name: "cloudpc", Own: false})
	if err != nil {
		t.Fatal(err)
	}
	const want = `{"id":"01J000000000000000000000C9","name":"cloudpc","own":false}`
	if string(b) != want {
		t.Errorf("origin JSON = %s, want %s", b, want)
	}
}

// TestExchangeResultWire pins the wire form of the POST /exchange answer (FR-020).
//
// @created-by T053
// @spec FR-020
func TestExchangeResultWire(t *testing.T) {
	res := ExchangeResult{
		Export:     ExchangeExport{Written: 3, Updated: 1, Removed: 0, Tombstones: 1},
		Import:     ExchangeImport{Imported: 50, Updated: 2, Deleted: 1, Unchanged: 940, Skipped: 4, Failed: 1},
		DurationMS: 1800,
		Warnings: []ExchangeWarning{{
			Folder: "cloudpc--01J000000000000000000000C9", Path: "cards/p/01J000000000000000000000CA.md",
			Kind: "partial", Message: "partial file, will retry",
		}},
	}
	b, err := json.Marshal(res)
	if err != nil {
		t.Fatal(err)
	}
	const want = `{"export":{"written":3,"updated":1,"removed":0,"tombstones":1,"filtered":0},` +
		`"import":{"imported":50,"updated":2,"deleted":1,"unchanged":940,"skipped":4,"failed":1},` +
		`"duration_ms":1800,` +
		`"warnings":[{"folder":"cloudpc--01J000000000000000000000C9","path":"cards/p/01J000000000000000000000CA.md",` +
		`"kind":"partial","message":"partial file, will retry"}]}`
	if string(b) != want {
		t.Errorf("result JSON =\n%s\nwant\n%s", b, want)
	}
	var back ExchangeResult
	if err := json.Unmarshal(b, &back); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(back, res) {
		t.Errorf("round trip: got %+v, want %+v", back, res)
	}
}

// TestExchangeStatusWire pins the exchange object of GET /status (FR-017).
//
// @created-by T053
// @spec FR-017
func TestExchangeStatusWire(t *testing.T) {
	at := Time{Time: time.Date(2026, 11, 13, 10, 15, 0, 0, time.UTC)}
	st := ExchangeStatus{
		Enabled:  true,
		Instance: &ExchangeInstance{ID: "01J000000000000000000000C1", Name: "home-pc"},
		LastRun: &ExchangeLastRun{
			FinishedAt: at, Status: "partial", Trigger: "timer",
			Export: ExchangeExport{Written: 3}, Import: ExchangeImport{Imported: 50},
		},
		Warnings: []ExchangeWarning{{Folder: "f", Path: "p", Kind: "partial", Message: "m", RaisedAt: &at}},
	}
	keys := jsonKeys(t, st)
	for _, k := range []string{"enabled", "instance", "last_run", "warnings"} {
		if _, ok := keys[k]; !ok {
			t.Errorf("status JSON has no key %q", k)
		}
	}
	if got := string(keys["warnings"]); !strings.Contains(got, `"raised_at":"2026-11-13T10:15:00Z"`) {
		t.Errorf("warnings = %s, want raised_at in UTC", got)
	}
	var run map[string]json.RawMessage
	if err := json.Unmarshal(keys["last_run"], &run); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"finished_at", "status", "trigger", "export", "import"} {
		if _, ok := run[k]; !ok {
			t.Errorf("last_run JSON has no key %q", k)
		}
	}
}

// TestExchangeStatusOffHasOnlyEnabled checks that an off exchange encodes as
// {"enabled":false} and nothing else (FR-017).
//
// @created-by T053
// @spec FR-017
func TestExchangeStatusOffHasOnlyEnabled(t *testing.T) {
	b, err := json.Marshal(ExchangeStatus{})
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != `{"enabled":false}` {
		t.Errorf("off status JSON = %s, want {\"enabled\":false}", b)
	}
}

// TestNoteJSONRoundTrip checks the wire names of NoteRequest and NoteAnswer, the
// round trip, and the example bodies of contracts/http-api.md.
//
// @created-by T007
// @spec FR-004
func TestNoteJSONRoundTrip(t *testing.T) {
	req := NoteRequest{
		Text: "We keep FTS5 only", Type: "decision", Reason: "out of scope",
		Project: "acme-store", Tags: []string{"module:search"},
	}
	keys := jsonKeys(t, req)
	for _, k := range []string{"text", "type", "reason", "project", "tags"} {
		if _, ok := keys[k]; !ok {
			t.Errorf("NoteRequest JSON has no key %q", k)
		}
	}
	b, _ := json.Marshal(req)
	var gotReq NoteRequest
	if err := json.Unmarshal(b, &gotReq); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(gotReq, req) {
		t.Errorf("request round trip = %+v, want %+v", gotReq, req)
	}

	ans := NoteAnswer{CardID: 512, Type: "decision", Project: "acme-store", Duplicate: true}
	akeys := jsonKeys(t, ans)
	for _, k := range []string{"card_id", "type", "project", "duplicate"} {
		if _, ok := akeys[k]; !ok {
			t.Errorf("NoteAnswer JSON has no key %q", k)
		}
	}
	b, _ = json.Marshal(ans)
	var gotAns NoteAnswer
	if err := json.Unmarshal(b, &gotAns); err != nil {
		t.Fatal(err)
	}
	if gotAns != ans {
		t.Errorf("answer round trip = %+v, want %+v", gotAns, ans)
	}

	example := `{"text":"We keep FTS5 only","type":"decision","reason":"vector search is out of scope (intent OOS-2)","project":"acme-store","tags":["module:search"]}`
	var ex NoteRequest
	if err := json.Unmarshal([]byte(example), &ex); err != nil {
		t.Fatal(err)
	}
	if ex.Text != "We keep FTS5 only" || ex.Type != "decision" || ex.Project != "acme-store" || len(ex.Tags) != 1 {
		t.Errorf("contract request decoded as %+v", ex)
	}
	var exAns NoteAnswer
	if err := json.Unmarshal([]byte(`{"card_id": 512, "type": "decision", "project": "acme-store", "duplicate": false}`), &exAns); err != nil {
		t.Fatal(err)
	}
	if exAns.CardID != 512 || exAns.Type != "decision" || exAns.Duplicate {
		t.Errorf("contract answer decoded as %+v", exAns)
	}
	// Optional request fields are left out when empty.
	b, _ = json.Marshal(NoteRequest{Text: "x"})
	if string(b) != `{"text":"x"}` {
		t.Errorf("minimal request JSON = %s", b)
	}
}

func TestFeedbackOmittedWhenNil(t *testing.T) {
	for _, v := range []any{ShortCard{}, SearchHit{}, FullCard{}} {
		if _, ok := jsonKeys(t, v)["feedback"]; ok {
			t.Errorf("%T: feedback present when nil", v)
		}
	}
	set := &Feedback{Useful: 1, Wrong: 3, MarkedWrong: true}
	for _, v := range []any{ShortCard{Feedback: set}, SearchHit{ShortCard: ShortCard{Feedback: set}}, FullCard{ShortCard: ShortCard{Feedback: set}}} {
		raw, ok := jsonKeys(t, v)["feedback"]
		if !ok {
			t.Fatalf("%T: feedback missing when set", v)
		}
		if string(raw) != `{"useful":1,"wrong":3,"marked_wrong":true}` {
			t.Errorf("%T: feedback = %s", v, raw)
		}
	}
}

func TestFeedbackContractWire(t *testing.T) {
	wantKeys(t, FeedbackRequest{CardID: 42, Verdict: "wrong", Reason: "r", Source: "agent", Client: "c"},
		"card_id", "verdict", "reason", "source", "client")
	wantKeys(t, FeedbackRequest{CardID: 42, Verdict: "useful", Source: "user"}, "card_id", "verdict", "source")
	wantKeys(t, FeedbackAnswer{}, "card_id", "duplicate", "useful", "wrong")
	wantKeys(t, UsageRequest{}, "tool", "returned", "opened")
	wantKeys(t, QualityRebuildAnswer{Queued: true}, "queued")
}

func TestQualityReportWire(t *testing.T) {
	all := []string{
		"status", "filter", "total", "not_checked", "thin", "dup_groups",
		"dup_cards", "unused", "useful", "wrong", "unused_days", "by_origin", "worst", "groups",
	}
	wantKeys(t, QualityReport{}, all...)
	now := Time{Time: time.Now()}
	wantKeys(t, QualityReport{BuiltAt: &now}, append([]string{"built_at"}, all...)...)
	wantKeys(t, QualityFilter{}, "project", "namespace")
	wantKeys(t, QualityCounts{}, "total")
	wantKeys(t, QualityCounts{Total: 1, Thin: 1, DupCards: 1, Unused: 1, Wrong: 1},
		"total", "thin", "dup_cards", "unused", "wrong")
	wantKeys(t, QualityWorstCard{}, "id", "title", "project", "type", "date", "origin", "reasons", "useful", "wrong")
	wantKeys(t, QualityDupGroup{}, "group", "score", "cards")
	wantKeys(t, QualityDupCard{}, "id", "title", "project", "type", "date")
	wantKeys(t, QualityDupCard{Supersedes: 9}, "id", "title", "project", "type", "date", "supersedes")
}

func TestStatusQualityField(t *testing.T) {
	if _, ok := jsonKeys(t, Status{})["quality"]; ok {
		t.Error("quality present when nil")
	}
	if _, ok := jsonKeys(t, Status{Quality: &QualityStatus{Status: "ok"}})["quality"]; !ok {
		t.Fatal("quality missing when set")
	}
	wantKeys(t, QualityStatus{}, "status", "thin_pct", "dup_groups", "unused", "wrong")
	// An old answer without the field still decodes.
	var st Status
	if err := json.Unmarshal([]byte(`{"state":"running"}`), &st); err != nil || st.Quality != nil {
		t.Errorf("old status decode: %v %+v", err, st.Quality)
	}
}

// @created-by T020
// @spec FR-009
func TestCollectorsOffWire(t *testing.T) {
	// With no switch off, the new fields are left out.
	for _, c := range []struct {
		v   any
		key string
	}{
		{Status{}, "collectors_off"},
		{SourceList{}, "collectors_off"},
		{Source{}, "disabled_by_config"},
	} {
		if _, ok := jsonKeys(t, c.v)[c.key]; ok {
			t.Errorf("%T: %q present when not set", c.v, c.key)
		}
	}

	off := []CollectorOff{{Kind: "codex", Sources: 1, Sessions: 12, Segments: 40, Cards: 31, Waiting: 3}}
	const want = `[{"kind":"codex","sources":1,"sessions":12,"segments":40,"cards":31,"waiting":3}]`
	for _, v := range []any{Status{CollectorsOff: off}, SourceList{CollectorsOff: off}} {
		if got := string(jsonKeys(t, v)["collectors_off"]); got != want {
			t.Errorf("%T: collectors_off = %s, want %s", v, got, want)
		}
	}
	// A kind with no source keeps its zero counts on the wire.
	wantKeys(t, CollectorOff{Kind: "cursor"}, "kind", "sources", "sessions", "segments", "cards", "waiting")
	if got := string(jsonKeys(t, Source{DisabledByConfig: true})["disabled_by_config"]); got != "true" {
		t.Errorf("disabled_by_config = %q, want true", got)
	}
}
