package app

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/binary"
	"encoding/json"
	"flag"
	"fmt"
	"math/rand/v2"
	"os"
	"regexp"
	"strings"
	"testing"

	_ "modernc.org/sqlite" // pure-Go SQLite driver, for the secret scan

	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/search"
	"github.com/shod/memortex/internal/store"
)

// noteSecretKinds lists the placeholder kinds of testdata/notes/secrets.json.
//
// @created-by T017
var noteSecretKinds = []string{
	"anthropic_key", "openai_key", "github_token", "gitlab_token",
	"aws_key", "telegram_token", "jwt", "private_key",
}

// notePlaceholderRe matches a {{SECRET:kind}} placeholder.
var notePlaceholderRe = regexp.MustCompile(`\{\{SECRET:([a-z0-9_]+)\}\}`)

// Alphabets of the fake secrets. Every secret is built at run time from parts,
// so no secret-shaped literal sits in the source file.
const (
	noteAlnum   = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	noteURLSafe = noteAlnum + "_-"
	noteUpper   = "ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	noteDigits  = "0123456789"
	noteBase64  = noteAlnum + "+/"
)

// noteTok returns a deterministic token of n characters for a seed.
//
// @created-by T017
func noteTok(seed uint64, n int, alphabet string) string {
	var key [32]byte
	binary.LittleEndian.PutUint64(key[:8], seed)
	rng := rand.New(rand.NewChaCha8(key))
	chars := []rune(alphabet)
	var b strings.Builder
	for range n {
		b.WriteRune(chars[rng.IntN(len(chars))])
	}
	return b.String()
}

// noteFakeSecret builds a fake secret of a kind at run time. It returns false
// for an unknown kind.
//
// @created-by T017
func noteFakeSecret(kind string) (string, bool) {
	base := uint64(7001)
	for i, k := range noteSecretKinds {
		if k == kind {
			base += uint64(i) * 10
		}
	}
	switch kind {
	case "anthropic_key":
		return "sk-" + "ant-" + noteTok(base, 30, noteURLSafe), true
	case "openai_key":
		return "sk-" + noteTok(base, 32, noteURLSafe), true
	case "github_token":
		return "ghp_" + noteTok(base, 36, noteAlnum), true
	case "gitlab_token":
		return "glpat-" + noteTok(base, 24, noteURLSafe), true
	case "aws_key":
		return "AKI" + "A" + noteTok(base, 16, noteUpper), true
	case "telegram_token":
		return noteTok(base, 9, noteDigits) + ":" + noteTok(base+1, 35, noteURLSafe), true
	case "jwt":
		return "eyJ" + noteTok(base, 20, noteURLSafe) + ".eyJ" + noteTok(base+1, 30, noteURLSafe) +
			"." + noteTok(base+2, 40, noteURLSafe), true
	case "private_key":
		return "-----BEGIN " + "RSA PRIVATE KEY-----\n" + noteTok(base, 64, noteBase64) + "\n" +
			noteTok(base+1, 40, noteBase64) + "\n-----END " + "RSA PRIVATE KEY-----", true
	}
	return "", false
}

// noteRunCLI runs the real note command against the daemon of cfg. It returns
// the exit code, stdout and stderr.
//
// @created-by T017
func noteRunCLI(t *testing.T, cfg config.Config, args ...string) (int, string, string) {
	t.Helper()
	fs := flag.NewFlagSet("note", flag.ContinueOnError)
	fs.SetOutput(&bytes.Buffer{})
	registerNoteFlags(fs)
	if err := fs.Parse(args); err != nil {
		t.Fatalf("parse flags: %v", err)
	}
	var out, errOut bytes.Buffer
	env := cmdEnv{Stdout: &out, Stderr: &errOut, Getenv: func(string) string { return "" }, Config: cfg, Flags: fs}
	code := noteCommand(context.Background(), env, fs.Args())
	return code, out.String(), errOut.String()
}

// noteCardID reads N from "Saved decision #N ..." or "Already saved: ... #N ...".
//
// @created-by T017
func noteCardID(t *testing.T, text string) int64 {
	t.Helper()
	var id int64
	_, rest, ok := strings.Cut(text, "#")
	if !ok {
		t.Fatalf("no card id in %q", text)
	}
	if _, err := fmt.Sscanf(rest, "%d", &id); err != nil {
		t.Fatalf("parse card id in %q: %v", text, err)
	}
	return id
}

// dumpAllText returns every value of every table of the database as text. It
// includes the full-text shadow tables.
//
// @created-by T017
func dumpAllText(t *testing.T, dataDir string) string {
	t.Helper()
	db, err := sql.Open("sqlite", rawStoreDSN(config.StorePath(dataDir)))
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	defer func() { _ = db.Close() }()
	var sb strings.Builder
	for _, tbl := range listTables(t, db) {
		dumpTable(t, db, tbl, &sb)
	}
	return sb.String()
}

// listTables returns the names of all tables of the database.
//
// @created-by T017
func listTables(t *testing.T, db *sql.DB) []string {
	t.Helper()
	rows, err := db.QueryContext(t.Context(), "SELECT name FROM sqlite_master WHERE type = 'table'")
	if err != nil {
		t.Fatalf("list tables: %v", err)
	}
	defer func() { _ = rows.Close() }()
	var tables []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatalf("scan table name: %v", err)
		}
		tables = append(tables, name)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("list tables: %v", err)
	}
	return tables
}

// dumpTable writes every text and blob value of a table to sb.
//
// @created-by T017
func dumpTable(t *testing.T, db *sql.DB, tbl string, sb *strings.Builder) {
	t.Helper()
	rows, err := db.QueryContext(t.Context(), `SELECT * FROM "`+tbl+`"`)
	if err != nil {
		t.Fatalf("select %s: %v", tbl, err)
	}
	defer func() { _ = rows.Close() }()
	cols, err := rows.Columns()
	if err != nil {
		t.Fatalf("columns of %s: %v", tbl, err)
	}
	vals := make([]any, len(cols))
	ptrs := make([]any, len(cols))
	for i := range vals {
		ptrs[i] = &vals[i]
	}
	for rows.Next() {
		if err := rows.Scan(ptrs...); err != nil {
			t.Fatalf("scan %s: %v", tbl, err)
		}
		for _, v := range vals {
			switch x := v.(type) {
			case string:
				sb.WriteString(x)
			case []byte:
				sb.Write(x)
			}
			sb.WriteByte('\n')
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("read %s: %v", tbl, err)
	}
}

// TestNoteCommandEndToEnd runs the note command against a real daemon runtime
// and store: the card is found by search, DecisionRows returns it with the
// reason, the source kind is manual, and a second run is a duplicate.
//
// @created-by T017
// @spec FR-001
// @spec FR-004
func TestNoteCommandEndToEnd(t *testing.T) {
	if testing.Short() {
		t.Skip("end-to-end test starts the daemon runtime")
	}
	cfg := apiTestConfig(t, loopbackPort(t))
	run := startAPIRun(t, cfg)

	args := []string{
		"--decision", "--reason", "Pagination keeps the payload small",
		"--project", "e2e-notes", "--tag", "api",
		"Use", "cursor", "pagination", "for", "the", "listing", "endpoint",
	}
	code, stdout, stderr := noteRunCLI(t, cfg, args...)
	if code != ExitOK {
		t.Fatalf("first note: exit = %d; stdout %q stderr %q", code, stdout, stderr)
	}
	if !strings.HasPrefix(stdout, "Saved decision #") || !strings.Contains(stdout, "in project e2e-notes") {
		t.Fatalf("first note stdout = %q", stdout)
	}
	id := noteCardID(t, stdout)

	code, stdout2, stderr2 := noteRunCLI(t, cfg, args...)
	if code != ExitOK {
		t.Fatalf("second note: exit = %d; stdout %q stderr %q", code, stdout2, stderr2)
	}
	if !strings.HasPrefix(stdout2, "Already saved: decision #") {
		t.Fatalf("second note stdout = %q; want a duplicate answer", stdout2)
	}
	if got := noteCardID(t, stdout2); got != id {
		t.Fatalf("duplicate card id = %d, want %d", got, id)
	}

	st, err := store.Open(t.Context(), config.StorePath(cfg.DataDir), store.ReadOnly)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer func() { _ = st.Close() }()

	match, ok := search.BuildMatch("cursor pagination")
	if !ok {
		t.Fatal("BuildMatch gave no expression")
	}
	cands, err := st.SearchCandidates(t.Context(), store.CandidateQuery{Match: match, Namespace: "personal", Limit: 10})
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	foundHit := false
	for _, c := range cands {
		if c.CardID == id {
			foundHit = true
			if c.Type != "decision" || c.ProjectSlug != "e2e-notes" {
				t.Fatalf("hit = type %q project %q", c.Type, c.ProjectSlug)
			}
		}
	}
	if !foundHit {
		t.Fatalf("search did not find card #%d; hits: %+v", id, cands)
	}

	proj, err := st.ProjectBySlugFold(t.Context(), "", "e2e-notes")
	if err != nil {
		t.Fatalf("project: %v", err)
	}
	rows, err := st.DecisionRows(t.Context(), "personal", "", proj.ID, 10)
	if err != nil {
		t.Fatalf("decision rows: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("decision rows = %d, want 1 (the duplicate must add none): %+v", len(rows), rows)
	}
	if rows[0].ID != id || rows[0].Reason != "Pagination keeps the payload small" {
		t.Fatalf("decision row = id %d reason %q", rows[0].ID, rows[0].Reason)
	}
	if rows[0].SourceKind != "manual" {
		t.Fatalf("source kind = %q, want manual", rows[0].SourceKind)
	}

	if code := run.stop(t); code != ExitOK {
		t.Fatalf("daemon exit code = %d, want 0", code)
	}
}

// TestNoteCommandSecretsEndToEnd sends a note with every secret kind in the
// text, the reason and the tags. No raw secret may reach the store, the log, or
// the command output (SC-004).
//
// @created-by T017
// @spec SC-004
func TestNoteCommandSecretsEndToEnd(t *testing.T) {
	if testing.Short() {
		t.Skip("end-to-end test starts the daemon runtime")
	}
	raw, err := os.ReadFile("../outcome/testdata/notes/secrets.json")
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	var secrets []string
	seen := map[string]bool{}
	expanded := notePlaceholderRe.ReplaceAllStringFunc(string(raw), func(m string) string {
		kind := notePlaceholderRe.FindStringSubmatch(m)[1]
		val, ok := noteFakeSecret(kind)
		if !ok {
			t.Fatalf("unknown secret placeholder kind %q", kind)
		}
		if !seen[kind] {
			seen[kind] = true
			secrets = append(secrets, val)
		}
		enc, err := json.Marshal(val)
		if err != nil {
			t.Fatalf("encode secret: %v", err)
		}
		return string(enc[1 : len(enc)-1])
	})
	var fx struct {
		Type    string   `json:"type"`
		Text    string   `json:"text"`
		Reason  string   `json:"reason"`
		Project string   `json:"project"`
		Tags    []string `json:"tags"`
	}
	if err := json.Unmarshal([]byte(expanded), &fx); err != nil {
		t.Fatalf("decode fixture: %v", err)
	}
	if fx.Type != "decision" || len(secrets) != len(noteSecretKinds) {
		t.Fatalf("fixture: type %q, %d secrets", fx.Type, len(secrets))
	}
	// The secrets to look for: each value, and each line of the private key.
	needles := append([]string(nil), secrets...)
	for _, s := range secrets {
		if strings.Contains(s, "\n") {
			for _, line := range strings.Split(s, "\n") {
				if !strings.HasPrefix(line, "-----") {
					needles = append(needles, line)
				}
			}
		}
	}

	cfg := apiTestConfig(t, loopbackPort(t))
	run := startAPIRun(t, cfg)

	args := []string{"--decision", "--reason", fx.Reason, "--project", fx.Project}
	for _, tag := range fx.Tags {
		args = append(args, "--tag", tag)
	}
	args = append(args, fx.Text)

	code, stdout, stderr := noteRunCLI(t, cfg, args...)
	if code != ExitOK {
		t.Fatalf("note: exit = %d; stdout %q stderr %q", code, stdout, stderr)
	}
	if !strings.HasPrefix(stdout, "Saved decision #") {
		t.Fatalf("note stdout = %q", stdout)
	}
	// A second run gives the duplicate answer; it must not leak either.
	code, stdout2, stderr2 := noteRunCLI(t, cfg, args...)
	if code != ExitOK || !strings.HasPrefix(stdout2, "Already saved: decision #") {
		t.Fatalf("second note: exit = %d; stdout %q stderr %q", code, stdout2, stderr2)
	}

	if code := run.stop(t); code != ExitOK {
		t.Fatalf("daemon exit code = %d, want 0", code)
	}

	logData, err := os.ReadFile(config.LogPath(cfg.DataDir))
	if err != nil {
		t.Fatalf("read log: %v", err)
	}
	places := map[string]string{
		"store":  dumpAllText(t, cfg.DataDir),
		"log":    string(logData),
		"stdout": stdout + stdout2,
		"stderr": stderr + stderr2 + run.stderr.String(),
	}
	for place, text := range places {
		for _, n := range needles {
			if strings.Contains(text, n) {
				t.Errorf("%s holds a raw secret (%d chars, starts %q)", place, len(n), n[:4])
			}
		}
	}
	if !strings.Contains(places["store"], "[REDACTED:") {
		t.Error("store holds no [REDACTED: marker; the secrets were not masked")
	}
}
