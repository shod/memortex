package mcpserver

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/shod/memortex/internal/store"
)

// golden reads a golden file from testdata.
func golden(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatalf("read golden %s: %v", name, err)
	}
	return string(b)
}

// TestFormatShortCard pins the text form of a short card. A card without a
// project leaves the project field out, so there is no double separator.
//
// @created-by T009
func TestFormatShortCard(t *testing.T) {
	tests := []struct {
		name   string
		card   ShortCard
		golden string
	}{
		{
			name: "with project",
			card: ShortCard{
				ID: 42, Title: "SQLite chosen over Postgres",
				Summary: "One-file database, no server, FTS5 for search.",
				Type:    "decision", Project: "acme-store", Date: "2026-11-03",
			},
			golden: "short_card.golden",
		},
		{
			name: "no project leaves the field out",
			card: ShortCard{
				ID: 7, Title: "Loose idea", Summary: "A card without a project.",
				Type: "note", Project: "", Date: "2026-11-03",
			},
			golden: "short_card_no_project.golden",
		},
		{
			name: "long non-ASCII summary is cut",
			card: toShortCard(store.ShortCardRow{
				ID: 9, Title: "Long note", Summary: strings.Repeat("é", 450),
				Type: "note", Project: "acme-store",
				OccurredAt: time.Date(2026, 11, 3, 12, 0, 0, 0, time.UTC),
			}),
			golden: "short_card_cut.golden",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := formatShortCard(tc.card)
			if want := golden(t, tc.golden); got != want {
				t.Errorf("formatShortCard mismatch\n got: %q\nwant: %q", got, want)
			}
		})
	}
}

// TestToShortCard checks the row conversion: summary cut and UTC date.
//
// @created-by T009
func TestToShortCard(t *testing.T) {
	moscow := time.FixedZone("MSK", 3*3600)
	tests := []struct {
		name        string
		summary     string
		at          time.Time
		wantSummary string
		wantDate    string
	}{
		{"short summary kept", "Short.", time.Date(2026, 11, 3, 10, 0, 0, 0, time.UTC), "Short.", "2026-11-03"},
		{"exactly 400 runes kept", strings.Repeat("é", 400), time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC), strings.Repeat("é", 400), "2026-01-02"},
		{"401 runes cut", strings.Repeat("é", 401), time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC), strings.Repeat("é", 400) + "…", "2026-01-02"},
		{"date uses UTC", "x", time.Date(2026, 11, 4, 1, 30, 0, 0, moscow), "x", "2026-11-03"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := toShortCard(store.ShortCardRow{
				ID: 1, Title: "T", Summary: tc.summary, Type: "note", OccurredAt: tc.at,
			})
			if got.Summary != tc.wantSummary {
				t.Errorf("summary = %d runes %q, want %d runes", utf8.RuneCountInString(got.Summary), got.Summary, utf8.RuneCountInString(tc.wantSummary))
			}
			if got.Date != tc.wantDate {
				t.Errorf("date = %q, want %q", got.Date, tc.wantDate)
			}
		})
	}
}

// TestShortCardJSONFields pins the JSON field names of ShortCard.
//
// @created-by T009
func TestShortCardJSONFields(t *testing.T) {
	b, err := json.Marshal(ShortCard{ID: 1, Title: "t", Summary: "s", Type: "note", Project: "p", Date: "2026-11-03"})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	want := []string{"id", "title", "summary", "type", "project", "date", "scope"}
	if len(m) != len(want) {
		t.Errorf("got %d fields %v, want %v", len(m), m, want)
	}
	for _, k := range want {
		if _, ok := m[k]; !ok {
			t.Errorf("missing JSON field %q in %s", k, b)
		}
	}
}

// TestGetCardTextOrigin checks FR-017: the get_card text has the line
// "Origin: cloudpc" for a card of another instance and no Origin line for an own card.
//
// @created-by T039
// @spec FR-017
func TestGetCardTextOrigin(t *testing.T) {
	st := newStore(t)
	own := seedCards(t, st, []store.Card{relatedCard("own card", 1)})[0]

	const instanceID, uid, rel = "01J000000000000000000000C9", "01K0000000000000000000T039", "cards/foreign.md"
	at := time.Date(2026, 10, 2, 9, 0, 0, 0, time.UTC)
	_, err := st.ApplyImport(t.Context(), store.ImportBatch{
		Instance: store.ImportInstance{ID: instanceID, Name: "cloudpc", Folder: "cloudpc--" + instanceID},
		Cards: []store.ImportCard{{
			UID: uid, OccurredAt: at, Type: "note", Namespace: "personal", Title: "foreign card",
			Summary: "foreign summary", AtomsJSON: "[]", Importance: 2, Hash: "hash-t039", RelPath: rel,
		}},
		Files: []store.SyncFile{{InstanceID: instanceID, RelPath: rel, Size: 10, MTime: at, Hash: "hash-t039", UID: uid}},
	})
	if err != nil {
		t.Fatalf("ApplyImport: %v", err)
	}
	cards, _, err := st.CardPage(t.Context(), store.CardPageQuery{Limit: 100})
	if err != nil {
		t.Fatalf("CardPage: %v", err)
	}
	var foreignID int64
	for _, c := range cards {
		if c.Title == "foreign card" {
			foreignID = c.ID
		}
	}
	if foreignID == 0 {
		t.Fatal("imported foreign card not found")
	}

	foreignText, _ := getCard(t, st, foreignID)
	if !strings.Contains(foreignText, "\nOrigin: cloudpc\n") {
		t.Errorf("foreign card text has no line %q:\n%s", "Origin: cloudpc", foreignText)
	}
	ownText, _ := getCard(t, st, own.ID)
	if strings.Contains(ownText, "Origin:") {
		t.Errorf("own card text has an Origin line:\n%s", ownText)
	}
}
