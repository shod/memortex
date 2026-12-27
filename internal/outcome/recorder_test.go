package outcome

import (
	"database/sql"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/internal/store/storetest"
	"github.com/shod/memortex/pkg/redact"
)

// newTestRecorder returns a recorder on a real temp store and the store path.
//
// @created-by T039
func newTestRecorder(t *testing.T) (*Recorder, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "brain.sqlite")
	st, err := store.Open(t.Context(), path, store.ReadWrite, storetest.WithInstance())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return &Recorder{
		Store:    st,
		Redactor: redact.Default(),
		Now:      func() time.Time { return buildAt },
	}, path
}

// countRows returns the number of rows of a table.
func countRows(t *testing.T, db *sql.DB, table string) int {
	t.Helper()
	var n int
	if err := db.QueryRowContext(t.Context(), "SELECT count(*) FROM "+table).Scan(&n); err != nil {
		t.Fatalf("count %s: %v", table, err)
	}
	return n
}

// TestRecordSecretsNotStored checks SC-004: no secret reaches cards, items or entities.
//
// @created-by T039
// @spec FR-044
func TestRecordSecretsNotStored(t *testing.T) {
	rec, path := newTestRecorder(t)
	in, secrets := loadSecretsInput(t, 1)

	ids, problems, err := rec.Record(t.Context(), in)
	if err != nil || len(problems) > 0 {
		t.Fatalf("Record: problems = %+v, err = %v", problems, err)
	}
	if ids.OutcomeCardID == 0 || len(ids.DecisionCardIDs) != 1 {
		t.Fatalf("ids = %+v", ids)
	}

	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer func() { _ = db.Close() }()

	stored := 0
	for _, table := range []string{"cards", "items", "entities"} {
		stored += scanForSecrets(t, db, table, secrets)
	}
	if stored == 0 {
		t.Fatal("nothing was scanned")
	}

	var summary string
	if err := db.QueryRowContext(t.Context(), "SELECT summary FROM cards WHERE seq = 0").Scan(&summary); err != nil {
		t.Fatalf("read summary: %v", err)
	}
	if !strings.Contains(summary, "[REDACTED:") {
		t.Errorf("summary has no redaction marker: %q", summary)
	}
}

// TestRecordInvalidStoresNothing checks that invalid input gives field problems and no rows.
//
// @created-by T039
// @spec FR-043
func TestRecordInvalidStoresNothing(t *testing.T) {
	rec, path := newTestRecorder(t)

	ids, problems, err := rec.Record(t.Context(), Input{Project: "p"})
	if err != nil {
		t.Fatalf("Record: %v", err)
	}
	if len(problems) == 0 {
		t.Fatal("want field problems for an empty summary")
	}
	if ids.OutcomeCardID != 0 || ids.Duplicate {
		t.Errorf("ids = %+v, want zero", ids)
	}

	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer func() { _ = db.Close() }()
	for _, table := range []string{"items", "cards"} {
		if n := countRows(t, db, table); n != 0 {
			t.Errorf("%s has %d rows, want 0", table, n)
		}
	}
}

// TestRecordDuplicate checks that the same outcome twice gives the same ids.
//
// @created-by T039
// @spec FR-043
func TestRecordDuplicate(t *testing.T) {
	rec, path := newTestRecorder(t)
	in := loadInput(t, "valid.json")

	first, problems, err := rec.Record(t.Context(), in)
	if err != nil || len(problems) > 0 {
		t.Fatalf("first Record: problems = %+v, err = %v", problems, err)
	}
	if first.Duplicate {
		t.Error("first call must not be a duplicate")
	}
	second, problems, err := rec.Record(t.Context(), in)
	if err != nil || len(problems) > 0 {
		t.Fatalf("second Record: problems = %+v, err = %v", problems, err)
	}
	if !second.Duplicate {
		t.Error("second call must be a duplicate")
	}
	if second.OutcomeCardID != first.OutcomeCardID ||
		fmt.Sprint(second.DecisionCardIDs) != fmt.Sprint(first.DecisionCardIDs) {
		t.Errorf("ids differ: %+v vs %+v", first, second)
	}

	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer func() { _ = db.Close() }()
	if n := countRows(t, db, "cards"); n != 3 {
		t.Errorf("cards = %d, want 3", n)
	}
}

// scanForSecrets reads every text column of a table and reports each secret
// found. It returns the number of rows scanned.
//
// @created-by T039
func scanForSecrets(t *testing.T, db *sql.DB, table string, secrets []string) int {
	t.Helper()
	rows, err := db.QueryContext(t.Context(), "SELECT * FROM "+table)
	if err != nil {
		t.Fatalf("select %s: %v", table, err)
	}
	defer func() { _ = rows.Close() }()
	cols, err := rows.Columns()
	if err != nil {
		t.Fatalf("columns %s: %v", table, err)
	}
	n := 0
	for rows.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			t.Fatalf("scan %s: %v", table, err)
		}
		n++
		for i, v := range vals {
			var text string
			switch x := v.(type) {
			case string:
				text = x
			case []byte:
				text = string(x)
			default:
				continue
			}
			for _, s := range secrets {
				if strings.Contains(text, s) {
					t.Errorf("%s.%s holds a secret (%d bytes)", table, cols[i], len(s))
				}
			}
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("rows %s: %v", table, err)
	}
	return n
}

// TestRecordProjectNormalized checks that the project slug is trimmed and
// lower-cased, so "Stargazer" and " stargazer " are one project (research R4).
//
// @created-by T039
// @spec FR-043, FR-044
func TestRecordProjectNormalized(t *testing.T) {
	rec, path := newTestRecorder(t)
	in := loadInput(t, "valid.json")

	in.Project = "Stargazer"
	first, problems, err := rec.Record(t.Context(), in)
	if err != nil || len(problems) > 0 {
		t.Fatalf("first Record: problems = %+v, err = %v", problems, err)
	}
	in.Project = " stargazer "
	second, problems, err := rec.Record(t.Context(), in)
	if err != nil || len(problems) > 0 {
		t.Fatalf("second Record: problems = %+v, err = %v", problems, err)
	}
	if first.Duplicate || !second.Duplicate {
		t.Errorf("duplicate flags = %v/%v, want false/true", first.Duplicate, second.Duplicate)
	}
	if second.OutcomeCardID != first.OutcomeCardID ||
		fmt.Sprint(second.DecisionCardIDs) != fmt.Sprint(first.DecisionCardIDs) {
		t.Errorf("ids differ: %+v vs %+v", first, second)
	}

	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer func() { _ = db.Close() }()
	if n := countRows(t, db, "projects"); n != 1 {
		t.Errorf("projects = %d, want 1", n)
	}
	var slug string
	if err := db.QueryRowContext(t.Context(), "SELECT slug FROM projects").Scan(&slug); err != nil {
		t.Fatalf("read slug: %v", err)
	}
	if slug != "stargazer" {
		t.Errorf("slug = %q, want stargazer", slug)
	}
}
