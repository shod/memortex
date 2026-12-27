package api

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/internal/store/storetest"
	"github.com/shod/memortex/pkg/apiproto"
)

// fakeSyncer is a Syncer that records its calls and returns fixed answers.
type fakeSyncer struct {
	mu      sync.Mutex
	started []string
	busy    []string
	off     []string
	err     error
	calls   []string
}

func (f *fakeSyncer) Sync(_ context.Context, source string) ([]string, []string, []string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, source)

	return f.started, f.busy, f.off, f.err
}

// callList returns a copy of the sources that Sync was called with.
func (f *fakeSyncer) callList() []string {
	f.mu.Lock()
	defer f.mu.Unlock()

	return slices.Clone(f.calls)
}

// fakePauser is a Pauser that keeps the flag in memory.
type fakePauser struct {
	mu     sync.Mutex
	paused bool
	err    error
	sets   []bool
}

func (f *fakePauser) Paused() bool {
	f.mu.Lock()
	defer f.mu.Unlock()

	return f.paused
}

func (f *fakePauser) SetPaused(_ context.Context, paused bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return f.err
	}
	f.paused = paused
	f.sets = append(f.sets, paused)

	return nil
}

// controlEnv is a server over a real store with a fake Syncer and Pauser, for the
// control endpoints /sync, /sync/pause, /sync/resume and /settings.
type controlEnv struct {
	st     *store.Store
	syncer *fakeSyncer
	pauser *fakePauser
	h      http.Handler
}

func newControlEnv(t *testing.T) *controlEnv {
	t.Helper()
	st, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "brain.sqlite"), store.ReadWrite, storetest.WithInstance())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	e := &controlEnv{st: st, syncer: &fakeSyncer{}, pauser: &fakePauser{}}
	// PATCH /settings writes through Deps.Settings (T057). The test uses the same
	// read-write store for the write and the read.
	e.h = New(Deps{Store: st, Settings: st, Syncer: e.syncer, Pauser: e.pauser}, testOptions()...).Handler()

	return e
}

// doBody sends one request with a body through the handler. A nil body means no body.
func doBody(t *testing.T, h http.Handler, method, path string, body io.Reader) *httptest.ResponseRecorder {
	t.Helper()
	if body == nil {
		body = http.NoBody
	}
	req := httptest.NewRequestWithContext(t.Context(), method, path, body)
	req.Host = testHost()
	req.Header.Set("Authorization", "Bearer "+mwToken(1))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	return rec
}

// send sends a request with a string body.
func (e *controlEnv) send(t *testing.T, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()

	return doBody(t, e.h, method, path, strings.NewReader(body))
}

// settingsOf decodes the answer of GET or PATCH /settings and fails unless it is 200.
func settingsOf(t *testing.T, rec *httptest.ResponseRecorder) map[string]apiproto.Setting {
	t.Helper()
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body %q)", rec.Code, rec.Body.String())
	}
	body := decodeJSON[struct {
		Settings []apiproto.Setting `json:"settings"`
	}](t, rec)
	out := make(map[string]apiproto.Setting, len(body.Settings))
	for _, s := range body.Settings {
		out[s.Key] = s
	}
	if len(out) != len(body.Settings) {
		t.Fatalf("settings hold a duplicate key: %d keys for %d entries", len(out), len(body.Settings))
	}

	return out
}

// wantErrorCode fails unless rec has the status and the error code.
func wantErrorCode(t *testing.T, rec *httptest.ResponseRecorder, status int, code string) apiproto.APIError {
	t.Helper()
	if rec.Code != status {
		t.Fatalf("status = %d, want %d (body %q)", rec.Code, status, rec.Body.String())
	}
	e := decodeError(t, rec)
	if e.Code != code {
		t.Fatalf("error code = %q, want %q", e.Code, code)
	}

	return e
}

// storedSetting reads one setting from the store.
func (e *controlEnv) storedSetting(t *testing.T, key string) (string, bool) {
	t.Helper()
	v, ok, err := e.st.GetSetting(t.Context(), key)
	if err != nil {
		t.Fatalf("GetSetting %s: %v", key, err)
	}

	return v, ok
}

// @created-by T048
// @spec FR-020
func TestSyncAllSourcesAnswers202(t *testing.T) {
	e := newControlEnv(t)
	e.syncer.started = []string{"claude-code"}
	e.syncer.busy = []string{"notes"}

	rec := e.send(t, http.MethodPost, "/sync", `{}`)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("status = %d, want 202 (body %q)", rec.Code, rec.Body.String())
	}
	got := decodeJSON[apiproto.SyncAnswer](t, rec)
	if !slices.Equal(got.Started, []string{"claude-code"}) || !slices.Equal(got.Busy, []string{"notes"}) || got.Paused {
		t.Fatalf("answer = %+v, want started [claude-code], busy [notes], paused false", got)
	}
	if calls := e.syncer.callList(); !slices.Equal(calls, []string{""}) {
		t.Fatalf("Sync calls = %q, want one call with an empty source (all sources)", calls)
	}
}

// @created-by T048
// @spec FR-020
func TestSyncOneSourcePassesName(t *testing.T) {
	e := newControlEnv(t)
	e.syncer.started = []string{"claude-code"}

	rec := e.send(t, http.MethodPost, "/sync", `{"source":"claude-code"}`)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("status = %d, want 202 (body %q)", rec.Code, rec.Body.String())
	}
	if calls := e.syncer.callList(); !slices.Equal(calls, []string{"claude-code"}) {
		t.Fatalf("Sync calls = %q, want [claude-code]", calls)
	}
}

// @created-by T048
// @spec FR-020
func TestSyncBusySourceIsListedNotStarted(t *testing.T) {
	e := newControlEnv(t)
	e.syncer.busy = []string{"claude-code"}

	rec := e.send(t, http.MethodPost, "/sync", `{"source":"claude-code"}`)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("status = %d, want 202 (body %q)", rec.Code, rec.Body.String())
	}
	got := decodeJSON[apiproto.SyncAnswer](t, rec)
	if len(got.Started) != 0 || !slices.Equal(got.Busy, []string{"claude-code"}) {
		t.Fatalf("answer = %+v, want no started and busy [claude-code]", got)
	}
}

// @created-by T048
// @spec FR-020
func TestSyncUnknownSourceIs404(t *testing.T) {
	e := newControlEnv(t)
	e.syncer.err = ErrUnknownSource

	rec := e.send(t, http.MethodPost, "/sync", `{"source":"x"}`)
	wantErrorCode(t, rec, http.StatusNotFound, apiproto.CodeNotFound)
	if strings.Contains(rec.Body.String(), `"x"`) {
		t.Errorf("the answer echoes the source name: %q", rec.Body.String())
	}
}

// @created-by T048
// @spec FR-021
func TestSyncWhilePausedIs409(t *testing.T) {
	e := newControlEnv(t)
	e.pauser.paused = true

	rec := e.send(t, http.MethodPost, "/sync", `{}`)
	wantErrorCode(t, rec, http.StatusConflict, apiproto.CodePaused)
	if calls := e.syncer.callList(); len(calls) != 0 {
		t.Errorf("Sync was called %d times while paused, want 0", len(calls))
	}
}

// @created-by T048
// @spec FR-021
func TestSyncPauseRaceFromSyncerIs409(t *testing.T) {
	e := newControlEnv(t)
	e.syncer.err = ErrPaused

	rec := e.send(t, http.MethodPost, "/sync", `{}`)
	wantErrorCode(t, rec, http.StatusConflict, apiproto.CodePaused)
}

// @created-by T048
// @spec FR-020
func TestSyncOtherSyncerErrorIs500(t *testing.T) {
	e := newControlEnv(t)
	e.syncer.err = errors.New("disk is on fire /secret/path")

	rec := e.send(t, http.MethodPost, "/sync", `{}`)
	wantErrorCode(t, rec, http.StatusInternalServerError, apiproto.CodeInternal)
	if strings.Contains(rec.Body.String(), "secret") {
		t.Errorf("the answer leaks the error text: %q", rec.Body.String())
	}
}

// @created-by T048
// @spec FR-024
func TestSyncBadBodyIs400(t *testing.T) {
	for name, body := range map[string]string{
		"not json":      `{"source":`,
		"not an object": `["claude-code"]`,
		"wrong type":    `{"source":5}`,
	} {
		t.Run(name, func(t *testing.T) {
			e := newControlEnv(t)
			rec := e.send(t, http.MethodPost, "/sync", body)
			wantErrorCode(t, rec, http.StatusBadRequest, apiproto.CodeBadRequest)
			if calls := e.syncer.callList(); len(calls) != 0 {
				t.Errorf("Sync was called %d times for a bad body, want 0", len(calls))
			}
		})
	}
}

// @created-by T048
// @spec FR-024
func TestSyncGetIs405(t *testing.T) {
	e := newControlEnv(t)

	rec := doBody(t, e.h, http.MethodGet, "/sync", nil)
	wantErrorCode(t, rec, http.StatusMethodNotAllowed, apiproto.CodeMethodNotAllowed)
	if allow := rec.Header().Get("Allow"); !strings.Contains(allow, http.MethodPost) {
		t.Errorf("Allow = %q, want it to name POST", allow)
	}
}

// @created-by T048
// @spec FR-021
func TestPauseAndResume(t *testing.T) {
	e := newControlEnv(t)

	rec := e.send(t, http.MethodPost, "/sync/pause", ``)
	if rec.Code != http.StatusOK {
		t.Fatalf("pause: status = %d, want 200 (body %q)", rec.Code, rec.Body.String())
	}
	if got := decodeJSON[apiproto.SyncAnswer](t, rec); !got.Paused {
		t.Fatalf("pause answer = %+v, want paused true", got)
	}
	if !e.pauser.Paused() {
		t.Fatal("Pauser.Paused() = false after pause, want true")
	}

	rec = e.send(t, http.MethodPost, "/sync/resume", ``)
	if rec.Code != http.StatusOK {
		t.Fatalf("resume: status = %d, want 200 (body %q)", rec.Code, rec.Body.String())
	}
	if got := decodeJSON[apiproto.SyncAnswer](t, rec); got.Paused {
		t.Fatalf("resume answer = %+v, want paused false", got)
	}
	if e.pauser.Paused() {
		t.Fatal("Pauser.Paused() = true after resume, want false")
	}
	if want := []bool{true, false}; !slices.Equal(e.pauser.sets, want) {
		t.Fatalf("SetPaused calls = %v, want %v", e.pauser.sets, want)
	}
}

// @created-by T048
// @spec FR-021
func TestPauseIsIdempotent(t *testing.T) {
	e := newControlEnv(t)
	e.pauser.paused = true

	rec := e.send(t, http.MethodPost, "/sync/pause", ``)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body %q)", rec.Code, rec.Body.String())
	}
	if got := decodeJSON[apiproto.SyncAnswer](t, rec); !got.Paused {
		t.Fatalf("answer = %+v, want paused true", got)
	}
}

// @created-by T048
// @spec FR-021
func TestPauseStoreFailureIs500(t *testing.T) {
	e := newControlEnv(t)
	e.pauser.err = errors.New("write failed /secret/path")

	rec := e.send(t, http.MethodPost, "/sync/pause", ``)
	wantErrorCode(t, rec, http.StatusInternalServerError, apiproto.CodeInternal)
	if strings.Contains(rec.Body.String(), "secret") {
		t.Errorf("the answer leaks the error text: %q", rec.Body.String())
	}
}

// @created-by T048
// @spec FR-024
func TestPauseResumeGetIs405(t *testing.T) {
	e := newControlEnv(t)
	for _, path := range []string{"/sync/pause", "/sync/resume"} {
		rec := doBody(t, e.h, http.MethodGet, path, nil)
		wantErrorCode(t, rec, http.StatusMethodNotAllowed, apiproto.CodeMethodNotAllowed)
	}
}

// wantSettingValue turns the stored text form of a setting into the JSON value
// that the answer must hold: a number for int and float, a string otherwise.
func wantSettingValue(t *testing.T, d settingDef, text string) any {
	t.Helper()
	switch d.Type {
	case typeInt, typeFloat:
		f, err := strconv.ParseFloat(text, 64)
		if err != nil {
			t.Fatalf("%s: %q is not a number: %v", d.Key, text, err)
		}

		return f
	default:
		return text
	}
}

// @created-by T048
// @spec FR-022
func TestSettingsListHasAllSeventeenWithDefaults(t *testing.T) {
	e := newControlEnv(t)

	got := settingsOf(t, doBody(t, e.h, http.MethodGet, "/settings", nil))
	if len(got) != 24 {
		t.Fatalf("GET /settings lists %d settings, want 24", len(got))
	}
	for _, d := range settingsRegistry {
		s, ok := got[d.Key]
		if !ok {
			t.Errorf("%s: missing from the answer", d.Key)

			continue
		}
		if s.Type != d.Type {
			t.Errorf("%s: type = %q, want %q", d.Key, s.Type, d.Type)
		}
		if s.Label == "" || s.Label != d.Label {
			t.Errorf("%s: label = %q, want %q", d.Key, s.Label, d.Label)
		}
		want := wantSettingValue(t, d, d.Default)
		if s.Default != want {
			t.Errorf("%s: default = %v, want %v", d.Key, s.Default, want)
		}
		if s.Value != want {
			t.Errorf("%s: value = %v, want the default %v while unset", d.Key, s.Value, want)
		}
		if d.Type == typeEnum {
			if s.Min != nil || s.Max != nil {
				t.Errorf("%s: enum has min/max %v/%v, want none", d.Key, s.Min, s.Max)
			}
			if len(s.Values) != len(d.Values) {
				t.Errorf("%s: values = %v, want %v", d.Key, s.Values, d.Values)

				continue
			}
			for i, v := range d.Values {
				if s.Values[i] != v {
					t.Errorf("%s: values[%d] = %v, want %q", d.Key, i, s.Values[i], v)
				}
			}

			continue
		}
		if len(s.Values) != 0 {
			t.Errorf("%s: has values %v, want only min/max", d.Key, s.Values)
		}
		if s.Min != d.Min || s.Max != d.Max {
			t.Errorf("%s: min/max = %v/%v, want %v/%v", d.Key, s.Min, s.Max, d.Min, d.Max)
		}
	}
}

// @created-by T048
// @spec FR-022
func TestSettingsListShowsStoredValue(t *testing.T) {
	e := newControlEnv(t)
	if err := e.st.SetSetting(t.Context(), "search.top_k", "20"); err != nil {
		t.Fatalf("SetSetting: %v", err)
	}
	if err := e.st.SetSetting(t.Context(), "llm.model", "sonnet"); err != nil {
		t.Fatalf("SetSetting: %v", err)
	}

	got := settingsOf(t, doBody(t, e.h, http.MethodGet, "/settings", nil))
	if v := got["search.top_k"].Value; v != float64(20) {
		t.Errorf("search.top_k value = %v, want 20", v)
	}
	if v := got["search.top_k"].Default; v != float64(8) {
		t.Errorf("search.top_k default = %v, want 8", v)
	}
	if v := got["llm.model"].Value; v != "sonnet" {
		t.Errorf("llm.model value = %v, want sonnet", v)
	}
}

// @created-by T048
// @spec FR-022
func TestSettingsListHidesInternalKeys(t *testing.T) {
	e := newControlEnv(t)
	if err := e.st.SetSetting(t.Context(), "daemon.paused", "1"); err != nil {
		t.Fatalf("SetSetting: %v", err)
	}

	got := settingsOf(t, doBody(t, e.h, http.MethodGet, "/settings", nil))
	if _, ok := got["daemon.paused"]; ok {
		t.Error("GET /settings lists daemon.paused, want only the 24 user settings")
	}
}

// @created-by T048
// @spec FR-023
func TestPatchSettingsValidChangesValues(t *testing.T) {
	e := newControlEnv(t)

	rec := e.send(t, http.MethodPatch, "/settings",
		`{"search.top_k":12,"llm.model":"sonnet","llm.price_in_usd_per_mtok":0.25,"llm.provider":"anthropic-api"}`)
	got := settingsOf(t, rec)
	if len(got) != 24 {
		t.Fatalf("PATCH /settings lists %d settings, want 24", len(got))
	}
	if v := got["search.top_k"].Value; v != float64(12) {
		t.Errorf("search.top_k value = %v, want 12", v)
	}
	if v := got["llm.model"].Value; v != "sonnet" {
		t.Errorf("llm.model value = %v, want sonnet", v)
	}
	if v := got["llm.price_in_usd_per_mtok"].Value; v != 0.25 {
		t.Errorf("llm.price_in_usd_per_mtok value = %v, want 0.25", v)
	}
	if v := got["llm.provider"].Value; v != "anthropic-api" {
		t.Errorf("llm.provider value = %v, want anthropic-api", v)
	}
	if v := got["cc.min_chars"].Value; v != float64(500) {
		t.Errorf("cc.min_chars value = %v, want the untouched default 500", v)
	}

	if v, ok := e.storedSetting(t, "search.top_k"); !ok || v != "12" {
		t.Errorf("stored search.top_k = %q (found %v), want 12", v, ok)
	}
	if v, ok := e.storedSetting(t, "llm.model"); !ok || v != "sonnet" {
		t.Errorf("stored llm.model = %q (found %v), want sonnet", v, ok)
	}

	again := settingsOf(t, doBody(t, e.h, http.MethodGet, "/settings", nil))
	if v := again["search.top_k"].Value; v != float64(12) {
		t.Errorf("GET after PATCH: search.top_k value = %v, want 12", v)
	}
}

// @created-by T048
// @spec FR-023
func TestPatchSettingsOneWrongFieldChangesNothing(t *testing.T) {
	e := newControlEnv(t)
	if err := e.st.SetSetting(t.Context(), "search.top_k", "9"); err != nil {
		t.Fatalf("SetSetting: %v", err)
	}

	rec := e.send(t, http.MethodPatch, "/settings",
		`{"search.top_k":12,"llm.model":"sonnet","budget.daily_usd":5000}`)
	apiErr := wantErrorCode(t, rec, http.StatusUnprocessableEntity, apiproto.CodeInvalidSettings)
	if len(apiErr.Fields) != 1 || apiErr.Fields[0].Name != "budget.daily_usd" {
		t.Fatalf("fields = %+v, want one problem for budget.daily_usd", apiErr.Fields)
	}
	if strings.Contains(rec.Body.String(), "5000") {
		t.Errorf("the answer echoes the value: %q", rec.Body.String())
	}

	if v, _ := e.storedSetting(t, "search.top_k"); v != "9" {
		t.Errorf("stored search.top_k = %q, want the old 9", v)
	}
	// The first migration seeds these keys, so "unchanged" means the seeded value.
	if v, _ := e.storedSetting(t, "llm.model"); v != "haiku" {
		t.Errorf("stored llm.model = %q, want the seeded haiku", v)
	}
	if v, _ := e.storedSetting(t, "budget.daily_usd"); v != "1.00" {
		t.Errorf("stored budget.daily_usd = %q, want the seeded 1.00", v)
	}
}

// @created-by T048
// @spec FR-023
func TestPatchSettingsUnknownKeyIs422(t *testing.T) {
	e := newControlEnv(t)

	rec := e.send(t, http.MethodPatch, "/settings", `{"no.such.key":1,"search.top_k":12}`)
	apiErr := wantErrorCode(t, rec, http.StatusUnprocessableEntity, apiproto.CodeInvalidSettings)
	if len(apiErr.Fields) != 1 || apiErr.Fields[0].Name != "no.such.key" {
		t.Fatalf("fields = %+v, want one problem for no.such.key", apiErr.Fields)
	}
	// The first migration seeds search.top_k with 8; it must stay 8.
	if v, _ := e.storedSetting(t, "search.top_k"); v != "8" {
		t.Errorf("stored search.top_k = %q, want the seeded 8 (another field was wrong)", v)
	}
}

// @created-by T048
// @spec FR-023
func TestPatchSettingsBadBodyIs400(t *testing.T) {
	for name, body := range map[string]string{
		"not json":      `{"search.top_k":`,
		"not an object": `[1,2]`,
		"empty object":  `{}`,
		"empty body":    ``,
	} {
		t.Run(name, func(t *testing.T) {
			e := newControlEnv(t)
			rec := e.send(t, http.MethodPatch, "/settings", body)
			wantErrorCode(t, rec, http.StatusBadRequest, apiproto.CodeBadRequest)
		})
	}
}

// @created-by T048
// @spec FR-023
func TestPatchSettingsTooManyKeysIs400(t *testing.T) {
	e := newControlEnv(t)
	var b strings.Builder
	b.WriteString("{")
	for i := range maxSettingsPerPatch + 1 {
		if i > 0 {
			b.WriteString(",")
		}
		b.WriteString(`"k` + strconv.Itoa(i) + `":1`)
	}
	b.WriteString("}")

	rec := e.send(t, http.MethodPatch, "/settings", b.String())
	wantErrorCode(t, rec, http.StatusBadRequest, apiproto.CodeBadRequest)
}

// @created-by T048
// @spec FR-023
func TestPatchSettingsBodyOver64KBIs413(t *testing.T) {
	e := newControlEnv(t)

	// io.MultiReader hides the length, so the request has no Content-Length and
	// only the body limit of the middleware can stop it.
	body := io.MultiReader(
		strings.NewReader(`{"llm.model":"`),
		strings.NewReader(strings.Repeat("a", maxBodyBytes+1024)),
		strings.NewReader(`"}`),
	)
	rec := doBody(t, e.h, http.MethodPatch, "/settings", body)
	wantErrorCode(t, rec, http.StatusRequestEntityTooLarge, apiproto.CodeTooLarge)
	// The first migration seeds llm.model with haiku; the oversize body must not change it.
	if v, _ := e.storedSetting(t, "llm.model"); v != "haiku" {
		t.Errorf("stored llm.model = %q, want the seeded haiku (oversize body)", v)
	}
}

// @created-by T048
// @spec FR-024
func TestSettingsWrongMethodIs405(t *testing.T) {
	e := newControlEnv(t)

	rec := e.send(t, http.MethodPost, "/settings", `{}`)
	wantErrorCode(t, rec, http.StatusMethodNotAllowed, apiproto.CodeMethodNotAllowed)
	allow := rec.Header().Get("Allow")
	if !strings.Contains(allow, http.MethodGet) || !strings.Contains(allow, http.MethodPatch) {
		t.Errorf("Allow = %q, want GET and PATCH", allow)
	}
}

// errClassMarker is an error text that must never reach the log.
const errClassMarker = "zq-error-marker-text"

// sqliteBusyError returns a real SQLite busy error: a second writer on a locked database.
//
// @created-by T005
func sqliteBusyError(t *testing.T) error {
	t.Helper()
	dir, err := os.MkdirTemp("", "kb")
	if err != nil {
		t.Fatalf("temp dir: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	// The store package registers the "sqlite" driver.
	db, err := sql.Open("sqlite", filepath.Join(dir, "busy.sqlite")+"?_pragma=busy_timeout(0)")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	conn := func() *sql.Conn {
		c, err := db.Conn(t.Context())
		if err != nil {
			t.Fatalf("conn: %v", err)
		}
		t.Cleanup(func() { _ = c.Close() })

		return c
	}
	holder, other := conn(), conn()
	if _, err := holder.ExecContext(t.Context(), "BEGIN IMMEDIATE"); err != nil {
		t.Fatalf("hold the write lock: %v", err)
	}
	_, err = other.ExecContext(t.Context(), "BEGIN IMMEDIATE")
	if err == nil {
		t.Fatal("second writer got the write lock, want a busy error")
	}

	return err
}

// errClassCases are the errors of each class, plain and wrapped.
//
// @created-by T005
func errClassCases(t *testing.T) []struct {
	name string
	err  error
	want string
} {
	t.Helper()
	busy := sqliteBusyError(t)
	wrap := func(err error) error { return fmt.Errorf("%s: %w", errClassMarker, err) }

	return []struct {
		name string
		err  error
		want string
	}{
		{name: "timeout", err: context.DeadlineExceeded, want: "timeout"},
		{name: "wrapped timeout", err: wrap(context.DeadlineExceeded), want: "timeout"},
		{name: "canceled", err: context.Canceled, want: "canceled"},
		{name: "wrapped canceled", err: wrap(context.Canceled), want: "canceled"},
		{name: "busy", err: busy, want: "busy"},
		{name: "wrapped busy", err: wrap(busy), want: "busy"},
		{name: "other", err: errors.New(errClassMarker), want: "other"},
	}
}

func TestErrClass(t *testing.T) {
	for _, tt := range errClassCases(t) {
		t.Run(tt.name, func(t *testing.T) {
			if got := errClass(tt.err); got != tt.want {
				t.Fatalf("errClass = %q, want %q", got, tt.want)
			}
		})
	}
}

// TestFailedOperationLogsErrorClass checks the log record of a failed handler: it
// holds the operation, the error type and the error class, and no error text.
//
// @created-by T005
func TestFailedOperationLogsErrorClass(t *testing.T) {
	for _, tt := range errClassCases(t) {
		t.Run(tt.name, func(t *testing.T) {
			logs := &logCapture{}
			opts := append(testOptions(), WithLogger(slog.New(logs)))
			h := New(Deps{Syncer: &fakeSyncer{err: tt.err}}, opts...).Handler()

			rec := doBody(t, h, http.MethodPost, "/sync", nil)

			wantErrorCode(t, rec, http.StatusInternalServerError, apiproto.CodeInternal)
			records := logs.byLevel(slog.LevelError)
			if len(records) != 1 {
				t.Fatalf("error records = %d, want 1", len(records))
			}
			attrs := map[string]string{}
			records[0].Attrs(func(a slog.Attr) bool {
				attrs[a.Key] = a.Value.String()

				return true
			})
			want := map[string]string{"op": "sync", "error_type": fmt.Sprintf("%T", tt.err), "error_class": tt.want}
			if !maps.Equal(attrs, want) {
				t.Fatalf("attributes = %v, want %v", attrs, want)
			}
			if dump := logs.dump(); strings.Contains(dump, errClassMarker) || strings.Contains(dump, tt.err.Error()) {
				t.Fatalf("log holds the error text: %s", dump)
			}
		})
	}
}
