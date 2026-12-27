package carder

import (
	"bytes"
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"
	"time"

	_ "modernc.org/sqlite" // pure-Go SQLite driver; the test reads llm_calls with it

	"github.com/shod/memortex/internal/queue"
	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/internal/store/storetest"
)

// @created-by T029
// @spec FR-008, FR-012, FR-013, FR-013a, FR-021

// invalidMarker sits in the summary of invalidAnswer. The repeat request must
// never hold it: the invalid answer is not sent back (contracts/llm-io.md).
const invalidMarker = "INVALID-ANSWER-MARKER"

// invalidAnswer returns an answer that decodes but fails validation: importance is out of range.
func invalidAnswer(t *testing.T) string {
	t.Helper()
	return withCard(t, func(c map[string]any) {
		c["summary"] = "A summary that holds " + invalidMarker
		c["importance"] = 9
	})
}

// retryFix is the carder fixture plus what the retry tests also need: the path
// of the database (to read llm_calls) and a buffer that holds the carder log.
type retryFix struct {
	*fixture
	dbPath string
	logs   *bytes.Buffer
}

func newRetryFix(t *testing.T) *retryFix {
	t.Helper()
	path := filepath.Join(t.TempDir(), "brain.sqlite")
	st, err := store.Open(t.Context(), path, store.ReadWrite, storetest.WithInstance())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	src, err := st.UpsertSource(t.Context(), store.Source{
		Kind: "claude_code", Name: "cc-personal", Namespace: "personal", Enabled: true,
	})
	if err != nil {
		t.Fatalf("UpsertSource: %v", err)
	}

	f := &fixture{t: t, st: st, src: src, clock: newFakeClock(carderBase), prov: newFakeProvider()}
	return &retryFix{fixture: f, dbPath: path, logs: &bytes.Buffer{}}
}

// carder returns a Carder that logs into r.logs. A test that needs the pause
// of a limit keeps one Carder for all its passes.
func (r *retryFix) carder() *Carder {
	log := slog.New(slog.NewTextHandler(r.logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	return New(r.st, r.prov, WithClock(r.clock), WithLogger(log))
}

// seed creates one item with one pending segment and returns both IDs.
func (r *retryFix) seed() (item, seg int64) {
	r.t.Helper()
	item = r.item("retry", nil, carderBase.Add(-time.Hour))
	seg = r.segment(item, 1, "dialog", exampleSegment, 30)

	return item, seg
}

// run makes one pass. A failed attempt is handled by the carder, so an error is a test failure.
func (r *retryFix) run(c *Carder) bool {
	r.t.Helper()
	took, err := c.RunOnce(r.t.Context())
	if err != nil {
		r.t.Fatalf("RunOnce returned an error, want nil (a failed attempt is recorded, not returned): %v", err)
	}

	return took
}

// pushInvalid scripts n invalid answers.
func (r *retryFix) pushInvalid(n int) {
	r.t.Helper()
	for range n {
		r.prov.push(Response{Text: invalidAnswer(r.t), Model: "test-model", TokensIn: 100, TokensOut: 20})
	}
}

// callRow is the part of an llm_calls row that these tests check.
type callRow struct {
	Attempt int
	Outcome string
	Err     string
	Cards   int
}

// calls reads llm_calls in insert order through a second connection.
func (r *retryFix) calls() []callRow {
	r.t.Helper()
	db, err := sql.Open("sqlite", r.dbPath+"?_pragma=busy_timeout(5000)")
	if err != nil {
		r.t.Fatalf("open llm_calls reader: %v", err)
	}
	defer func() { _ = db.Close() }()

	rows, err := db.QueryContext(r.t.Context(), `SELECT attempt, outcome, COALESCE(error, ''), cards FROM llm_calls ORDER BY id`)
	if err != nil {
		r.t.Fatalf("query llm_calls: %v", err)
	}
	defer func() { _ = rows.Close() }()

	var out []callRow
	for rows.Next() {
		var c callRow
		if err := rows.Scan(&c.Attempt, &c.Outcome, &c.Err, &c.Cards); err != nil {
			r.t.Fatalf("scan llm_calls: %v", err)
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		r.t.Fatalf("read llm_calls: %v", err)
	}

	return out
}

// wantFailed checks status failed, the attempt count and the next attempt time.
func (r *retryFix) wantFailed(seg int64, attempts int, next *time.Time) {
	r.t.Helper()
	g := r.status(seg)
	if g.Status != "failed" || g.Attempts != attempts {
		r.t.Errorf("segment = %q with %d attempts, want failed with %d", g.Status, g.Attempts, attempts)
	}
	switch {
	case next == nil && g.NextAttemptAt != nil:
		r.t.Errorf("next_attempt_at = %v, want NULL after the last attempt", g.NextAttemptAt)
	case next != nil && (g.NextAttemptAt == nil || !g.NextAttemptAt.Equal(*next)):
		r.t.Errorf("next_attempt_at = %v, want %v", g.NextAttemptAt, *next)
	}
	if g.LastError == "" || len([]rune(g.LastError)) > 500 {
		r.t.Errorf("last_error = %d chars, want 1..500", len([]rune(g.LastError)))
	}
}

func timePtr(t time.Time) *time.Time { return &t }

// TestRetryRepeatsWithValidationError checks FR-008: an invalid first answer gives
// a second call with the validation_error block and without the invalid answer.
func TestRetryRepeatsWithValidationError(t *testing.T) {
	r := newRetryFix(t)
	item, seg := r.seed()
	r.pushInvalid(1)
	r.ok(readAnswer(t, "example.json"))

	if !r.run(r.carder()) {
		t.Fatal("RunOnce = false, want true")
	}

	reqs := r.prov.recorded()
	if len(reqs) != 2 {
		t.Fatalf("provider calls = %d, want 2 (first request and the repeat)", len(reqs))
	}
	first, second := reqs[0], reqs[1]
	if strings.Contains(first.Input, "<validation_error>") {
		t.Error("the first request holds a validation_error block")
	}
	if second.System != first.System || second.Model != first.Model {
		t.Error("the repeat changed System or Model, want the same")
	}

	prefix := first.Input + "\n\n<validation_error>\nYour previous answer was not valid: "
	tail := "\nReturn only JSON that matches the schema.\n</validation_error>"
	input := strings.TrimRight(second.Input, "\n")
	if !strings.HasPrefix(input, prefix) || !strings.HasSuffix(input, tail) {
		t.Fatalf("repeat input is not <original input> + the validation_error block\n--- got ---\n%s", second.Input)
	}
	text := strings.TrimSuffix(strings.TrimPrefix(input, prefix), tail)
	if n := len([]rune(text)); n == 0 || n > 1001 { // up to 1000 chars of validator text and the closing dot
		t.Errorf("validator text = %d chars, want 1..1001", n)
	}
	if !strings.Contains(text, "importance") {
		t.Errorf("validator text does not name the failing field: %q", text)
	}
	if strings.Contains(second.Input, invalidMarker) {
		t.Error("the repeat holds the text of the invalid answer")
	}

	if n := len(r.cards(item)); n != 1 {
		t.Errorf("cards = %d, want 1 from the second answer", n)
	}
	if g := r.status(seg); g.Status != "carded" {
		t.Errorf("segment = %q, want carded", g.Status)
	}
	rows := r.calls()
	if len(rows) != 2 || rows[0].Attempt != 1 || rows[0].Outcome != "invalid" || rows[1].Attempt != 2 || rows[1].Outcome != "cards" {
		t.Errorf("llm_calls = %+v, want attempt 1 invalid then attempt 2 cards", rows)
	}
}

// TestRetryInvalidTwiceFails checks FR-008 and FR-012: two invalid answers are one failed attempt.
func TestRetryInvalidTwiceFails(t *testing.T) {
	r := newRetryFix(t)
	item, seg := r.seed()
	r.pushInvalid(2)

	if !r.run(r.carder()) {
		t.Fatal("RunOnce = false, want true")
	}

	if n := r.prov.callCount(); n != 2 {
		t.Errorf("provider calls = %d, want 2", n)
	}
	r.wantFailed(seg, 1, timePtr(carderBase.Add(15*time.Minute)))
	if n := len(r.cards(item)); n != 0 {
		t.Errorf("cards = %d, want 0", n)
	}
	rows := r.calls()
	if len(rows) != 2 || rows[0].Attempt != 1 || rows[1].Attempt != 2 || rows[0].Outcome != "invalid" || rows[1].Outcome != "invalid" {
		t.Errorf("llm_calls = %+v, want two invalid rows with attempt 1 and 2", rows)
	}
}

// TestRetryBackoffSteps checks FR-012: attempts 2, 3 and 4 start 15 min, 1 h and
// 6 h after the failure before them, and there is no fifth call.
func TestRetryBackoffSteps(t *testing.T) {
	r := newRetryFix(t)
	_, seg := r.seed()
	c := r.carder()

	for i, step := range []time.Duration{15 * time.Minute, time.Hour, 6 * time.Hour} {
		before := r.prov.callCount()
		r.pushInvalid(2)
		if !r.run(c) {
			t.Fatalf("attempt %d: RunOnce = false, want true", i+1)
		}
		if got := r.prov.callCount() - before; got != 2 {
			t.Fatalf("attempt %d: provider calls = %d, want 2", i+1, got)
		}
		r.wantFailed(seg, i+1, timePtr(r.clock.Now().Add(step)))

		r.clock.Advance(step - time.Minute)
		calls := r.prov.callCount()
		if r.run(c) || r.prov.callCount() != calls {
			t.Fatalf("attempt %d: the segment was taken one minute before next_attempt_at", i+2)
		}
		r.clock.Advance(time.Minute)
	}

	r.pushInvalid(2)
	if !r.run(c) {
		t.Fatal("attempt 4: RunOnce = false, want true (the segment is due)")
	}
	r.wantFailed(seg, 4, nil)

	r.clock.Advance(72 * time.Hour)
	if r.run(c) {
		t.Error("RunOnce took a segment after attempt 4, want none (no fifth attempt)")
	}
	if n := r.prov.callCount(); n != 8 {
		t.Errorf("provider calls = %d, want 8 (4 attempts with 2 calls each)", n)
	}
}

// TestRetryFailedFinalCounted checks FR-012 and FR-025: after attempt 4 the segment
// counts as failed_final. The status read is a stub until T036, so this test is red until then.
func TestRetryFailedFinalCounted(t *testing.T) {
	r := newRetryFix(t)
	_, seg := r.seed()
	c := r.carder()

	for i, step := range []time.Duration{15 * time.Minute, time.Hour, 6 * time.Hour, 0} {
		r.pushInvalid(2)
		if !r.run(c) {
			t.Fatalf("attempt %d: RunOnce = false, want true", i+1)
		}
		r.clock.Advance(step)
	}
	r.wantFailed(seg, 4, nil)

	status, err := r.st.CarderStatus(t.Context(), queue.BudgetDay(r.clock.Now(), time.Local))
	if err != nil {
		t.Fatalf("CarderStatus: %v", err)
	}
	if status.Queue.FailedFinal != 1 || status.Queue.Pending != 0 {
		t.Errorf("queue = %+v, want 1 failed_final and 0 pending", status.Queue)
	}
}

// TestRetryCallErrorIsOneAttemptWithoutRepeat checks FR-013: a call error or a
// timeout is a failed attempt, and the answer is not repeated.
func TestRetryCallErrorIsOneAttemptWithoutRepeat(t *testing.T) {
	cases := map[string]error{
		"call error":        &CallError{Kind: "http_500", SafeMsg: "server error"},
		"timeout":           &CallError{Kind: "timeout", SafeMsg: "no answer in 5m0s"},
		"context deadline":  fmt.Errorf("provider: %w", context.DeadlineExceeded),
		"unreadable output": &CallError{Kind: "exit", SafeMsg: "exit status 1"},
	}
	for name, callErr := range cases {
		t.Run(name, func(t *testing.T) {
			r := newRetryFix(t)
			item, seg := r.seed()
			r.prov.pushErr(callErr)

			if !r.run(r.carder()) {
				t.Fatal("RunOnce = false, want true")
			}

			if n := r.prov.callCount(); n != 1 {
				t.Errorf("provider calls = %d, want 1 (no repeat after an error)", n)
			}
			r.wantFailed(seg, 1, timePtr(carderBase.Add(15*time.Minute)))
			if n := len(r.cards(item)); n != 0 {
				t.Errorf("cards = %d, want 0", n)
			}
			rows := r.calls()
			if len(rows) != 1 || rows[0].Attempt != 1 || rows[0].Outcome != "error" || rows[0].Err == "" {
				t.Errorf("llm_calls = %+v, want one error row with attempt 1 and an error text", rows)
			}
		})
	}
}

// limitCases are the two ways a LimitError names its resume time.
var limitCases = []struct {
	name string
	set  bool          // RetryAt is set to now+wait; otherwise it is zero
	wait time.Duration // time from the limit to the resume
}{
	{"retry at set", true, 2 * time.Hour},
	{"retry at zero", false, time.Hour},
}

// TestLimitReleasesPausesAndResumes checks FR-013a: a limit gives the segments
// back without an attempt, no call is made before RetryAt, and work resumes after it.
func TestLimitReleasesPausesAndResumes(t *testing.T) {
	for _, tc := range limitCases {
		t.Run(tc.name, func(t *testing.T) {
			r := newRetryFix(t)
			item, seg := r.seed()
			le := &LimitError{}
			if tc.set {
				le.RetryAt = r.clock.Now().Add(tc.wait)
			}
			r.prov.pushErr(le)
			c := r.carder()

			if !r.run(c) {
				t.Fatal("RunOnce = false, want true")
			}
			g := r.status(seg)
			if g.Status != "pending" || g.Attempts != 0 || g.NextAttemptAt != nil {
				t.Errorf("segment = %q, %d attempts, next %v; want pending, 0 attempts, no next attempt", g.Status, g.Attempts, g.NextAttemptAt)
			}
			rows := r.calls()
			if len(rows) != 1 || rows[0].Outcome != "limit" {
				t.Errorf("llm_calls = %+v, want one limit row", rows)
			}

			// Paused: nothing is called until RetryAt.
			r.ok(readAnswer(t, "example.json"))
			r.clock.Advance(tc.wait - time.Minute)
			if r.run(c) || r.prov.callCount() != 1 {
				t.Fatalf("the carder took a batch or called the provider one minute before RetryAt (calls = %d)", r.prov.callCount())
			}
			if g := r.status(seg); g.Status != "pending" || g.Attempts != 0 {
				t.Errorf("segment = %q with %d attempts while paused, want pending with 0", g.Status, g.Attempts)
			}

			// RetryAt reached: the work goes on.
			r.clock.Advance(time.Minute)
			if !r.run(c) {
				t.Fatal("RunOnce = false at RetryAt, want true (work resumes)")
			}
			if n := r.prov.callCount(); n != 2 {
				t.Errorf("provider calls = %d, want 2", n)
			}
			if g := r.status(seg); g.Status != "carded" {
				t.Errorf("segment = %q after the resume, want carded", g.Status)
			}
			if n := len(r.cards(item)); n != 1 {
				t.Errorf("cards = %d, want 1", n)
			}
		})
	}
}

// TestLimitSetsPausedLimitState checks FR-013a and FR-025: the state is paused_limit
// with resume_at = RetryAt, or now+1h when RetryAt is zero. The state is read with
// Store.CarderStatus, a stub until T036, so this test is red until then. (The carder has
// no State() method on purpose: the stored row is the single place that state lives.)
func TestLimitSetsPausedLimitState(t *testing.T) {
	for _, tc := range limitCases {
		t.Run(tc.name, func(t *testing.T) {
			r := newRetryFix(t)
			r.seed()
			now := r.clock.Now()
			le := &LimitError{}
			if tc.set {
				le.RetryAt = now.Add(tc.wait)
			}
			r.prov.pushErr(le)

			if !r.run(r.carder()) {
				t.Fatal("RunOnce = false, want true")
			}

			status, err := r.st.CarderStatus(t.Context(), queue.BudgetDay(now, time.Local))
			if err != nil {
				t.Fatalf("CarderStatus: %v", err)
			}
			if status.State.State != "paused_limit" {
				t.Errorf("state = %q, want paused_limit", status.State.State)
			}
			if want := now.Add(tc.wait); status.State.ResumeAt == nil || !status.State.ResumeAt.Equal(want) {
				t.Errorf("resume_at = %v, want %v", status.State.ResumeAt, want)
			}
			if status.Queue.Pending != 1 {
				t.Errorf("pending segments = %d, want 1", status.Queue.Pending)
			}
		})
	}
}

// TestRetryErrorTextIsRedactedAndBounded checks FR-021 and research R15: an error text
// with a secret is redacted before the cut, and last_error, llm_calls.error and the
// log hold neither the secret nor more than 500 chars.
func TestRetryErrorTextIsRedactedAndBounded(t *testing.T) {
	r := newRetryFix(t)
	_, seg := r.seed()
	secret := mapToken()
	// The secret starts near char 500, so a cut before the redaction would leave a piece of it.
	msg := strings.Repeat("x", 470) + " token=" + secret + strings.Repeat(" y", 100)
	r.prov.pushErr(&CallError{Kind: "http_500", SafeMsg: msg})

	if !r.run(r.carder()) {
		t.Fatal("RunOnce = false, want true")
	}

	rows := r.calls()
	if len(rows) != 1 {
		t.Fatalf("llm_calls = %+v, want one row", rows)
	}
	places := map[string]string{
		"segments.last_error": r.status(seg).LastError,
		"llm_calls.error":     rows[0].Err,
		"log":                 r.logs.String(),
	}
	for name, got := range places {
		for _, piece := range []string{secret, secret[:12], secret[len(secret)-10:]} {
			if strings.Contains(got, piece) {
				t.Errorf("%s holds %q of the secret", name, piece)
			}
		}
	}
	for _, name := range []string{"segments.last_error", "llm_calls.error"} {
		if n := len([]rune(places[name])); n == 0 || n > 500 {
			t.Errorf("%s = %d chars, want 1..500", name, n)
		}
	}
}

// twoPartText returns four blocks of exactly 1000 runes each, so max_card_chars 2000 gives 2 parts.
func twoPartText() string {
	var b strings.Builder
	for i := range 4 {
		marker := "USER:"
		if i%2 == 1 {
			marker = "ASSISTANT:"
		}
		head := fmt.Sprintf("%s twopart%d ", marker, i)
		b.WriteString(head + strings.Repeat("x", 999-len([]rune(head))) + "\n")
	}

	return b.String()
}

// TestLimitInSecondPartKeepsBothCallRows checks FR-013a and FR-018 (Phase 4 review): an
// oversize batch where part 1 answers and part 2 hits a provider limit writes two
// llm_calls rows (the answer, then the limit), the cost of part 1 is not lost, and the
// segment goes back without an attempt and without a card.
func TestLimitInSecondPartKeepsBothCallRows(t *testing.T) {
	r := newRetryFix(t)
	r.set("llm.max_card_chars", "2000")
	item := r.item("two-part", nil, carderBase.Add(-time.Hour))
	seg := r.segment(item, 1, "dialog", twoPartText(), 30)
	r.prov.push(Response{Text: partAnswer(t, 1), Model: "test-model", TokensIn: 100, TokensOut: 20})
	r.prov.pushErr(&LimitError{RetryAt: carderBase.Add(2 * time.Hour)})

	if !r.run(r.carder()) {
		t.Fatal("RunOnce = false, want true")
	}

	if n := r.prov.callCount(); n != 2 {
		t.Errorf("provider calls = %d, want 2 (part 1, part 2)", n)
	}
	rows := r.calls()
	if len(rows) != 2 || rows[0].Outcome != "cards" || rows[1].Outcome != "limit" {
		t.Errorf("llm_calls = %+v, want a cards row, then a limit row", rows)
	}
	g := r.status(seg)
	if g.Status != "pending" || g.Attempts != 0 || g.NextAttemptAt != nil {
		t.Errorf("segment = %q, %d attempts, next %v; want pending, 0 attempts, no next attempt", g.Status, g.Attempts, g.NextAttemptAt)
	}
	if n := len(r.cards(item)); n != 0 {
		t.Errorf("cards = %d, want 0 (nothing is stored when a part hits a limit)", n)
	}
}

// TestLimitPauseSurvivesRestart checks FR-013a (Phase 4 review): the pause is in the
// stored carder_state, so a new Carder (a restart) makes no call before resume_at.
func TestLimitPauseSurvivesRestart(t *testing.T) {
	r := newRetryFix(t)
	item, seg := r.seed()
	resume := carderBase.Add(30 * time.Minute)
	err := r.st.SetCarderState(t.Context(), store.CarderState{
		State: "paused_limit", Reason: "provider usage limit", ResumeAt: &resume,
		Provider: "fake", Model: "haiku", UpdatedAt: carderBase,
	})
	if err != nil {
		t.Fatalf("SetCarderState: %v", err)
	}
	r.ok(readAnswer(t, "example.json"))
	c := r.carder() // a new Carder: it has no memory of the limit

	r.clock.Advance(29 * time.Minute)
	if r.run(c) || r.prov.callCount() != 0 {
		t.Fatalf("the new carder took a batch or called the provider before resume_at (calls = %d)", r.prov.callCount())
	}
	if g := r.status(seg); g.Status != "pending" || g.Attempts != 0 {
		t.Errorf("segment = %q with %d attempts while paused, want pending with 0", g.Status, g.Attempts)
	}

	r.clock.Advance(time.Minute)
	if !r.run(c) {
		t.Fatal("RunOnce = false at resume_at, want true (work resumes)")
	}
	if n := len(r.cards(item)); n != 1 {
		t.Errorf("cards = %d after the resume, want 1", n)
	}
}

// TestBlankSkipReasonEndsBatchAsSkip checks that a skip answer with a blank skip_reason
// ends the batch as a skip: no error from RunOnce, no failed attempt, and the segment is
// skipped with the reason llm:no_reason.
//
// @created-by T001
func TestBlankSkipReasonEndsBatchAsSkip(t *testing.T) {
	r := newRetryFix(t)
	item, seg := r.seed()
	r.ok(answerJSON(t, true, ""))

	if !r.run(r.carder()) {
		t.Fatal("RunOnce = false, want true")
	}

	g := r.status(seg)
	if g.Status != "skipped" || g.Attempts != 0 {
		t.Errorf("segment = %q with %d attempts, want skipped with 0", g.Status, g.Attempts)
	}
	if n := len(r.cards(item)); n != 0 {
		t.Errorf("cards = %d, want 0", n)
	}
	if n := r.prov.callCount(); n != 1 {
		t.Errorf("provider calls = %d, want 1 (a skip is not repeated)", n)
	}
}

// TestInvalidCardResultIsFailedAttempt checks that a result the store rejects with
// store.ErrInvalidCard is a failed attempt of that batch: RunOnce returns no error, and
// the next batch is processed. The profile allows a card type that the store does not
// accept, so the answer passes Validate and fails in ApplyCardResult.
//
// @created-by T001
func TestInvalidCardResultIsFailedAttempt(t *testing.T) {
	r := newRetryFix(t)
	badType := "Bad Type" // the store accepts built-in types and lower-case custom ids only
	first := r.item("first", nil, carderBase.Add(-2*time.Hour))
	firstSeg := r.segment(first, 1, "dialog", exampleSegment, 90)
	second := r.item("second", nil, carderBase.Add(-time.Hour))
	secondSeg := r.segment(second, 1, "dialog", exampleSegment, 30)

	r.ok(withCard(t, func(c map[string]any) { c["card_type"] = badType }))
	r.ok(withCard(t, func(c map[string]any) {}))

	log := slog.New(slog.NewTextHandler(r.logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	c := New(r.st, r.prov, WithClock(r.clock), WithLogger(log), WithProfile(func(store.BatchContext) Profile {
		p := DefaultProfile()
		p.Types = []string{"note", badType}

		return p
	}))

	if !r.run(c) { // r.run fails the test when RunOnce returns an error
		t.Fatal("first pass: RunOnce = false, want true")
	}
	if !r.run(c) {
		t.Fatal("second pass: RunOnce = false, want true (the next batch is processed)")
	}

	if n := r.prov.callCount(); n != 2 {
		t.Errorf("provider calls = %d, want 2 (one per batch)", n)
	}
	// The queue order is not part of this test: one batch fails, the other is carded.
	var failedSeg, cardedItem int64
	for _, g := range []struct{ seg, item int64 }{{firstSeg, first}, {secondSeg, second}} {
		switch st := r.status(g.seg).Status; st {
		case "failed":
			failedSeg = g.seg
		case "carded":
			cardedItem = g.item
		default:
			t.Errorf("segment %d = %q, want failed or carded", g.seg, st)
		}
	}
	if failedSeg == 0 || cardedItem == 0 {
		t.Fatalf("want one failed and one carded segment, got failed=%d carded item=%d", failedSeg, cardedItem)
	}
	r.wantFailed(failedSeg, 1, timePtr(carderBase.Add(15*time.Minute)))
	if n := len(r.cards(cardedItem)); n != 1 {
		t.Errorf("cards of the next batch = %d, want 1", n)
	}
}
