package brainsync

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/internal/store/storetest"
	"github.com/shod/memortex/pkg/redact"
)

// secretsForeignID is the instance id of the hand-made foreign folder.
const secretsForeignID = "01JTESTCCCCCCCCCCCCCCCCCC1"

// secretSample is one sample of one secret type of pkg/redact.
type secretSample struct {
	marker string   // marker name that must appear after redaction
	text   string   // the sample as it is written into a field
	raw    []string // raw values that must never reach a file or the database
}

// secretTok builds a deterministic token at run time from an alphabet, so no
// secret scanner sees one literal (research R9).
func secretTok(offset, n int, alphabet string) string {
	var b strings.Builder
	for i := range n {
		b.WriteByte(alphabet[(i*7+offset*5+3)%len(alphabet)])
	}
	return b.String()
}

const (
	secAlnum  = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	secUpper  = "ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	secDigits = "0123456789"
)

// secretSamples returns one single-line sample for every rule of pkg/redact.
// The list is a copy of secretSamples in internal/export/obsidian/secrets_test.go:
// a _test.go helper cannot be imported from another package.
func secretSamples() []secretSample {
	pemBody := secretTok(1, 48, secAlnum)
	jwtHead, jwtBody, jwtSig := secretTok(2, 20, secAlnum), secretTok(3, 24, secAlnum), secretTok(4, 30, secAlnum)
	jwt := "ey" + "J" + jwtHead + ".ey" + "J" + jwtBody + "." + jwtSig
	anthropic := "sk-" + "ant-" + secretTok(5, 30, secAlnum)
	openai := "sk-" + "proj-" + secretTok(6, 30, secAlnum)
	github := "gh" + "p_" + secretTok(7, 36, secAlnum)
	gitlab := "gl" + "pat-" + secretTok(8, 24, secAlnum)
	aws := "AK" + "IA" + secretTok(9, 16, secUpper)
	tgID, tgTail := secretTok(10, 9, secDigits), secretTok(11, 35, secAlnum)
	telegram := tgID + ":" + tgTail
	dbPass := "pw" + secretTok(12, 10, secAlnum)
	envVal := "hunter" + "2hunter" + "2"
	entropy := secretTok(13, 40, secAlnum)

	return []secretSample{
		{"private_key", "-----BEGIN " + "PRIVATE KEY----- " + pemBody + " -----END " + "PRIVATE KEY-----", []string{pemBody}},
		{"jwt", jwt, []string{jwt, jwtHead, jwtBody, jwtSig}},
		{"anthropic_key", anthropic, []string{anthropic}},
		{"openai_key", openai, []string{openai}},
		{"github_token", github, []string{github}},
		{"gitlab_token", gitlab, []string{gitlab}},
		{"aws_key", aws, []string{aws}},
		{"telegram_token", telegram, []string{telegram, tgTail}},
		{"password", "postgres://" + "svc:" + dbPass + "@db.local/app", []string{dbPass}},
		{"env_secret", "--api-" + "token " + envVal, []string{envVal}},
		{"high_entropy", entropy, []string{entropy}},
	}
}

// secretBundle joins every sample on one line behind a label.
func secretBundle(label string, samples []secretSample) string {
	parts := []string{label}
	for _, s := range samples {
		parts = append(parts, s.text)
	}
	return strings.Join(parts, " ")
}

// secretRaws returns every raw secret value of the samples.
func secretRaws(samples []secretSample) []string {
	var raws []string
	for _, s := range samples {
		raws = append(raws, s.raw...)
	}
	return raws
}

// TestSecretsNeverReachSyncFolderOrDatabase is the end-to-end check of SC-005:
// cards that hold every secret type of pkg/redact leave no secret in the
// instance folder after the export, and a hand-made foreign note with the raw
// secrets imports with no secret in the database.
//
// @created-by T059
// @spec SC-005
func TestSecretsNeverReachSyncFolderOrDatabase(t *testing.T) {
	ctx := t.Context()
	samples := secretSamples()
	raws := secretRaws(samples)

	// Self-check: each sample is a real secret for the built-in rules.
	for _, s := range samples {
		res := redact.Default().Redact(s.text)
		if res.Total == 0 || !strings.Contains(res.Text, "[REDACTED:"+s.marker+"]") {
			t.Fatalf("sample %q is not masked by pkg/redact: %q", s.marker, res.Text)
		}
	}

	syncDir := t.TempDir()
	instA := Instance{ID: instanceAID, Name: "alpha"}
	instB := Instance{ID: instanceBID, Name: "beta"}
	foreign := Instance{ID: secretsForeignID, Name: "gamma"}
	a := storetest.NewWithInstance(t, instA.ID)
	b := storetest.NewWithInstance(t, instB.ID)

	// Store A holds the raw secrets (the seed bypasses the pipeline redaction).
	atoms, err := json.Marshal([]map[string]string{
		{"type": "fact", "text": secretBundle("atom", samples)},
	})
	if err != nil {
		t.Fatal(err)
	}
	storetest.SeedCards(t, a, []store.Card{{
		Type:       "note",
		Title:      secretBundle("title", samples),
		Summary:    secretBundle("summary", samples),
		Keywords:   secretBundle("keywords", samples),
		Questions:  secretBundle("questions", samples),
		AtomsJSON:  string(atoms),
		AtomsText:  secretBundle("atom", samples),
		Importance: 2,
	}}, "secrets")

	// A hand-made foreign note holds the raw secrets too.
	dir := writeScanHeader(t, syncDir, foreign)
	fields := noteTestFields()
	fields = withField(fields, "uid", strconv.Quote(scanTestUID(1)))
	fields = withField(fields, "origin", strconv.Quote(foreign.ID))
	fields = withField(fields, "title", strconv.Quote(secretBundle("title", samples)))
	fields = withField(fields, "summary", strconv.Quote(secretBundle("summary", samples)))
	fields = append(fields,
		noteField{"keywords_raw", strconv.Quote(secretBundle("keywords", samples))},
		noteField{"questions_raw", strconv.Quote(secretBundle("questions", samples))},
		noteField{"atoms_json", strconv.Quote(string(atoms))},
	)
	writeScanFile(t, filepath.Join(dir, "cards", "foreign", scanTestUID(1)+".md"),
		buildNote(fields, "\n# Foreign\n\nBody text.\n"))

	// A exports; no file of its instance folder holds a secret.
	repA, err := Run(ctx, exchangeDeps(a, instA, syncDir))
	if err != nil {
		t.Fatalf("Run on A: %v", err)
	}
	if repA.Export.Notes.Failed != 0 {
		t.Fatalf("export failed %d notes: %v", repA.Export.Notes.Failed, repA.Export.Notes.Failures)
	}
	folder := filepath.Join(syncDir, FolderName(instA))
	files := 0
	markers := map[string]bool{}
	err = filepath.WalkDir(folder, func(p string, d fs.DirEntry, werr error) error {
		if werr != nil {
			return werr
		}
		rel, rerr := filepath.Rel(folder, p)
		if rerr != nil || rel == "." {
			return rerr
		}
		for _, raw := range raws {
			if strings.Contains(filepath.ToSlash(rel), raw) {
				t.Errorf("secret value left in the path %q", rel)
			}
		}
		if d.IsDir() {
			return nil
		}
		files++
		data, rerr := os.ReadFile(p)
		if rerr != nil {
			return rerr
		}
		text := string(data)
		for _, raw := range raws {
			if strings.Contains(text, raw) {
				t.Errorf("secret value left in the file %q", filepath.ToSlash(rel))
			}
		}
		for _, s := range samples {
			if strings.Contains(text, "[REDACTED:"+s.marker+"]") {
				markers[s.marker] = true
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk: %v", err)
	}
	if files == 0 {
		t.Fatal("the export wrote no file")
	}
	for _, s := range samples {
		if !markers[s.marker] {
			t.Errorf("no [REDACTED:%s] marker in the instance folder", s.marker)
		}
	}

	// B imports the card of A and the foreign note; the database holds no secret.
	repB, err := Run(ctx, exchangeDeps(b, instB, syncDir))
	if err != nil {
		t.Fatalf("Run on B: %v", err)
	}
	if repB.Import.Created != 2 {
		t.Fatalf("B created %d cards, want 2 (report %+v, warnings %+v)", repB.Import.Created, repB.Import, repB.Warnings)
	}
	if got := importedCards(t, b, foreign.ID); len(got) != 1 {
		t.Fatalf("B holds %d cards of the foreign instance, want 1", len(got))
	}
	all, err := b.ListCards(ctx, store.CardFilter{})
	if err != nil {
		t.Fatalf("ListCards: %v", err)
	}
	for _, c := range all {
		for name, text := range map[string]string{
			"title": c.Title, "summary": c.Summary, "keywords": c.Keywords,
			"questions": c.Questions, "atoms_json": c.AtomsJSON, "atoms_text": c.AtomsText,
		} {
			for _, raw := range raws {
				if strings.Contains(text, raw) {
					t.Errorf("secret value in %s of card %s (origin %s)", name, c.UID, c.Origin)
				}
			}
			if n := redact.Default().Redact(text).Total; n != 0 {
				t.Errorf("redact still finds %d secrets in %s of card %s", n, name, c.UID)
			}
		}
	}
}
