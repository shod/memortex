package profile

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/internal/store/storetest"
)

// syncFixture opens a store, writes the profile text and returns a collector.
//
// @created-by T020
func syncFixture(t *testing.T, text string) (*Collector, *store.Store, store.Source) {
	t.Helper()
	ctx := context.Background()
	s, err := store.Open(ctx, filepath.Join(t.TempDir(), "memortex.db"), store.ReadWrite, storetest.WithInstance())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })

	src := store.Source{Kind: "manual", Name: "profile", Namespace: "personal", ConfigJSON: "{}", Enabled: true}
	id, err := s.UpsertSource(ctx, src)
	if err != nil {
		t.Fatalf("upsert source: %v", err)
	}
	src.ID = id

	path := filepath.Join(t.TempDir(), "profile.md")
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatalf("write profile: %v", err)
	}
	c, err := New(Options{
		Store: s,
		Path:  func(context.Context) string { return path },
		Clock: func() time.Time { return time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC) },
	})
	if err != nil {
		t.Fatalf("new collector: %v", err)
	}
	return c, s, src
}

// TestSyncFirstThreeSections checks that a first sync stores one pinned card per section.
//
// @created-by T020
// @spec FR-062, FR-064
func TestSyncFirstThreeSections(t *testing.T) {
	text := "## Who I am\nDeveloper.\n\n## Projects\n- acme-store\n\n## Style\nShort answers.\n"
	c, s, src := syncFixture(t, text)
	ctx := context.Background()

	run, err := c.Sync(ctx, src)
	if err != nil {
		t.Fatalf("Sync: %v", err)
	}
	if run.Status != "ok" || run.ItemsSeen != 1 || run.ItemsNew != 1 || run.CardsCreated != 3 {
		t.Fatalf("run = %+v, want ok, 1 seen, 1 new, 3 cards", run)
	}
	cards, err := s.ProfileCards(ctx)
	if err != nil {
		t.Fatalf("ProfileCards: %v", err)
	}
	wantTitles := []string{"Who I am", "Projects", "Style"}
	if len(cards) != len(wantTitles) {
		t.Fatalf("got %d cards, want %d", len(cards), len(wantTitles))
	}
	for i, card := range cards {
		if card.Title != wantTitles[i] || card.Seq != i || !card.Pinned || card.Type != "person" {
			t.Errorf("card %d = %q seq=%d pinned=%v type=%q", i, card.Title, card.Seq, card.Pinned, card.Type)
		}
	}
}

// TestSyncRedactsSecret checks that a secret in a section is masked before it is stored.
//
// @created-by T020
// @spec FR-064
func TestSyncRedactsSecret(t *testing.T) {
	// Built at run time from parts, never one literal.
	secret := "gh" + "p_" + secretToken(36, secAlnum)
	text := "## Access\nMy token is " + secret + " ok.\n"
	c, s, src := syncFixture(t, text)
	ctx := context.Background()

	if _, err := c.Sync(ctx, src); err != nil {
		t.Fatalf("Sync: %v", err)
	}
	cards, err := s.ProfileCards(ctx)
	if err != nil || len(cards) != 1 {
		t.Fatalf("ProfileCards = %d cards, err %v", len(cards), err)
	}
	for _, field := range []string{cards[0].Summary, cards[0].Keywords} {
		if strings.Contains(field, secret) {
			t.Fatalf("secret stored in card field")
		}
		if !strings.Contains(field, "[REDACTED:") {
			t.Errorf("field %q has no redaction marker", field)
		}
	}
}

// profilePath returns the profile file path of the collector.
//
// @created-by T027
func profilePath(c *Collector) string { return c.opts.Path(context.Background()) }

// mustSync runs Sync and fails the test on an error or a status other than ok.
//
// @created-by T027
func mustSync(t *testing.T, c *Collector, src store.Source) store.SyncRun {
	t.Helper()
	run, err := c.Sync(context.Background(), src)
	if err != nil {
		t.Fatalf("Sync: %v", err)
	}
	if run.Status != "ok" {
		t.Fatalf("run status = %q, want ok", run.Status)
	}
	return run
}

// mustCards returns the profile cards or fails the test.
//
// @created-by T027
func mustCards(t *testing.T, s *store.Store) []store.Card {
	t.Helper()
	cards, err := s.ProfileCards(context.Background())
	if err != nil {
		t.Fatalf("ProfileCards: %v", err)
	}
	return cards
}

// warningMessages returns the active warning messages of the source by kind.
//
// @created-by T027
func warningMessages(t *testing.T, s *store.Store, sourceID int64) map[string]string {
	t.Helper()
	list, err := s.ListWarnings(context.Background())
	if err != nil {
		t.Fatalf("ListWarnings: %v", err)
	}
	out := map[string]string{}
	for _, w := range list {
		if w.SourceID == sourceID {
			out[w.Kind] = w.Message
		}
	}
	return out
}

// setMtime sets the modification time of the file (a test setup step).
//
// @created-by T027
func setMtime(t *testing.T, path string, mod time.Time) {
	t.Helper()
	if err := os.Chtimes(path, mod, mod); err != nil {
		t.Fatalf("chtimes: %v", err)
	}
}

// TestSyncChangedSectionUpdatesInPlace checks that a changed section keeps its
// card id and gets the new text and the new occurred_at, and other cards stay.
//
// @created-by T027
// @spec FR-062, FR-064
func TestSyncChangedSectionUpdatesInPlace(t *testing.T) {
	c, s, src := syncFixture(t, "## Who I am\nDeveloper.\n\n## Projects\n- acme-store\n\n## Style\nShort answers.\n")
	path := profilePath(c)
	setMtime(t, path, time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC))
	mustSync(t, c, src)
	before := mustCards(t, s)
	if len(before) != 3 {
		t.Fatalf("got %d cards, want 3", len(before))
	}

	newMod := time.Date(2026, 4, 5, 6, 7, 8, 0, time.UTC)
	text := "## Who I am\nDeveloper.\n\n## Projects\n- acme-store\n- new project\n\n## Style\nShort answers.\n"
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatalf("write profile: %v", err)
	}
	setMtime(t, path, newMod)
	mustSync(t, c, src)
	after := mustCards(t, s)
	if len(after) != 3 {
		t.Fatalf("got %d cards, want 3", len(after))
	}
	if after[1].ID != before[1].ID {
		t.Errorf("changed card id = %d, want the same %d", after[1].ID, before[1].ID)
	}
	if !strings.Contains(after[1].Summary, "new project") {
		t.Errorf("changed card summary = %q, want the new text", after[1].Summary)
	}
	if !after[1].OccurredAt.Equal(newMod) {
		t.Errorf("changed card occurred_at = %v, want %v", after[1].OccurredAt, newMod)
	}
	for _, i := range []int{0, 2} {
		if after[i].ID != before[i].ID || !after[i].OccurredAt.Equal(before[i].OccurredAt) {
			t.Errorf("card %d changed: id %d->%d, occurred_at %v->%v",
				i, before[i].ID, after[i].ID, before[i].OccurredAt, after[i].OccurredAt)
		}
	}
}

// TestSyncRemovedLastSectionDeletesCard checks that fewer sections delete the tail cards.
//
// @created-by T027
// @spec FR-062
func TestSyncRemovedLastSectionDeletesCard(t *testing.T) {
	c, s, src := syncFixture(t, "## One\nA.\n\n## Two\nB.\n\n## Three\nC.\n")
	mustSync(t, c, src)
	before := mustCards(t, s)
	if err := os.WriteFile(profilePath(c), []byte("## One\nA.\n\n## Two\nB.\n"), 0o600); err != nil {
		t.Fatalf("write profile: %v", err)
	}
	mustSync(t, c, src)
	after := mustCards(t, s)
	if len(after) != 2 {
		t.Fatalf("got %d cards, want 2", len(after))
	}
	for i := range after {
		if after[i].ID != before[i].ID {
			t.Errorf("card %d id = %d, want %d", i, after[i].ID, before[i].ID)
		}
	}
}

// TestSyncUnchangedFileWritesNothing checks the hash short cut: the cursor holds
// "sha256:<hex>" of the file bytes, and a second sync with the same bytes (even
// with a new mtime) leaves the cards untouched.
//
// @created-by T027
// @spec FR-062
func TestSyncUnchangedFileWritesNothing(t *testing.T) {
	c, s, src := syncFixture(t, "## One\nA.\n\n## Two\nB.\n")
	ctx := context.Background()
	path := profilePath(c)
	mustSync(t, c, src)

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read profile: %v", err)
	}
	sum := sha256.Sum256(raw)
	wantCursor := "sha256:" + hex.EncodeToString(sum[:])
	cursor, err := s.SourceCursor(ctx, src.ID)
	if err != nil {
		t.Fatalf("SourceCursor: %v", err)
	}
	if cursor != wantCursor {
		t.Fatalf("cursor = %q, want %q", cursor, wantCursor)
	}
	before := mustCards(t, s)

	time.Sleep(20 * time.Millisecond) // so a write would change updated_at
	setMtime(t, path, time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC))
	run := mustSync(t, c, src)
	if run.ItemsNew != 0 || run.ItemsUpdated != 0 || run.CardsCreated != 0 {
		t.Errorf("run = %+v, want no new, updated or created", run)
	}
	after := mustCards(t, s)
	if len(after) != len(before) {
		t.Fatalf("got %d cards, want %d", len(after), len(before))
	}
	for i := range after {
		if after[i].ID != before[i].ID || !after[i].OccurredAt.Equal(before[i].OccurredAt) ||
			!after[i].UpdatedAt.Equal(before[i].UpdatedAt) {
			t.Errorf("card %d was written: before %+v, after %+v", i, before[i], after[i])
		}
	}
	if got, _ := s.SourceCursor(ctx, src.ID); got != wantCursor {
		t.Errorf("cursor after second sync = %q, want %q", got, wantCursor)
	}
}

// TestSyncMissingFileKeepsCardsAndWarns checks that a deleted file keeps the cards
// and raises profile_missing; a good read clears the warning.
//
// @created-by T027
// @spec FR-062
func TestSyncMissingFileKeepsCardsAndWarns(t *testing.T) {
	c, s, src := syncFixture(t, "## One\nA.\n\n## Two\nB.\n")
	path := profilePath(c)
	mustSync(t, c, src)
	before := mustCards(t, s)

	if err := os.Remove(path); err != nil {
		t.Fatalf("remove profile: %v", err)
	}
	mustSync(t, c, src)
	if got := len(mustCards(t, s)); got != len(before) {
		t.Errorf("got %d cards after delete, want %d kept", got, len(before))
	}
	warns := warningMessages(t, s, src.ID)
	if want := "profile file not found: " + path; warns["profile_missing"] != want {
		t.Errorf("profile_missing message = %q, want %q", warns["profile_missing"], want)
	}

	if err := os.WriteFile(path, []byte("## One\nA.\n"), 0o600); err != nil {
		t.Fatalf("write profile: %v", err)
	}
	mustSync(t, c, src)
	if warns := warningMessages(t, s, src.ID); len(warns) != 0 {
		t.Errorf("warnings after a good read = %v, want none", warns)
	}
}

// TestSyncInvalidFileKeepsCardsAndWarns checks the size and UTF-8 limits: the
// cards stay, profile_invalid is raised without file text, and a good read
// clears it. Big and invalid files are built at run time.
//
// @created-by T027
// @spec FR-062
func TestSyncInvalidFileKeepsCardsAndWarns(t *testing.T) {
	const marker = "PRIVATE-MARKER-TEXT"
	tests := []struct {
		name    string
		content []byte
		message func(path string) string
	}{
		{
			name:    "larger than 64 KB",
			content: []byte("## Big\n" + marker + " " + strings.Repeat("x", 64*1024) + "\n"),
			message: func(path string) string { return "profile file is too large (max 64 KB): " + path },
		},
		{
			name:    "not valid UTF-8",
			content: append([]byte("## Bad\n"+marker+" "), 0xff, 0xfe, 0xc3, 0x28, '\n'),
			message: func(path string) string { return "profile file is not valid UTF-8: " + path },
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, s, src := syncFixture(t, "## One\nA.\n\n## Two\nB.\n")
			path := profilePath(c)
			mustSync(t, c, src)
			before := mustCards(t, s)

			if err := os.WriteFile(path, tt.content, 0o600); err != nil {
				t.Fatalf("write profile: %v", err)
			}
			mustSync(t, c, src)
			after := mustCards(t, s)
			if len(after) != len(before) {
				t.Fatalf("got %d cards, want %d kept", len(after), len(before))
			}
			for i := range after {
				if after[i].ID != before[i].ID || after[i].Summary != before[i].Summary {
					t.Errorf("card %d changed on an invalid file", i)
				}
			}
			warns := warningMessages(t, s, src.ID)
			if got, want := warns["profile_invalid"], tt.message(path); got != want {
				t.Errorf("profile_invalid message = %q, want %q", got, want)
			}
			for kind, msg := range warns {
				if strings.Contains(msg, marker) {
					t.Errorf("warning %s contains file text: %q", kind, msg)
				}
			}

			if err := os.WriteFile(path, []byte("## One\nA.\n\n## Two\nB.\n"), 0o600); err != nil {
				t.Fatalf("write profile: %v", err)
			}
			mustSync(t, c, src)
			if warns := warningMessages(t, s, src.ID); len(warns) != 0 {
				t.Errorf("warnings after a good read = %v, want none", warns)
			}
		})
	}
}

// TestSyncNeverWritesProfileFile checks that the daemon leaves the file bytes
// and mtime as they were, for a normal sync and for an unchanged one.
//
// @created-by T027
// @spec FR-062
func TestSyncNeverWritesProfileFile(t *testing.T) {
	c, _, src := syncFixture(t, "## One\nA.\n\n## Two\nB.\n")
	path := profilePath(c)
	mod := time.Date(2026, 5, 6, 7, 8, 9, 0, time.UTC)
	setMtime(t, path, mod)
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read profile: %v", err)
	}
	for range 2 {
		mustSync(t, c, src)
		got, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read profile: %v", err)
		}
		if !bytes.Equal(got, want) {
			t.Fatalf("profile bytes changed by sync")
		}
		info, err := os.Stat(path)
		if err != nil {
			t.Fatalf("stat profile: %v", err)
		}
		if !info.ModTime().Equal(mod) {
			t.Fatalf("profile mtime = %v, want %v", info.ModTime(), mod)
		}
	}
}

// TestSyncEmptyHeadingDoesNotFailSync checks constitution IX (skip input the
// daemon does not understand). The contract does not cover a line "## " with no
// title text. Chosen behavior: the section is kept and gets the title "Profile"
// (the same fallback as the preamble), so no user text is lost and the sync
// still writes every other section.
//
// @created-by T027
// @spec FR-062
func TestSyncEmptyHeadingDoesNotFailSync(t *testing.T) {
	c, s, src := syncFixture(t, "## Who I am\nDeveloper.\n\n## \nText under an empty heading.\n\n## Style\nShort answers.\n")
	mustSync(t, c, src)
	cards := mustCards(t, s)
	if len(cards) != 3 {
		t.Fatalf("got %d cards, want 3", len(cards))
	}
	wantTitles := []string{"Who I am", "Profile", "Style"}
	for i, card := range cards {
		if card.Title != wantTitles[i] {
			t.Errorf("card %d title = %q, want %q", i, card.Title, wantTitles[i])
		}
	}
}
