package app

// Secrets control-set test of the markdown source (spec 031, SC-005, constitution II).
// Tokens of every supported type sit in body text, frontmatter values (scalar and list),
// file names and folder names of one real source folder, and in a rejected file. The real
// sync, the real carder (with a fake provider that records every request), the status
// output and the Obsidian export run. No raw token may reach any table, the log, the
// status text, the status JSON, an LLM request or an exported file. Every token is
// built at run time from parts (apiSecMakers), so the secret scanner stays quiet.

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/shod/memortex/internal/app/scheduler"
	"github.com/shod/memortex/internal/carder"
	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/pkg/redact"
)

// Low limits of the control set, so the split and the size check run on small files.
const (
	mdSecMaxSegmentChars = 300
	mdSecMaxFileBytes    = 60_000
)

// mdSecMarker is the text of a redaction marker; it proves the data was masked, not dropped.
const mdSecMarker = "[REDACTED:"

// mdSecRecorder is a carder provider that keeps the whole text of every request and
// then answers like the lifecycle provider.
//
// @created-by T049
type mdSecRecorder struct {
	inner *mdLifeProvider

	mu   sync.Mutex
	reqs []string
}

// Name returns the fake name.
func (r *mdSecRecorder) Name() string { return r.inner.Name() }

// Ready reports a ready provider.
func (r *mdSecRecorder) Ready(ctx context.Context) error { return r.inner.Ready(ctx) }

// Call records every field of the request, then delegates.
func (r *mdSecRecorder) Call(ctx context.Context, req carder.Request) (carder.Response, error) {
	r.mu.Lock()
	r.reqs = append(r.reqs, req.System+"\n"+req.Input+"\n"+req.Model+"\n"+string(req.Schema))
	r.mu.Unlock()

	return r.inner.Call(ctx, req)
}

// requests returns the recorded request texts.
func (r *mdSecRecorder) requests() []string {
	r.mu.Lock()
	defer r.mu.Unlock()

	return slices.Clone(r.reqs)
}

// mdSecNeedles collects the raw secret parts of the test, by a label that is safe to print.
//
// @created-by T049
type mdSecNeedles struct {
	byLabel map[string]string
}

// add stores every leak part of s under the label type name.
func (n *mdSecNeedles) add(label string, s apiSecSample) {
	if n.byLabel == nil {
		n.byLabel = map[string]string{}
	}

	for i, l := range s.leaks {
		n.byLabel[fmt.Sprintf("%s/%d#%d", label, len(n.byLabel), i)] = l
	}
}

// find returns the labels of the needles that place contains. The label never holds the secret.
func (n *mdSecNeedles) find(place string) []string {
	var hits []string

	for label, v := range n.byLabel {
		if v != "" && strings.Contains(place, v) {
			hits = append(hits, label)
		}
	}

	slices.Sort(hits)

	return hits
}

// mdSecDumpDB returns every column of every row of every table of the store as one text per table.
//
// @created-by T049
func mdSecDumpDB(t *testing.T, path string) map[string]string {
	t.Helper()

	db, err := sql.Open("sqlite", rawStoreDSN(path))
	if err != nil {
		t.Fatalf("open raw db: %v", err)
	}

	defer func() { _ = db.Close() }()

	out := map[string]string{}
	for _, table := range mdSecTables(t, db) {
		out[table] = mdSecDumpTable(t, db, table)
	}

	return out
}

// mdSecTables lists the tables of the database.
//
// @created-by T049
func mdSecTables(t *testing.T, db *sql.DB) []string {
	t.Helper()

	names, err := db.QueryContext(t.Context(), "SELECT name FROM sqlite_master WHERE type = 'table' ORDER BY name")
	if err != nil {
		t.Fatalf("list tables: %v", err)
	}

	defer func() { _ = names.Close() }()

	var tables []string

	for names.Next() {
		var name string
		if err := names.Scan(&name); err != nil {
			t.Fatalf("scan table name: %v", err)
		}

		tables = append(tables, name)
	}

	if err := names.Err(); err != nil {
		t.Fatal(err)
	}

	return tables
}

// mdSecDumpTable returns "column=value" for every column of every row of the table.
//
// @created-by T049
func mdSecDumpTable(t *testing.T, db *sql.DB, table string) string {
	t.Helper()

	rows, err := db.QueryContext(t.Context(), `SELECT * FROM "`+table+`"`)
	if err != nil {
		t.Fatalf("select %s: %v", table, err)
	}

	defer func() { _ = rows.Close() }()

	cols, err := rows.Columns()
	if err != nil {
		t.Fatal(err)
	}

	var sb strings.Builder

	for rows.Next() {
		vals := make([]sql.NullString, len(cols))
		ptrs := make([]any, len(cols))

		for i := range vals {
			ptrs[i] = &vals[i]
		}

		if err := rows.Scan(ptrs...); err != nil {
			t.Fatalf("scan %s: %v", table, err)
		}

		for i, c := range cols {
			sb.WriteString(c + "=" + vals[i].String + "\n")
		}
	}

	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}

	return sb.String()
}

// mdSecWrite writes the file rel under root with the given text.
//
// @created-by T049
func mdSecWrite(t *testing.T, root, rel, text string) {
	t.Helper()

	abs := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(abs), 0o750); err != nil {
		t.Fatalf("mkdir: %v", err)
	}

	if err := os.WriteFile(abs, []byte(text), 0o600); err != nil {
		t.Fatalf("write %s: %v", rel, err)
	}
}

// mdSecExported returns every file of the export folder as "relative path\ncontent".
//
// @created-by T049
func mdSecExported(t *testing.T, dir string) []string {
	t.Helper()

	var files []string

	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		if d.IsDir() {
			return nil
		}

		data, rerr := os.ReadFile(p)
		if rerr != nil {
			return rerr
		}

		rel, _ := filepath.Rel(dir, p)
		files = append(files, rel+"\n"+string(data))

		return nil
	})
	if err != nil {
		t.Fatalf("walk export folder: %v", err)
	}

	return files
}

// TestMarkdownSecretsControlSet is the control-set test of SC-005. One source folder holds:
//
//	body.md           one token of every redact type in the body text
//	fm.md             one token of every type in frontmatter: scalar values and a list
//	<token>@n.md      files whose names hold a token (every type that a file name can hold)
//	<token>/in.md     folders whose names hold a token
//	AKIA..-note.md    two names that mask to one text (kept apart by a hash suffix)
//	<token>@bad.md    a file that is not text and has a token in its name and in its body
//	<token>@big.md    a file above max_file_bytes with a token in its name (not read)
//	head.md           a file above max_segment_chars with a token in a "##" heading
//	brokenfm.md       a broken frontmatter block that holds a token
//
// fm.md also has a token in a frontmatter key. The limits of the test are low, so the split and
// the size check run. The source root is stored raw in sources.config_json (the user's own
// folder), so it holds no token here: a token in a folder name above the root is out of scope.
//
// The collector, the store and the carder are real; the provider is a fake that records the
// requests. After the sync, the carder pass, status (text and JSON) and the Obsidian export, every
// column of every table, the log, the status outputs, every request and every exported file is
// searched for the raw tokens. The masked marker must appear too: the data is masked, not dropped.
//
// @created-by T049
// @spec SC-005
func TestMarkdownSecretsControlSet(t *testing.T) {
	st, base := openCollectorsStore(t)

	for k, v := range map[string]string{"budget.daily_cards": "100000", "budget.daily_usd": "1000"} {
		if err := st.SetSetting(t.Context(), k, v); err != nil {
			t.Fatalf("set %s: %v", k, err)
		}
	}

	var logBuf exportLogBuffer

	logger := slog.New(slog.NewTextHandler(&logBuf, &slog.HandlerOptions{Level: slog.LevelDebug}))
	clk := &mdLifeClock{now: time.Now().UTC().Truncate(time.Second)}
	rec := &mdSecRecorder{inner: &mdLifeProvider{}}
	env := &mdLifeEnv{
		st: st, clk: clk, prov: rec.inner,
		card:  carder.New(st, rec, carder.WithClock(clk), carder.WithLogger(logger)),
		calls: func() int { return int(rec.inner.calls.Load()) },
	}

	var needles mdSecNeedles

	makers := apiSecMakers()
	types := redact.Default().Types()
	slices.Sort(types)

	// raw makes a sample of the type and keeps its leak parts.
	raw := func(typeName string) apiSecSample {
		mk := makers[typeName]
		if mk == nil {
			t.Fatalf("redact type %q has no secret sample in apiSecMakers: add one", typeName)
		}

		s := mk()
		needles.add(typeName, s)

		return s
	}

	root := mdLifeRoot(t)

	// Body text: one token of every type.
	var body strings.Builder

	body.WriteString("# Note zqsecbody\n\nzqsecbody is a unique word.\n\n")

	for _, name := range types {
		body.WriteString("The " + name + " value is:\n" + raw(name).text + "\nthanks;\n\n")
	}

	mdSecWrite(t, root, "body.md", body.String())

	// Frontmatter: a scalar value for every type (a JSON string is a valid YAML double quoted
	// string, so the multi-line key needs no special case), the title, and a list.
	var fm strings.Builder

	fm.WriteString("---\n")

	quote := func(s string) string {
		b, err := json.Marshal(s)
		if err != nil {
			t.Fatalf("quote: %v", err)
		}

		return string(b)
	}

	fm.WriteString("title: " + quote("Plan zqsecfm "+raw("github_token").text) + "\n")

	for _, name := range types {
		fm.WriteString("owner_" + name + ": " + quote(raw(name).text) + "\n")
	}

	// A token in a key. A plain YAML key may hold the token text.
	fm.WriteString(raw("github_token").text + "_key: value\n")
	fm.WriteString("tags:\n")

	for _, name := range types {
		fm.WriteString("  - " + quote(raw(name).text) + "\n")
	}

	fm.WriteString("---\n\n# Note zqsecfm\n\nzqsecfm is a unique word.\n")
	mdSecWrite(t, root, "fm.md", fm.String())

	// File names: only the types that a file name can hold (no ':' , '/', '=' or new line).
	for _, name := range []string{"github_token", "gitlab_token", "aws_key", "anthropic_key", "openai_key", "jwt"} {
		mdSecWrite(t, root, raw(name).text+"@n.md", "# Note zqsecname"+strings.ReplaceAll(name, "_", "")+"\n\nzqsecname"+strings.ReplaceAll(name, "_", "")+" is a unique word.\n")
	}

	// Folder names, one of them nested.
	mdSecWrite(t, root, raw("github_token").text+"/in.md", "# Note zqsecfolder\n\nzqsecfolder is a unique word.\n")
	mdSecWrite(t, root, raw("gitlab_token").text+"/sub/"+raw("anthropic_key").text+"/deep.md", "# Note zqsecdeep\n\nzqsecdeep is a unique word.\n")

	// Two names that mask to one text. The last character of the key differs.
	keyA := "AKI" + "A" + strings.Repeat("Q", 15) + "A"
	keyB := "AKI" + "A" + strings.Repeat("Q", 15) + "B"
	needles.add("conflict_a", apiSecSample{text: keyA, leaks: []string{keyA}})
	needles.add("conflict_b", apiSecSample{text: keyB, leaks: []string{keyB}})

	red := redact.Secrets()
	if maskedA := red.Redact(keyA + "-note.md").Text; maskedA == keyA+"-note.md" || maskedA != red.Redact(keyB+"-note.md").Text {
		t.Fatalf("the conflict names must mask to one text, got %q and %q", maskedA, red.Redact(keyB+"-note.md").Text)
	}

	mdSecWrite(t, root, keyA+"-note.md", "# Note zqsecconflicta\n\nzqsecconflicta is a unique word.\n")
	mdSecWrite(t, root, keyB+"-note.md", "# Note zqsecconflictb\n\nzqsecconflictb is a unique word.\n")

	// A bad input: not text (a NUL byte), with a token in its name and in its body.
	badName, badBody := raw("gitlab_token"), raw("openai_key")
	mdSecWrite(t, root, badName.text+"@bad.md", "head\x00\x01 "+badBody.text+" zqsecbad\n")

	// A file above max_file_bytes with a token in its name: it is not read.
	bigName := raw("github_token")
	mdSecWrite(t, root, bigName.text+"@big.md", "# Big zqsecbig\n"+strings.Repeat("x", mdSecMaxFileBytes+1))

	// A file above max_segment_chars with a token in a "##" heading.
	headTok := raw("anthropic_key").text

	var head strings.Builder

	head.WriteString("# Note zqsechead\n\nzqsechead is a unique word.\n\n")

	for i := range 3 {
		fmt.Fprintf(&head, "## Part %d %s\n\n%s\n\n", i, headTok, strings.Repeat("word ", mdSecMaxSegmentChars/4))
	}

	mdSecWrite(t, root, "head.md", head.String())

	// A broken frontmatter block (the YAML never closes) that holds a token.
	mdSecWrite(t, root, "brokenfm.md", "---\ntitle: \""+raw("openai_key").text+"\n  bad: [\n---\n\n# Note zqsecbroken\n\nzqsecbroken is a unique word.\n")

	// The sync: the real job, then the carder until the queue is empty.
	cfg := mdLifeConfig(t, map[string]string{"notes": root})
	cfg.MarkdownMaxSegmentChars = mdSecMaxSegmentChars
	cfg.MarkdownMaxFileBytes = mdSecMaxFileBytes
	cfg.DataDir = base.DataDir
	cfg.ConfigPath = filepath.Join(t.TempDir(), "config.toml")

	rows := env.start(t, cfg)
	env.run(t, markdownFactoryJob(t, env, cfg, logger, rows["notes"]))
	env.drain(t)

	if got := env.calls(); got == 0 {
		t.Fatal("the carder made no LLM call: the test would see no request")
	}

	// Status (text and JSON) and the Obsidian export.
	statusOut := statusText(t, cfg)

	statusJSON, err := json.Marshal(mdStatusAPIJSON(t, cfg))
	if err != nil {
		t.Fatalf("encode status JSON: %v", err)
	}

	exportDir := filepath.Join(t.TempDir(), "vault")
	code, exportOut, exportErr := runExportCLI(t, cfg, "--dir", exportDir)

	if code != ExitOK {
		t.Fatalf("export exit code = %d, want %d; stderr: %s", code, ExitOK, exportErr)
	}

	exported := mdSecExported(t, exportDir)
	if len(exported) == 0 {
		t.Fatal("the export wrote no file: the export check would see no data")
	}

	// Control: the finder sees the tokens in the raw body, so 0 hits elsewhere mean something.
	if got := needles.find(body.String()); len(got) < len(types) {
		t.Fatalf("the finder sees %d token parts in the raw body, want at least %d", len(got), len(types))
	}

	// Every place that must hold no raw token.
	tables := mdSecDumpDB(t, config.StorePath(cfg.DataDir))
	places := map[string]string{
		"log":            logBuf.text(),
		"status text":    statusOut,
		"status JSON":    string(statusJSON),
		"export stdout":  exportOut,
		"export stderr":  exportErr,
		"LLM requests":   strings.Join(rec.requests(), "\n"),
		"exported files": strings.Join(exported, "\n"),
	}

	for table, text := range tables {
		places["table "+table] = text
	}

	for place, text := range places {
		for _, label := range needles.find(text) {
			t.Errorf("%s holds a raw token (%s)", place, label)
		}
	}

	// The scan must have had data to see: the tables of the task are not empty, and the masked
	// marker shows where the tokens were.
	for _, table := range []string{"items", "segments", "cards", "source_files", "source_warnings"} {
		if strings.TrimSpace(tables[table]) == "" {
			t.Errorf("table %s is empty: the scan saw no data", table)
		}
	}

	for _, table := range []string{"items", "segments", "source_files", "source_warnings"} {
		if !strings.Contains(tables[table], mdSecMarker) {
			t.Errorf("table %s has no redaction marker: the data was dropped or never reached it", table)
		}
	}

	mdSecCheckIndexed(t, config.StorePath(cfg.DataDir), tables, len(types))

	for _, kind := range []string{"md_not_text", "md_too_large", "md_frontmatter"} {
		if !strings.Contains(tables["source_warnings"], "kind="+kind) {
			t.Errorf("source_warnings has no %s row for the bad inputs:\n%s", kind, tables["source_warnings"])
		}
	}

	// The two names that mask to one text are kept apart by a hash suffix: no conflict warning.
	if strings.Contains(tables["source_warnings"], "path conflict after masking") {
		t.Errorf("source_warnings has a path conflict warning:\n%s", tables["source_warnings"])
	}

	for _, place := range []string{"log", "LLM requests"} {
		if !strings.Contains(places[place], mdSecMarker) {
			t.Errorf("%s has no redaction marker: the data was dropped or never reached it", place)
		}
	}
}

// markdownFactoryJob builds the scheduler job of a row with the given logger.
//
// @created-by T049
func markdownFactoryJob(t *testing.T, env *mdLifeEnv, cfg config.Config, logger *slog.Logger, row store.Source) scheduler.Job {
	t.Helper()

	j, err := markdownFactory(env.st, cfg, logger)(row)
	if err != nil {
		t.Fatalf("markdown factory: %v", err)
	}

	return j
}

// mdSecCheckIndexed checks that the secrets did not cost any file: every token-named file and
// folder file is indexed, the frontmatter warning names only the broken file, and the stored meta
// of fm.md holds the masked keys and tags (masked, not dropped).
//
// @created-by phase-8-review
// @spec SC-005
func mdSecCheckIndexed(t *testing.T, dbPath string, tables map[string]string, typeCount int) {
	t.Helper()

	db, err := sql.Open("sqlite", rawStoreDSN(dbPath))
	if err != nil {
		t.Fatalf("open raw db: %v", err)
	}

	defer func() { _ = db.Close() }()

	// Indexed: body, fm, head, brokenfm, 6 token-named files, 2 token-named folder files and
	// both names that mask to one text (a hash suffix keeps them apart).
	const want = 4 + 6 + 2 + 2

	var got int
	if err := db.QueryRowContext(t.Context(), "SELECT COUNT(*) FROM items").Scan(&got); err != nil {
		t.Fatalf("count items: %v", err)
	}

	if got != want {
		t.Errorf("items = %d, want %d: a secret cost a file", got, want)
	}

	// The broken block warns once, and only for itself.
	if n := strings.Count(tables["source_warnings"], "kind=md_frontmatter"); n != 1 {
		t.Errorf("md_frontmatter rows = %d, want 1 (only brokenfm.md)", n)
	}

	if w := tables["source_warnings"]; strings.Contains(w, "(+") || !strings.Contains(w, "brokenfm.md") {
		t.Errorf("the frontmatter warning must name brokenfm.md only:\n%s", w)
	}

	var meta string
	if err := db.QueryRowContext(t.Context(), "SELECT meta_json FROM items WHERE meta_json LIKE '%zqsecfm%'").Scan(&meta); err != nil {
		t.Fatalf("read meta of fm.md: %v", err)
	}

	var parsed struct {
		Frontmatter map[string]any `json:"frontmatter"`
	}

	if err := json.Unmarshal([]byte(meta), &parsed); err != nil {
		t.Fatalf("decode meta of fm.md: %v", err)
	}

	tags, _ := parsed.Frontmatter["tags"].([]any)
	if len(tags) != typeCount {
		t.Errorf("fm.md tags = %d, want %d", len(tags), typeCount)
	}

	for i, tag := range tags {
		if v, _ := tag.(string); !strings.Contains(v, "[REDACTED") {
			t.Errorf("fm.md tag %d is not masked", i)
		}
	}

	maskedKey := false

	for k := range parsed.Frontmatter {
		if strings.Contains(k, "[REDACTED") {
			maskedKey = true
		}
	}

	if !maskedKey {
		t.Errorf("fm.md has no masked key; keys: %d", len(parsed.Frontmatter))
	}
}
