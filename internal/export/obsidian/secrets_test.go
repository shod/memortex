package obsidian

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/pkg/redact"
)

// secretSample is one sample of one secret type of pkg/redact.
type secretSample struct {
	marker string   // marker name that must appear after redaction
	text   string   // the sample as it is written into a field
	raw    []string // raw values that must never reach a file
}

// secretTok builds a deterministic token at run time from an alphabet, so no
// secret scanner sees one literal. step must be coprime with len(alphabet).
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
// All tokens are built from parts at run time.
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

// bundle joins every sample on one line, behind a field label. The label makes
// every field value (and so every file name) unique.
func bundle(label string, samples []secretSample) string {
	parts := []string{label}
	for _, s := range samples {
		parts = append(parts, s.text)
	}
	return strings.Join(parts, " ")
}

// multiBundle is bundle plus env-style NAME=value lines, so line-anchored
// rules are tested too. The second line starts with export, the third is a
// plain NAME=value line.
func multiBundle(label string, samples []secretSample) (string, []string) {
	v1 := "hunter" + "3hunter" + "3"
	v2 := "abcdef" + "654321"
	text := bundle(label, samples) +
		"\nexport DB_PASS" + "WORD=" + v1 +
		"\nMY_API_" + "TOKEN=" + v2 + "\nend"
	return text, []string{v1, v2}
}

// TestExportSecretsEveryTypeEveryField puts one sample of each secret type of
// pkg/redact into every text field that reaches a file, exports, and
// reads every file and every path. No raw secret may appear, and the markers
// must (SC-005, FR-017).
//
// @created-by T024
// @spec FR-017
// @spec SC-005
func TestExportSecretsEveryTypeEveryField(t *testing.T) {
	samples := secretSamples()

	// Self-check: each sample is a real secret for the built-in rules.
	var raws []string
	for _, s := range samples {
		res := redact.Default().Redact(s.text)
		if res.Total == 0 || !strings.Contains(res.Text, "[REDACTED:"+s.marker+"]") {
			t.Fatalf("sample %q is not masked by pkg/redact: %q", s.marker, res.Text)
		}
		raws = append(raws, s.raw...)
	}

	multi, extra := multiBundle("multi", samples)
	raws = append(raws, extra...)

	atoms, err := json.Marshal([]map[string]string{
		{"type": bundle("atomtype", samples), "text": multi},
		{"type": "fact", "text": bundle("atomtext", samples)},
	})
	if err != nil {
		t.Fatal(err)
	}

	pid := int64(1)
	c := snapCard(1, bundle("title", samples), &pid)
	c.Card.Summary = multi
	c.Card.Keywords = bundle("keywords", samples)
	c.Card.Questions = bundle("questions", samples)
	c.Card.AtomsJSON = string(atoms)
	c.Card.AtomsText = multi
	c.Card.Type = bundle("cardtype", samples)
	c.Card.Namespace = bundle("cardns", samples)
	c.Source = store.SourceRef{
		SourceName:  bundle("srcname", samples),
		RecordID:    bundle("recid", samples),
		RecordKind:  bundle("reckind", samples),
		RecordTitle: bundle("rectitle", samples),
		Location:    bundle("location", samples),
	}
	c.EntityIDs = []int64{1}
	c.Links = []store.ExportLink{{OtherID: 2, Relation: bundle("relation", samples), Outgoing: true}}
	other := snapCard(2, "Other card", nil)

	snap := store.ExportSnapshot{
		Cards: []store.ExportCard{c, other},
		Entities: []store.Entity{{
			ID: 1,
			// The store allows only fixed entity kinds, and the kind is part of
			// the note name, so it holds no secret here (phase 7 review).
			Kind:        "tech",
			Name:        bundle("entname", samples),
			DisplayName: bundle("entdisplay", samples),
		}},
		Projects: []store.ExportProject{{
			ID:        pid,
			Slug:      bundle("projslug", samples),
			Name:      bundle("projname", samples),
			Namespace: bundle("projns", samples),
		}},
	}

	dir := t.TempDir()
	rep, err := Export(context.Background(), snap, dir)
	if err != nil {
		t.Fatalf("Export: %v", err)
	}
	// Every note must be written, so every note body is checked below.
	if rep.Failed != 0 {
		t.Fatalf("Export failed %d notes (%v), want 0", rep.Failed, rep.Failures)
	}
	if notes, _ := filepath.Glob(filepath.Join(dir, "entities", "*.md")); len(notes) != 1 {
		t.Fatalf("entity notes = %d, want 1", len(notes))
	}

	// Every entry of the export folder: folders and files, names and bodies.
	var entries []string
	markers := map[string]bool{}
	err = filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, rerr := filepath.Rel(dir, p)
		if rerr != nil || rel == "." {
			return rerr
		}
		entries = append(entries, rel)
		for _, raw := range raws {
			if strings.Contains(filepath.ToSlash(rel), raw) {
				t.Errorf("secret value left in the path %q", rel)
			}
		}
		if d.IsDir() {
			return nil
		}
		body, rerr := os.ReadFile(p)
		if rerr != nil {
			return rerr
		}
		text := string(body)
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
	if len(entries) == 0 {
		t.Fatal("export wrote nothing")
	}
	for _, s := range samples {
		if !markers[s.marker] {
			t.Errorf("no [REDACTED:%s] marker in any file", s.marker)
		}
	}
}
