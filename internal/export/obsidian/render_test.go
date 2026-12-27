package obsidian

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/shod/memortex/internal/store"
)

// update rewrites the golden files from the renderer output.
//
// @created-by T010
var update = flag.Bool("update", false, "rewrite golden files")

// cardSource returns a source reference with a session record.
//
// @created-by T010
func cardSource(id, title, location string) store.SourceRef {
	return store.SourceRef{
		SourceName:  "claude-code",
		RecordKind:  "session",
		RecordID:    id,
		RecordTitle: title,
		Location:    location,
	}
}

// TestRenderCardGolden compares the rendered card notes with the golden files.
//
// @created-by T010
// @spec FR-003
func TestRenderCardGolden(t *testing.T) {
	cases := []struct {
		name     string
		golden   string
		view     ExportCardView
		badAtoms bool
	}{
		{
			name:   "full card",
			golden: "card_full.md",
			view: ExportCardView{
				Card: store.Card{
					ID:         12,
					Namespace:  "personal",
					Type:       "decision",
					Title:      "Choose FTS5 for search",
					Summary:    "Use FTS5 for card search.",
					Keywords:   "fts5, search",
					Questions:  "Which tokenizer fits?\nHow to rank results?",
					Importance: 2,
					OccurredAt: time.Date(2026, 11, 10, 8, 30, 0, 0, time.UTC),
					AtomsJSON: `[{"type":"decision","text":"Use FTS5 with the unicode61 tokenizer"},` +
						`{"type":"command","text":"go test ./..."},` +
						`{"type":"command","text":"echo ` + "`date`" + `"},` +
						`{"type":"error","text":"no such module: fts5"},` +
						`{"type":"fact","text":"FTS5 ships with the driver"}]`,
				},
				ProjectSlug: "scribe",
				ProjectName: "scribe",
				Source:      cardSource("sess-12", "Search design", "/work/scribe"),
			},
		},
		{
			name:   "card without project",
			golden: "card_no_project.md",
			view: ExportCardView{
				Card: store.Card{
					ID:         7,
					Namespace:  "personal",
					Type:       "note",
					Title:      "A loose note",
					Summary:    "A card without a project.",
					Keywords:   "idea",
					Importance: 1,
					Pinned:     true,
					OccurredAt: time.Date(2026, 1, 2, 23, 59, 0, 0, time.UTC),
					AtomsJSON:  `[{"type":"fact","text":"It has no project"}]`,
				},
				Source: cardSource("sess-7", "", ""),
			},
		},
		{
			name:   "card with empty questions and atoms",
			golden: "card_empty.md",
			view: ExportCardView{
				Card: store.Card{
					ID:         3,
					Namespace:  "personal",
					Type:       "idea",
					Title:      "Bare card",
					Summary:    "Only a summary.",
					Importance: 3,
					OccurredAt: time.Date(2026, 3, 4, 0, 0, 0, 0, time.UTC),
					AtomsJSON:  `[]`,
				},
				ProjectSlug: "scribe",
				ProjectName: "scribe",
				Source:      cardSource("sess-3", "", ""),
			},
		},
		{
			name:     "card with bad atom JSON",
			golden:   "card_bad_atoms.md",
			badAtoms: true,
			view: ExportCardView{
				Card: store.Card{
					ID:         9,
					Namespace:  "personal",
					Type:       "task",
					Title:      "Card with bad atoms",
					Summary:    "The atom JSON is broken.",
					Keywords:   "broken",
					Questions:  "Still shown?",
					Importance: 2,
					OccurredAt: time.Date(2026, 5, 6, 12, 0, 0, 0, time.UTC),
					AtomsJSON:  `{not json`,
				},
				ProjectSlug: "scribe",
				ProjectName: "scribe",
				Source:      cardSource("sess-9", "", ""),
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			note := RenderCard(tc.view)
			path := filepath.Join("testdata", "golden", tc.golden)
			if *update {
				if err := os.WriteFile(path, note.Body, 0o600); err != nil {
					t.Fatalf("write golden: %v", err)
				}
			}
			want, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("read golden: %v", err)
			}
			if !bytes.Equal(note.Body, want) {
				t.Errorf("body differs from %s\n--- got ---\n%s\n--- want ---\n%s", tc.golden, note.Body, want)
			}
			if bytes.Contains(note.Body, []byte("\r")) {
				t.Errorf("body has a CR byte; line ends must be LF")
			}
			sum := sha256.Sum256(note.Body)
			if wantHash := hex.EncodeToString(sum[:]); note.Hash != wantHash {
				t.Errorf("Hash = %q, want SHA-256 of Body %q", note.Hash, wantHash)
			}
			if note.BadAtoms != tc.badAtoms {
				t.Errorf("BadAtoms = %v, want %v", note.BadAtoms, tc.badAtoms)
			}
		})
	}
}

// checkGolden compares a note body with a golden file and checks the LF line
// ends and the hash.
//
// @created-by T014
func checkGolden(t *testing.T, note Note, golden string) {
	t.Helper()
	path := filepath.Join("testdata", "golden", golden)
	if *update {
		if err := os.WriteFile(path, note.Body, 0o600); err != nil {
			t.Fatalf("write golden: %v", err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read golden: %v", err)
	}
	if !bytes.Equal(note.Body, want) {
		t.Errorf("body differs from %s\n--- got ---\n%s\n--- want ---\n%s", golden, note.Body, want)
	}
	if bytes.Contains(note.Body, []byte("\r")) {
		t.Errorf("body has a CR byte; line ends must be LF")
	}
	sum := sha256.Sum256(note.Body)
	if wantHash := hex.EncodeToString(sum[:]); note.Hash != wantHash {
		t.Errorf("Hash = %q, want SHA-256 of Body %q", note.Hash, wantHash)
	}
}

// TestRenderCardLinksGolden checks the Related and Entities sections, the
// entities property, the project line and the link display text rules.
//
// @created-by T014
// @spec FR-005
func TestRenderCardLinksGolden(t *testing.T) {
	v := ExportCardView{
		Card: store.Card{
			ID:         12,
			Namespace:  "personal",
			Type:       "decision",
			Title:      "Choose FTS5 for search",
			Summary:    "Use FTS5 for card search.",
			Keywords:   "fts5",
			Importance: 2,
			OccurredAt: time.Date(2026, 11, 10, 8, 30, 0, 0, time.UTC),
			AtomsJSON:  `[]`,
		},
		ProjectSlug: "scribe",
		ProjectName: "scribe",
		ProjectLink: "scribe (project)",
		Source:      cardSource("sess-12", "", ""),
		// Not sorted on purpose: the renderer sorts by relation, then title.
		Related: []RelatedLink{
			{LinkName: "Old search plan (c3)", Title: "Old search plan", Relation: "supersedes", Incoming: true},
			{LinkName: "Fix FTS5 prefix query (c15)", Title: "Fix FTS5 prefix query", Relation: "fixes"},
			{LinkName: "Add a b tokenizer (c20)", Title: "Add a|b tokenizer", Relation: "fixes"},
		},
		Entities: []EntityLink{
			{LinkName: "SQLite (tech)", Display: "SQLite"},
			{LinkName: "C 1 x (tech)", Display: "C[1]x"},
		},
	}
	checkGolden(t, RenderCard(v), "card_links.md")
}

// TestRenderEntityGolden checks the entity note. It lists no cards.
//
// @created-by T014
// @spec FR-003
func TestRenderEntityGolden(t *testing.T) {
	note := RenderEntity(EntityView{ID: 42, Kind: "tech", Display: "SQLite", LinkName: "SQLite (tech)"})
	if note.Kind != KindEntity {
		t.Errorf("Kind = %q, want %q", note.Kind, KindEntity)
	}
	if note.Key != "entity:42" {
		t.Errorf("Key = %q, want entity:42", note.Key)
	}
	if note.RelPath != "entities/SQLite (tech).md" {
		t.Errorf("RelPath = %q, want entities/SQLite (tech).md", note.RelPath)
	}
	if note.LinkName != "SQLite (tech)" {
		t.Errorf("LinkName = %q, want SQLite (tech)", note.LinkName)
	}
	checkGolden(t, note, "entity.md")
}

// TestRenderProjectGolden checks the project note.
//
// @created-by T014
// @spec FR-003
func TestRenderProjectGolden(t *testing.T) {
	note := RenderProject(ProjectView{ID: 3, Slug: "scribe", Name: "scribe", Namespace: "personal", LinkName: "scribe (project)"})
	if note.Kind != KindProject {
		t.Errorf("Kind = %q, want %q", note.Kind, KindProject)
	}
	if note.Key != "project:3" {
		t.Errorf("Key = %q, want project:3", note.Key)
	}
	if note.RelPath != "projects/scribe (project).md" {
		t.Errorf("RelPath = %q, want projects/scribe (project).md", note.RelPath)
	}
	if note.LinkName != "scribe (project)" {
		t.Errorf("LinkName = %q, want scribe (project)", note.LinkName)
	}
	checkGolden(t, note, "project.md")
}

// TestBuildNameTableProjectClash checks that projects whose names differ only
// by case or by forbidden characters get different note names.
//
// @created-by T015
// @spec FR-009
func TestBuildNameTableProjectClash(t *testing.T) {
	snap := store.ExportSnapshot{Projects: []store.ExportProject{
		{ID: 7, Slug: "scribe-2", Name: "scribe"},
		{ID: 3, Slug: "scribe", Name: "Scribe"},
		{ID: 9, Slug: "a-b", Name: "a/b"},
		{ID: 8, Slug: "a-b-2", Name: "a b"},
	}}
	tbl := buildNameTable(snap)
	want := map[int64]string{
		3: "Scribe (project)",
		7: "scribe (project 7)",
		8: "a b (project)",
		9: "a b (project 9)",
	}
	for id, w := range want {
		if got := tbl.Projects[id]; got != w {
			t.Errorf("project %d name = %q, want %q", id, got, w)
		}
	}
}

// TestRenderCardDropsMissingTargets checks that a link without a target name
// is not written (FR-008).
//
// @created-by T015
// @spec FR-008
func TestRenderCardDropsMissingTargets(t *testing.T) {
	v := ExportCardView{
		Card:     store.Card{ID: 1, Title: "T", AtomsJSON: `[]`, OccurredAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)},
		Related:  []RelatedLink{{LinkName: "", Title: "Gone", Relation: "fixes"}},
		Entities: []EntityLink{{LinkName: "", Display: "Gone"}},
	}
	body := string(RenderCard(v).Body)
	for _, bad := range []string{"## Related", "## Entities", "Gone"} {
		if strings.Contains(body, bad) {
			t.Errorf("body contains %q, want it dropped:\n%s", bad, body)
		}
	}
}

// syncOrigin is the instance id of the own instance in the sync tests.
//
// @created-by T018
const syncOrigin = "01JCX4ZK8Q2M7N3P5R6S8T9V0W"

// syncBodyHash returns the hex SHA-256 of all bytes after the closing ---
// line of the frontmatter.
//
// @created-by T018
func syncBodyHash(t *testing.T, note []byte) string {
	t.Helper()
	const closing = "\n---\n"
	i := bytes.Index(note, []byte(closing))
	if i < 0 {
		t.Fatalf("no closing --- line in the note")
	}
	sum := sha256.Sum256(note[i+len(closing):])
	return hex.EncodeToString(sum[:])
}

// TestRenderCardSyncGolden checks the sync mode of RenderCard against the
// golden files: the machine fields, the manual outgoing links, the file name
// and the body hash.
//
// @created-by T018
// @spec FR-006
// @spec FR-012
func TestRenderCardSyncGolden(t *testing.T) {
	cases := []struct {
		name    string
		golden  string
		wantRel string
		view    ExportCardView
	}{
		{
			name:    "card with project, entities and links",
			golden:  "sync_card_full.md",
			wantRel: "cards/scribe/01JCX5A0000000000000000000.md",
			view: ExportCardView{
				Card: store.Card{
					ID:         12,
					UID:        "01JCX5A0000000000000000000",
					Origin:     syncOrigin,
					Namespace:  "personal",
					Type:       "decision",
					Title:      "Choose FTS5 for search",
					Summary:    "Use FTS5 for card search.\nSecond line.",
					Keywords:   "fts5, search",
					Questions:  "Why FTS5?\nHow to rank?",
					AtomsJSON:  `[{"type":"decision","text":"Use FTS5"}]`,
					Importance: 2,
					Pinned:     true,
					// A non-UTC zone: the sync mode must write UTC.
					OccurredAt: time.Date(2026, 11, 10, 16, 3, 22, 120_000_000, time.FixedZone("CEST", 2*3600)),
				},
				ProjectSlug: "scribe",
				ProjectName: "Scribe App",
				ProjectLink: "Scribe App (project)",
				Source:      cardSource("sess-12", "Search design", "/work/scribe"),
				// An automatic link: it shows in the body but never in links.
				Related: []RelatedLink{
					{LinkName: "Old plan (c3)", Title: "Old plan", Relation: "supersedes", Incoming: true},
				},
				Entities: []EntityLink{{LinkName: "SQLite (tech)", Display: "SQLite", Kind: "tech"}},
				SyncLinks: []SyncLink{
					{Relation: "fixes", TargetUID: "01JCX5B0000000000000000000", TargetOrigin: syncOrigin},
					{Relation: "relates", TargetUID: "01JCY1C0000000000000000000", TargetOrigin: "01JCY0A1B2C3D4E5F6G7H8J9K0"},
				},
			},
		},
		{
			name:    "card without project",
			golden:  "sync_card_no_project.md",
			wantRel: "cards/_no-project/01JCX5C0000000000000000000.md",
			view: ExportCardView{
				Card: store.Card{
					ID:         7,
					UID:        "01JCX5C0000000000000000000",
					Origin:     syncOrigin,
					Namespace:  "personal",
					Type:       "note",
					Title:      "A loose note",
					Summary:    "A card without a project.",
					Importance: 1,
					OccurredAt: time.Date(2026, 1, 2, 23, 59, 0, 0, time.UTC),
					AtomsJSON:  `[]`,
				},
				Source: cardSource("sess-7", "", ""),
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			note := RenderCard(tc.view, RenderOptions{Sync: true})
			if note.RelPath != tc.wantRel {
				t.Errorf("RelPath = %q, want %q", note.RelPath, tc.wantRel)
			}
			want, err := os.ReadFile(filepath.Join("testdata", tc.golden))
			if err != nil {
				t.Fatalf("read golden: %v", err)
			}
			if !bytes.Equal(note.Body, want) {
				t.Errorf("body differs from %s\n--- got ---\n%s\n--- want ---\n%s", tc.golden, note.Body, want)
			}
			if bytes.Contains(note.Body, []byte("\r")) {
				t.Errorf("body has a CR byte; line ends must be LF")
			}
			// The golden file must carry the hash of its own body part.
			wantHash := syncBodyHash(t, want)
			if !bytes.Contains(want, []byte(`body_sha256: "`+wantHash+`"`)) {
				t.Errorf("golden %s does not carry body_sha256 %s", tc.golden, wantHash)
			}
			if !bytes.Contains(note.Body, []byte(`body_sha256: "`+syncBodyHash(t, note.Body)+`"`)) {
				t.Errorf("body_sha256 does not match the bytes after the closing --- line")
			}
			sum := sha256.Sum256(note.Body)
			if h := hex.EncodeToString(sum[:]); note.Hash != h {
				t.Errorf("Hash = %q, want SHA-256 of Body %q", note.Hash, h)
			}
		})
	}
}

// TestRenderCardSyncOffKeepsGolden checks that a zero RenderOptions value
// leaves the output byte-equal to the plain mode, even when the card has a
// uid and an origin.
//
// @created-by T018
// @spec FR-006
func TestRenderCardSyncOffKeepsGolden(t *testing.T) {
	v := ExportCardView{
		Card: store.Card{
			ID:         7,
			UID:        "01JCX5C0000000000000000000",
			Origin:     syncOrigin,
			Namespace:  "personal",
			Type:       "note",
			Title:      "A loose note",
			Summary:    "A card without a project.",
			Keywords:   "idea",
			Importance: 1,
			Pinned:     true,
			OccurredAt: time.Date(2026, 1, 2, 23, 59, 0, 0, time.UTC),
			AtomsJSON:  `[{"type":"fact","text":"It has no project"}]`,
		},
		Source:    cardSource("sess-7", "", ""),
		SyncLinks: []SyncLink{{Relation: "fixes", TargetUID: "01JCX5B0000000000000000000", TargetOrigin: syncOrigin}},
	}
	plain := RenderCard(v)
	checkGolden(t, plain, "card_no_project.md")
	if off := RenderCard(v, RenderOptions{}); !bytes.Equal(off.Body, plain.Body) || off.RelPath != plain.RelPath {
		t.Errorf("RenderOptions{} changed the output; it must equal the plain mode")
	}
}
