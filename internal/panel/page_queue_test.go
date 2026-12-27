package panel

import (
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/shod/memortex/pkg/apiproto"
)

// Tests of the queue and cost page "/queue" and its live parts
// "/parts/queue-counts" and "/parts/cost" (spec US4 scenarios 5-6; FR-053;
// contracts/routes.md and live.md).
//
// The tests rely on this markup: the live part with the segment counts is the
// element with id="queue-counts"; the live part with the money numbers, the
// limits, the 30 day rows and the pause text is the element with id="cost".
// Each day row has one <meter> element. Its max attribute is the largest
// spend of the 30 days and its value attribute is the spend of that day. A
// <meter> carries the bar width without an inline style, because the policy
// "style-src 'self'" blocks the attribute style="width:..%".
//
// The "paused until" text does not come from the browser event: the event
// "budget.exhausted" has no fields, so the part "cost" reloads and reads the
// carder state and its resume_at time from GET /status.
//
// @created-by T031
// @spec FR-053, FR-054

// queueDays is the number of day rows on the page.
const queueDays = 30

// queueBackend returns a fake with distinct counts, 20 failed segments (newest
// first), 30 cost days (oldest first, every seventh day is zero) and a carder
// that is idle.
func queueBackend() *fakeBackend {
	fb := newFakeBackend()
	newest := time.Date(2026, 3, 10, 11, 0, 0, 0, time.UTC)
	failed := make([]apiproto.FailedSegment, 0, 20)
	for i := range 20 {
		failed = append(failed, apiproto.FailedSegment{
			SegmentID: int64(900 - i),
			Source:    fmt.Sprintf("src-%02d", i),
			ItemTitle: fmt.Sprintf("Item %02d", i),
			Attempts:  3,
			LastError: fmt.Sprintf("boom %02d: model refused", i),
			UpdatedAt: apiproto.Time{Time: newest.Add(-time.Duration(i) * time.Minute)},
		})
	}
	failed[0].LastError = "bad <b>json</b> from model"
	fb.OnQueue.V = apiproto.QueueSummary{
		Counts: apiproto.QueueCounts{Open: 11, Pending: 12, Processing: 3, Carded: 1234, Skipped: 55, Failed: 23},
		Failed: failed,
	}
	days := make([]apiproto.CostDay, 0, queueDays)
	first := time.Date(2026, 2, 9, 0, 0, 0, 0, time.UTC)
	for i := range queueDays {
		days = append(days, apiproto.CostDay{
			Day:   first.AddDate(0, 0, i).Format("2006-01-02"),
			USD:   float64(i%7) / 10,
			Cards: (i % 7) * 10,
		})
	}
	fb.OnCosts.V = apiproto.CostSummary{
		Today:  apiproto.CostDay{Day: "2026-03-10", USD: 0.25, Cards: 41},
		Month:  apiproto.CostMonth{FromDay: "2026-03-01", USD: 3.5, Cards: 410},
		Limits: apiproto.CostLimits{DailyUSD: 1.0, DailyCards: 205},
		Days:   days,
	}
	fb.OnStatus.V = apiproto.Status{State: "running", Carder: apiproto.CarderStatus{State: apiproto.CarderIdle}}
	return fb
}

// budgetPaused makes the fake report a carder that waits for the next day.
// The resume time 2026-03-11 00:00 UTC is 01:00 in the test zone (CET).
func budgetPaused(fb *fakeBackend) {
	resume := apiproto.Time{Time: time.Date(2026, 3, 11, 0, 0, 0, 0, time.UTC)}
	fb.OnStatus.V.Carder = apiproto.CarderStatus{State: apiproto.CarderPausedBudget, ResumeAt: &resume}
}

// getQueue logs in and sends GET path.
func getQueue(t *testing.T, fb *fakeBackend, path string) (int, string) {
	t.Helper()
	srv, client := newTestPanel(t, fb)
	login(t, srv, client)
	return getBody(t, srv, client, path)
}

// countRe matches a status label followed by its number, with tags between.
func countRe(label string, n int) string {
	return `(?is)\b` + label + `\b(?:<[^>]*>|\s|:)*\b` + strconv.Itoa(n) + `\b`
}

func TestQueueShowsCountsPerStatus(t *testing.T) {
	status, body := getQueue(t, queueBackend(), "/queue")
	if status != http.StatusOK {
		t.Fatalf("status = %d, want 200", status)
	}
	mustMatch(t, body,
		countRe("open", 11), countRe("pending", 12), countRe("processing", 3),
		countRe("carded", 1234), countRe("skipped", 55), countRe("failed", 23),
	)
}

func TestQueueShowsFailedSegments(t *testing.T) {
	_, body := getQueue(t, queueBackend(), "/queue")
	for i := range 20 {
		mustContain(t, body, fmt.Sprintf("src-%02d", i))
		if i > 0 {
			mustContain(t, body, fmt.Sprintf("boom %02d: model refused", i))
		}
	}
	// The newest failure is first. Times are local (CET): 11:00 UTC is 12:00.
	if a, b := strings.Index(body, "src-00"), strings.Index(body, "src-19"); a < 0 || b < 0 || a > b {
		t.Errorf("failed segments are not newest first: src-00 at %d, src-19 at %d", a, b)
	}
	mustContain(t, body, "2026-03-10 12:00", "2026-03-10 11:41")
}

func TestQueueEscapesErrorText(t *testing.T) {
	_, body := getQueue(t, queueBackend(), "/queue")
	if strings.Contains(body, "<b>json</b>") {
		t.Error("error text is not escaped")
	}
	mustContain(t, body, "bad &lt;b&gt;json&lt;/b&gt; from model")
}

func TestQueueNoFailedSegments(t *testing.T) {
	fb := queueBackend()
	fb.OnQueue.V.Failed = []apiproto.FailedSegment{}
	fb.OnQueue.V.Counts.Failed = 0
	status, body := getQueue(t, fb, "/queue")
	if status != http.StatusOK {
		t.Fatalf("status = %d, want 200", status)
	}
	mustMatch(t, body, countRe("failed", 0))
}

func TestQueueShowsSpendAndLimits(t *testing.T) {
	_, body := getQueue(t, queueBackend(), "/queue")
	// Today and month spend, and the daily USD limit.
	mustContain(t, body, "$0.25", "$3.50", "$1.00")
	// Today and month card counts, and the daily card limit.
	mustMatch(t, body, `\b41\b`, `\b410\b`, `\b205\b`)
}

// meterRe matches one <meter> tag.
var meterRe = regexp.MustCompile(`(?is)<meter\b[^>]*>`)

// meterAttr returns a numeric attribute of a tag.
func meterAttr(t *testing.T, tag, name string) float64 {
	t.Helper()
	m := regexp.MustCompile(`(?is)\b` + name + `="([^"]*)"`).FindStringSubmatch(tag)
	if m == nil {
		t.Fatalf("meter has no %s attribute: %s", name, tag)
	}
	v, err := strconv.ParseFloat(m[1], 64)
	if err != nil {
		t.Fatalf("meter %s = %q: %v", name, m[1], err)
	}
	return v
}

func TestQueueShowsThirtyDaysOldestFirst(t *testing.T) {
	fb := queueBackend()
	_, body := getQueue(t, fb, "/queue")
	prev := -1
	for _, d := range fb.OnCosts.V.Days {
		at := strings.LastIndex(body, d.Day)
		if at < 0 {
			t.Fatalf("day %s is not on the page", d.Day)
		}
		if at <= prev {
			t.Errorf("day %s is not after the day before it", d.Day)
		}
		prev = at
	}
}

func TestQueueBarsAreRelativeToLargestDay(t *testing.T) {
	fb := queueBackend()
	_, body := getQueue(t, fb, "/queue")
	tags := meterRe.FindAllString(body, -1)
	if len(tags) != queueDays {
		t.Fatalf("found %d <meter> bars, want %d (one per day)", len(tags), queueDays)
	}
	const largest = 0.6 // the largest day in queueBackend
	for i, tag := range tags {
		day := fb.OnCosts.V.Days[i]
		if got := meterAttr(t, tag, "max"); got < largest-1e-9 || got > largest+1e-9 {
			t.Errorf("day %s: max = %v, want the largest day %v", day.Day, got, largest)
		}
		if got := meterAttr(t, tag, "value"); got < day.USD-1e-9 || got > day.USD+1e-9 {
			t.Errorf("day %s: value = %v, want %v", day.Day, got, day.USD)
		}
	}
}

func TestQueueAllZeroDaysDoNotBreakBars(t *testing.T) {
	// With no spend the largest day is 0: the page must still show 30 bars.
	fb := queueBackend()
	for i := range fb.OnCosts.V.Days {
		fb.OnCosts.V.Days[i].USD, fb.OnCosts.V.Days[i].Cards = 0, 0
	}
	status, body := getQueue(t, fb, "/queue")
	if status != http.StatusOK {
		t.Fatalf("status = %d, want 200", status)
	}
	if n := len(meterRe.FindAllString(body, -1)); n != queueDays {
		t.Errorf("found %d <meter> bars, want %d", n, queueDays)
	}
}

func TestQueueUsesNoInlineStyle(t *testing.T) {
	// style-src 'self' blocks style="..." attributes and <style> blocks.
	for _, path := range []string{"/queue", "/parts/cost", "/parts/queue-counts"} {
		_, body := getQueue(t, queueBackend(), path)
		if body == "" || strings.Contains(body, "not implemented") {
			t.Errorf("%s has no content yet", path)
		}
		if regexp.MustCompile(`(?i)\sstyle\s*=|<style\b`).MatchString(body) {
			t.Errorf("%s uses inline style, which the CSP blocks", path)
		}
	}
}

func TestQueueShowsCarderPausedUntil(t *testing.T) {
	fb := queueBackend()
	budgetPaused(fb)
	for _, path := range []string{"/queue", "/parts/cost"} {
		status, body := getQueue(t, fb, path)
		if status != http.StatusOK {
			t.Fatalf("%s: status = %d, want 200", path, status)
		}
		mustMatch(t, body, `(?i)carder paused until 2026-03-11 01:00`)
	}
}

func TestQueueNoPauseTextWhenCarderIdle(t *testing.T) {
	for _, path := range []string{"/queue", "/parts/cost"} {
		status, body := getQueue(t, queueBackend(), path)
		if status != http.StatusOK {
			t.Fatalf("%s: status = %d, want 200", path, status)
		}
		if hasFold(body, "paused until") {
			t.Errorf("%s says the carder is paused while it is idle", path)
		}
	}
}

func TestQueueLivePartsReload(t *testing.T) {
	_, body := getQueue(t, queueBackend(), "/queue")
	counts := regexp.MustCompile(`(?is)<[^>]*\bid="queue-counts"[^>]*>`).FindString(body)
	cost := regexp.MustCompile(`(?is)<[^>]*\bid="cost"[^>]*>`).FindString(body)
	if counts == "" || cost == "" {
		t.Fatalf("live parts missing: queue-counts %q, cost %q", counts, cost)
	}
	mustContain(t, counts, `hx-get="/parts/queue-counts"`, "brain:sync.finished", "brain:segment.queued", "brain:reload")
	mustContain(t, cost, `hx-get="/parts/cost"`, "brain:budget.exhausted", "brain:reload")
}

func TestQueueParts(t *testing.T) {
	fb := queueBackend()
	status, body := getQueue(t, fb, "/parts/queue-counts")
	if status != http.StatusOK {
		t.Fatalf("queue-counts: status = %d, want 200", status)
	}
	mustMatch(t, body, countRe("pending", 12), countRe("carded", 1234))
	if strings.Contains(strings.ToLower(body), "<html") {
		t.Error("queue-counts is a full page, want a part")
	}

	status, body = getQueue(t, fb, "/parts/cost")
	if status != http.StatusOK {
		t.Fatalf("cost: status = %d, want 200", status)
	}
	mustContain(t, body, "$0.25", "$3.50", "$1.00")
	if n := len(meterRe.FindAllString(body, -1)); n != queueDays {
		t.Errorf("cost part has %d <meter> bars, want %d", n, queueDays)
	}
	if strings.Contains(strings.ToLower(body), "<html") {
		t.Error("cost is a full page, want a part")
	}
}

func TestQueueGolden(t *testing.T) {
	fb := queueBackend()
	budgetPaused(fb)
	status, body := getQueue(t, fb, "/queue")
	if status != http.StatusOK {
		t.Fatalf("status = %d, want 200", status)
	}
	golden(t, "queue", body)
}

// TestQueueRunningGolden renders the queue page while the carder is not paused.
func TestQueueRunningGolden(t *testing.T) {
	status, body := getQueue(t, queueBackend(), "/queue")
	if status != http.StatusOK {
		t.Fatalf("status = %d, want 200", status)
	}
	golden(t, "queue-running", body)
}

// queueSection returns the <section> with the given id from a page.
func queueSection(t *testing.T, body, id string) string {
	t.Helper()
	s := regexp.MustCompile(`(?is)<section id="` + id + `".*?</section>`).FindString(body)
	if s == "" {
		t.Fatalf("page has no section %q", id)
	}
	return s
}

func TestQueueMarksOnlyTheOldPart(t *testing.T) {
	// One view fails after a good read: only its part on /queue comes from
	// the cache and says so (FR-072).
	cases := []struct {
		name       string
		fail       func(*fakeBackend)
		stale, new string
	}{
		{"cost", func(fb *fakeBackend) {
			fb.OnCosts.Err = &apiproto.APIError{Code: "internal", Message: "boom"}
		}, "cost", "queue-counts"},
		{"queue", func(fb *fakeBackend) {
			fb.OnQueue.Err = &apiproto.APIError{Code: "internal", Message: "boom"}
		}, "queue-counts", "cost"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fb := queueBackend()
			srv, client := newTestPanel(t, fb)
			login(t, srv, client)
			if _, body := getBody(t, srv, client, "/queue"); strings.Contains(body, "possibly old") {
				t.Fatal("a fresh page is marked as old data")
			}

			tc.fail(fb)
			status, body := getBody(t, srv, client, "/queue")
			if status != http.StatusOK {
				t.Fatalf("status = %d, want 200", status)
			}
			mustContain(t, queueSection(t, body, tc.stale), "possibly old")
			if strings.Contains(queueSection(t, body, tc.new), "possibly old") {
				t.Errorf("part %q is marked as old data, but its read was fresh", tc.new)
			}
		})
	}
}

// costViewData loads the cost view of the fake and returns its data.
//
// @created-by T032
func costViewData(t *testing.T, fb *fakeBackend) costData {
	t.Helper()
	vs := newViews(fb, func() time.Time { return fixedNow })
	d, ok := vs.costView(t.Context()).Data.(costData)
	if !ok {
		t.Fatal("cost view data is not costData")
	}
	return d
}

// TestCostMaxDaySpend checks the largest daily spend, formatted with money.
//
// @created-by T032
// @spec FR-036
func TestCostMaxDaySpend(t *testing.T) {
	// The fake has day spends 0.0 to 0.6 (i%7 / 10), so the largest is $0.60.
	if got := costViewData(t, queueBackend()).MaxDaySpend; got != "$0.60" {
		t.Errorf("MaxDaySpend = %q, want %q", got, "$0.60")
	}
}

// TestCostMaxDaySpendAllZero checks the "$0.00" text when no day has spend.
//
// @created-by T032
// @spec FR-036
func TestCostMaxDaySpendAllZero(t *testing.T) {
	fb := queueBackend()
	for i := range fb.OnCosts.V.Days {
		fb.OnCosts.V.Days[i].USD = 0
	}
	if got := costViewData(t, fb).MaxDaySpend; got != "$0.00" {
		t.Errorf("MaxDaySpend = %q, want %q", got, "$0.00")
	}
}

// TestCostZeroDayRowsAreFaint checks the Zero flag of each day row.
//
// @created-by T032
// @spec FR-036
func TestCostZeroDayRowsAreFaint(t *testing.T) {
	fb := queueBackend()
	d := costViewData(t, fb)
	if len(d.DayRows) != queueDays {
		t.Fatalf("got %d day rows, want %d", len(d.DayRows), queueDays)
	}
	for i, day := range fb.OnCosts.V.Days {
		if want := day.USD == 0; d.DayRows[i].Zero != want {
			t.Errorf("day %s: Zero = %v, want %v", day.Day, d.DayRows[i].Zero, want)
		}
	}
}

// TestCostZeroTilesAreFaint checks the faint class on the rendered spend tiles
// of the part "cost": a zero value is faint, a non-zero value is not.
//
// @created-by T032
// @spec FR-036
func TestCostZeroTilesAreFaint(t *testing.T) {
	zero := queueBackend()
	zero.OnCosts.V.Today = apiproto.CostDay{Day: "2026-03-10"}
	zero.OnCosts.V.Month = apiproto.CostMonth{FromDay: "2026-03-01"}
	cases := []struct {
		name  string
		fb    *fakeBackend
		tiles []string // the value of each tile, in page order
		faint bool
	}{
		{"non-zero", queueBackend(), []string{"$0.25", "41", "$3.50"}, false},
		{"zero", zero, []string{"$0.00", "0", "$0.00"}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			status, body := getQueue(t, tc.fb, "/parts/cost")
			if status != http.StatusOK {
				t.Fatalf("status = %d, want 200", status)
			}
			for _, v := range tc.tiles {
				faint := strings.Contains(body, `<div class="tile-value faint">`+v+`</div>`)
				plain := strings.Contains(body, `<div class="tile-value">`+v+`</div>`)
				if tc.faint && !faint {
					t.Errorf("tile value %q is not faint", v)
				}
				if !tc.faint && (faint || !plain) {
					t.Errorf("tile value %q: faint = %v, plain = %v, want plain only", v, faint, plain)
				}
			}
		})
	}
}
