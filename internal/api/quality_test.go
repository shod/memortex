package api

import (
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/pkg/apiproto"
)

// fakeQualityRebuilder counts the rebuild requests.
type fakeQualityRebuilder struct{ calls atomic.Int32 }

func (f *fakeQualityRebuilder) RequestRebuild() { f.calls.Add(1) }

// seedQuality seeds two cards in "alpha" and one in "beta".
func seedQuality(t *testing.T) *readEnv {
	t.Helper()
	e := newReadEnv(t)
	e.seed(t, plainCard("Alpha one", "First alpha note.", decisionAt), store.Item{}, "alpha")
	e.seed(t, plainCard("Alpha two", "Second alpha note.", billingAt), store.Item{}, "alpha")
	e.seed(t, plainCard("Beta one", "Only beta note.", errorFixAt), store.Item{}, "beta")

	return e
}

// getQuality sends GET /quality and decodes a 200 answer.
func (e *readEnv) getQuality(t *testing.T, query string) apiproto.QualityReport {
	t.Helper()
	path := "/quality"
	if query != "" {
		path += "?" + query
	}
	rec := e.get(t, path)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET %s = %d, want 200 (body %q)", path, rec.Code, rec.Body.String())
	}

	return decodeJSON[apiproto.QualityReport](t, rec)
}

// @created-by T014
// @spec FR-001
func TestQualityBeforeFirstBuildIsNever(t *testing.T) {
	r := seedQuality(t).getQuality(t, "")

	if r.Status != "never" {
		t.Errorf("status = %q, want never", r.Status)
	}
	if r.BuiltAt != nil {
		t.Errorf("built_at = %v, want omitted before the first build", r.BuiltAt)
	}
	if r.Total != 3 {
		t.Errorf("total = %d, want 3", r.Total)
	}
	if r.Thin != 0 || r.DupGroups != 0 || r.DupCards != 0 {
		t.Errorf("build counts = thin %d, dup groups %d, dup cards %d, want all 0", r.Thin, r.DupGroups, r.DupCards)
	}
	if r.Filter != (apiproto.QualityFilter{}) {
		t.Errorf("filter = %+v, want empty", r.Filter)
	}
	if r.Worst == nil || r.Groups == nil || r.ByOrigin == nil {
		t.Errorf("worst, groups and by_origin must be present, got %v, %v, %v", r.Worst, r.Groups, r.ByOrigin)
	}
}

// @created-by T014
// @spec FR-001
func TestQualityProjectFilter(t *testing.T) {
	e := seedQuality(t)

	alpha := e.getQuality(t, "project=alpha")
	if alpha.Filter.Project != "alpha" || alpha.Total != 2 {
		t.Errorf("project=alpha: filter %+v, total %d, want alpha and 2", alpha.Filter, alpha.Total)
	}
	unknown := e.getQuality(t, "project=nope")
	if unknown.Total != 0 || unknown.Filter.Project != "nope" {
		t.Errorf("unknown project: filter %+v, total %d, want nope and 0", unknown.Filter, unknown.Total)
	}
}

// @created-by T014
// @spec FR-001
func TestQualityNamespaceFilter(t *testing.T) {
	e := seedQuality(t)

	personal := e.getQuality(t, "namespace=personal")
	if personal.Filter.Namespace != "personal" || personal.Total != 3 {
		t.Errorf("namespace=personal: filter %+v, total %d, want personal and 3", personal.Filter, personal.Total)
	}
	other := e.getQuality(t, "namespace=work")
	if other.Total != 0 {
		t.Errorf("namespace=work: total %d, want 0", other.Total)
	}
	both := e.getQuality(t, "project=alpha&namespace=personal")
	if both.Total != 2 {
		t.Errorf("project and namespace: total %d, want 2", both.Total)
	}
}

// @created-by T014
// @spec FR-001
func TestQualityWithoutStoreIsUnavailable(t *testing.T) {
	h := New(Deps{}, testOptions()...).Handler()

	rec := do(t, h, http.MethodGet, "/quality")

	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503 (body %q)", rec.Code, rec.Body.String())
	}
}

// @created-by T014
// @spec FR-001
func TestQualityRebuildQueuesAndAnswers202(t *testing.T) {
	rb := &fakeQualityRebuilder{}
	h := New(Deps{Quality: rb}, testOptions()...).Handler()

	rec := doBody(t, h, http.MethodPost, "/quality/rebuild", nil)

	if rec.Code != http.StatusAccepted {
		t.Fatalf("status = %d, want 202 (body %q)", rec.Code, rec.Body.String())
	}
	if got := decodeJSON[apiproto.QualityRebuildAnswer](t, rec); !got.Queued {
		t.Errorf("queued = false, want true")
	}
	if n := rb.calls.Load(); n != 1 {
		t.Errorf("rebuild requests = %d, want 1", n)
	}
}

// @created-by T014
// @spec FR-001
func TestQualityRebuildWithoutRunnerIsUnavailable(t *testing.T) {
	h := New(Deps{}, testOptions()...).Handler()

	rec := doBody(t, h, http.MethodPost, "/quality/rebuild", nil)

	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503 (body %q)", rec.Code, rec.Body.String())
	}
}

// @created-by T014
// @spec FR-001
func TestStatusHasQualityObject(t *testing.T) {
	built := apiproto.Time{}
	st := goldenStatus()
	st.Quality = &apiproto.QualityStatus{Status: "ok", BuiltAt: &built, ThinPct: 7, DupGroups: 3, Unused: 12, Wrong: 2}

	rec := getStatus(t, fakeStatus{status: st})

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body %q)", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	for _, want := range []string{`"quality":{`, `"status":"ok"`, `"thin_pct":7`, `"dup_groups":3`, `"unused":12`, `"wrong":2`} {
		if !strings.Contains(body, want) {
			t.Errorf("body lacks %s: %s", want, body)
		}
	}
}
