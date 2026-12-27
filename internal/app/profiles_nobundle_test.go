package app

import (
	"bytes"
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/shod/memortex/internal/carder"
	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/internal/store/storetest"
)

// recordProvider is a carder provider that returns one fixed answer and keeps every request,
// so a test can compare the bytes that the carder sends.
//
// @created-by T055
type recordProvider struct {
	mu       sync.Mutex
	text     string
	requests []carder.Request
}

// Name returns the fake name.
func (*recordProvider) Name() string { return "fake" }

// Ready always reports a ready provider.
func (*recordProvider) Ready(context.Context) error { return nil }

// Call keeps a copy of the request and returns the fixed answer.
func (p *recordProvider) Call(_ context.Context, req carder.Request) (carder.Response, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	req.Schema = bytes.Clone(req.Schema)
	p.requests = append(p.requests, req)
	return carder.Response{Text: p.text, Model: req.Model, TokensIn: 100, TokensOut: 50, CostUSD: 0.001, CostReported: true}, nil
}

// noBundleOutcome is what one no-bundle run leaves behind.
//
// @created-by T055
type noBundleOutcome struct {
	requests []carder.Request
	search   [][]int64 // card ids of each query of noBundleQueries, after the carder pass
}

// noBundleGolden is the stored result of noBundleQueries on the buildV7Database fixture: the card
// ids of each query, in the result order, as the search of feature 031 gives them with the fixed
// clock of noBundleRun. It is the "before the upgrade" side of SC-001.
//
// @created-by phase-8-review
var noBundleGolden = [][]int64{
	{1, 3}, // invoice
	{3, 2}, // deploy migration
	{4},    // sqlite
	{1},    // export
	{},     // nothing-matches-this
}

// noBundleCardIDs returns the ids of all cards of the database file at path, in id order.
//
// @created-by phase-8-review
func noBundleCardIDs(t *testing.T, path string) []int64 {
	t.Helper()
	db, err := sql.Open("sqlite", rawStoreDSN(path))
	if err != nil {
		t.Fatalf("open raw database: %v", err)
	}
	defer func() { _ = db.Close() }()
	rows, err := db.QueryContext(t.Context(), `SELECT id FROM cards ORDER BY id`)
	if err != nil {
		t.Fatalf("list cards: %v", err)
	}
	defer func() { _ = rows.Close() }()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			t.Fatalf("scan card id: %v", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("cards rows: %v", err)
	}
	return ids
}

// openV7Migrated builds a database at schema version 7 inside dataDir, marks its segments as
// carded, and opens it with the store (the migration to the newest version runs on open). It
// returns the store and the card ids of the version 7 database. The caller closes the store.
//
// @created-by T055
// @modified-by phase-8-review
func openV7Migrated(t *testing.T, dataDir string) (*store.Store, []int64) {
	t.Helper()
	ctx := t.Context()
	path := config.StorePath(dataDir)
	v7Cards := buildV7Database(t, path)

	raw, err := sql.Open("sqlite", rawStoreDSN(path))
	if err != nil {
		t.Fatalf("open v7 database: %v", err)
	}
	if _, err := raw.ExecContext(ctx, `UPDATE segments SET status = 'carded'`); err != nil {
		_ = raw.Close()
		t.Fatalf("mark segments carded: %v", err)
	}
	if err := raw.Close(); err != nil {
		t.Fatalf("close v7 database: %v", err)
	}

	st, err := store.Open(ctx, path, store.ReadWrite, storetest.WithInstance())
	if err != nil {
		t.Fatalf("open and migrate: %v", err)
	}
	if v, err := st.Version(ctx); err != nil || v < 10 {
		_ = st.Close()
		t.Fatalf("version after open = %d, %v; want at least 10", v, err)
	}
	return st, v7Cards
}

// noBundleCardPass adds one pending segment to the migrated store and runs one carder pass with
// profile (nil means the carder has no ProfileFunc). It returns the provider requests and the
// search results after the pass.
//
// @created-by T055
// @spec SC-001
func noBundleCardPass(t *testing.T, profile carder.ProfileFunc) noBundleOutcome {
	t.Helper()
	ctx := t.Context()
	answer, err := os.ReadFile(filepath.Join("..", "carder", "testdata", "answers", "example.json"))
	if err != nil {
		t.Fatalf("read answer: %v", err)
	}
	dataDir := t.TempDir()
	st, _ := openV7Migrated(t, dataDir)
	defer func() { _ = st.Close() }()

	end := time.Date(2026, 11, 3, 10, 5, 0, 0, time.UTC)
	if _, err := st.CreateSegment(ctx, store.Segment{
		ItemID: 2, Seq: 1, Kind: "dialog", StartedAt: end.Add(-5 * time.Minute), EndedAt: end,
		Text:        "USER: how do I check the export job?\nASSISTANT: Run the export command and read the log.\nUSER: thanks",
		ContentHash: "h-new", Status: "pending",
	}); err != nil {
		t.Fatalf("create pending segment: %v", err)
	}

	prov := &recordProvider{text: string(answer)}
	opts := []carder.Option{carder.WithClock(newFakeExportClock())}
	if profile != nil {
		opts = append(opts, carder.WithProfile(profile))
	}
	took, err := carder.New(st, prov, opts...).RunOnce(ctx)
	if err != nil || !took {
		t.Fatalf("RunOnce = %v, %v; want true, nil", took, err)
	}

	// The new card must carry the default profile, in the cards table and in llm_calls.
	raw, err := sql.Open("sqlite", rawStoreDSN(config.StorePath(dataDir)))
	if err != nil {
		t.Fatalf("open raw database: %v", err)
	}
	defer func() { _ = raw.Close() }()
	for _, q := range []string{
		`SELECT COUNT(*), COALESCE(SUM(profile_id = 'default' AND profile_version = 1), 0) FROM cards`,
		`SELECT COUNT(*), COALESCE(SUM(profile_id = 'default' AND profile_version = 1), 0) FROM llm_calls`,
	} {
		var total, plain int
		if err := raw.QueryRowContext(ctx, q).Scan(&total, &plain); err != nil {
			t.Fatalf("count profile columns: %v", err)
		}
		if total == 0 || total != plain {
			t.Errorf("%q: %d rows, %d with profile default v1; want every row", q, total, plain)
		}
	}

	prov.mu.Lock()
	defer prov.mu.Unlock()
	return noBundleOutcome{requests: slices.Clone(prov.requests), search: noBundleRun(t, st)}
}

// TestProfilesNoBundleRegression is the regression guard of SC-001 and intent SC-9: with no
// bundle, the upgrade from feature 031 changes nothing that the user can see.
//
//  1. The upgrade. A version 7 database migrates. The card ids after the migration equal the ids
//     of the version 7 database. The store cannot search a version 7 file (it migrates on open),
//     so the "before" side is noBundleGolden: the order that the fixed query set gives on this
//     fixture before feature 032. After the migration and a no-bundle profile runner cycle, the
//     query set gives that order. No segment is re-queued, no profile row is stored, and the
//     profile state stays "none" with requeued_total 0.
//  2. The provider gets SystemPrompt and CardSchema byte for byte, the same bytes with no
//     ProfileFunc (feature 031) and with the ProfileFunc of a no-bundle profile runner; every
//     card and llm_calls row reads profile default v1; the search results do not differ.
//  3. The status text, `status --json` and GET /status have no profiles line and no profiles block.
//
// @created-by T055
// @spec SC-001
// @spec FR-029
// @spec FR-017
func TestProfilesNoBundleRegression(t *testing.T) {
	ctx := t.Context()

	// 1. The upgrade: the version 7 cards survive the migration, and after the migration and a
	// no-bundle profile runner cycle the query set gives the stored version 7 order.
	dataDir := t.TempDir()
	st, v7Cards := openV7Migrated(t, dataDir)
	if got := noBundleCardIDs(t, config.StorePath(dataDir)); !slices.Equal(got, v7Cards) {
		t.Errorf("cards after the migration = %v, want the version 7 cards %v", got, v7Cards)
	}

	runner := newProfileRunner(newFakeExportClock(), "", discardLog())
	runner.st = st
	runner.reload(ctx)
	if runner.state.Load() != nil {
		t.Error("a no-bundle profile runner loaded a catalog")
	}

	after := noBundleRun(t, st)
	if len(after) != len(noBundleGolden) {
		t.Fatalf("query set has %d queries, golden list has %d", len(after), len(noBundleGolden))
	}
	for i, q := range noBundleQueries {
		if !slices.Equal(after[i], noBundleGolden[i]) {
			t.Errorf("query %q: card ids %v after the upgrade, want the version 7 order %v", q, after[i], noBundleGolden[i])
		}
	}
	state, err := st.ProfileState(ctx)
	if err != nil {
		t.Fatalf("ProfileState: %v", err)
	}
	if state.BundleState != "none" || state.RequeuedTotal != 0 || state.CheckedAt != nil {
		t.Errorf("profile state = %+v, want bundle_state none, requeued_total 0 and no check time", state)
	}
	if rows, err := st.ListProfiles(ctx); err != nil || len(rows) != 0 {
		t.Errorf("ListProfiles = %+v, %v; want no stored profile with no bundle", rows, err)
	}
	raw, err := sql.Open("sqlite", rawStoreDSN(config.StorePath(dataDir)))
	if err != nil {
		t.Fatalf("open raw database: %v", err)
	}
	defer func() { _ = raw.Close() }()
	var notCarded int
	if err := raw.QueryRowContext(ctx, `SELECT COUNT(*) FROM segments WHERE status <> 'carded'`).Scan(&notCarded); err != nil {
		t.Fatalf("count segments: %v", err)
	}
	if notCarded != 0 {
		t.Errorf("%d segments left the carded state, want 0 re-queued", notCarded)
	}
	if err := st.Close(); err != nil {
		t.Fatalf("close store: %v", err)
	}

	// 2. The carder pass: feature 031 (no ProfileFunc) against the no-bundle profile runner.
	plain := noBundleCardPass(t, nil)
	viaRunner := noBundleCardPass(t, newProfileRunner(newFakeExportClock(), "", discardLog()).Profile)
	for name, got := range map[string]noBundleOutcome{"no ProfileFunc": plain, "no-bundle runner": viaRunner} {
		if len(got.requests) != 1 {
			t.Fatalf("%s: %d provider calls, want 1", name, len(got.requests))
		}
		req := got.requests[0]
		if req.System != carder.SystemPrompt {
			t.Errorf("%s: system prompt differs from carder.SystemPrompt", name)
		}
		if !bytes.Equal(req.Schema, carder.CardSchema) {
			t.Errorf("%s: schema differs from carder.CardSchema", name)
		}
		if strings.Contains(req.System, "PROFILE ") {
			t.Errorf("%s: system prompt holds a profile block", name)
		}
	}
	if a, b := plain.requests[0], viaRunner.requests[0]; a.System != b.System || a.Input != b.Input ||
		!bytes.Equal(a.Schema, b.Schema) || a.Model != b.Model {
		t.Error("the provider request differs between no ProfileFunc and the no-bundle runner")
	}
	for i, q := range noBundleQueries {
		if !slices.Equal(plain.search[i], viaRunner.search[i]) {
			t.Errorf("query %q after the carder pass: %v with no ProfileFunc, %v with the runner; want the same",
				q, plain.search[i], viaRunner.search[i])
		}
	}

	// 3. Status: the database of part 1 has no bundle path.
	cfg := config.Config{ConfigPath: filepath.Join(t.TempDir(), "config.toml"), DataDir: dataDir}
	text := statusText(t, cfg)
	if strings.Contains(text, "profiles:") || strings.Contains(text, "profile error") {
		t.Errorf("status text has profile lines with no bundle:\n%s", text)
	}
	r, err := BuildStatus(ctx, cfg, fakeProbe{held: false}, testAutostart)
	if err != nil {
		t.Fatalf("BuildStatus: %v", err)
	}
	if _, has := reportJSON(t, r)["profiles"]; has {
		t.Error("status --json has a profiles key with no bundle")
	}
	api, err := statusSource{cfg: cfg, addr: "127.0.0.1:1", started: time.Now()}.Status(ctx)
	if err != nil {
		t.Fatalf("GET /status: %v", err)
	}
	if api.Profiles != nil {
		t.Errorf("GET /status Profiles = %+v, want nil with no bundle", api.Profiles)
	}
}
