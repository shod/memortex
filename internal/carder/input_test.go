package carder

import (
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/shod/memortex/internal/store"
)

// @created-by T016
// @spec FR-006

// update rewrites the golden files of the package instead of comparing them.
// Run: go test ./internal/carder/ -update
var update = flag.Bool("update", false, "rewrite the golden files")

// compareGolden compares got with testdata/<rel>, or rewrites the file with -update.
func compareGolden(t *testing.T, rel, got string) {
	t.Helper()
	path := filepath.Join("testdata", rel)
	if *update {
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	want := strings.ReplaceAll(string(raw), "\r\n", "\n")
	if want == "" {
		t.Fatalf("%s is empty; fill it with: go test ./internal/carder/ -update", rel)
	}
	if got != want {
		t.Fatalf("%s differs\n--- got ---\n%s\n--- want ---\n%s", rel, got, want)
	}
}

// exampleSegment is the design example (card-prompt.md section 5) content.
const exampleSegment = `USER: the bot stopped replying in Telegram, the logs say the webhook failed
ASSISTANT: I will check the logs. [tool: Bash tail -n 50 storage/logs/bot.log]
ERROR: context deadline exceeded (Client.Timeout exceeded while awaiting headers) POST https://api.openai.com/...
ASSISTANT: The webhook handler waits for the LLM answer synchronously, and Telegram drops the request after ~10 seconds,
then retries the update. I suggest answering Telegram with 200 OK at once and moving the processing to a queue.
USER: yes, let's use a queue, we already have Redis
ASSISTANT: [tool: Edit internal/bot/webhook.go] [tool: Edit internal/queue/worker.go]
Done: the webhook answers 200 at once, the update goes to the Redis queue updates, a worker processes it.
Raised the LLM HTTP client timeout to 60s. Bot token: [REDACTED:telegram_token]
USER: great, I will deploy it and check later`

func inputSegment(seq int, kind, text string) store.Segment {
	return store.Segment{
		ID:        int64(seq),
		Seq:       seq,
		Kind:      kind,
		StartedAt: time.Date(2026, 11, 1, 14, 20, 0, 0, time.UTC),
		Text:      text,
	}
}

func inputCtx() store.BatchContext {
	return store.BatchContext{
		ItemTitle:      "unknown",
		ItemKind:       "session",
		ItemOccurredAt: time.Date(2026, 11, 1, 14, 20, 0, 0, time.UTC),
		SourceKind:     "claude_code",
		Namespace:      "personal",
		ProjectSlug:    "tripbot",
		KnownProjects:  []string{"scribe", "lumen", "tripbot", "terra", "grove", "apex"},
	}
}

func inputBatch(segs ...store.Segment) store.Batch {
	return store.Batch{ID: segs[0].ID, ItemID: 1, Mode: "dialog", Segments: segs}
}

// metaLine returns the value of "<key>: " in the <meta> block of got.
func metaLine(t *testing.T, got, key string) string {
	t.Helper()
	meta, _, ok := strings.Cut(got, "</meta>")
	if !ok || !strings.HasPrefix(meta, "<meta>\n") {
		t.Fatalf("no <meta> block in input:\n%s", got)
	}
	for _, line := range strings.Split(meta, "\n") {
		if v, found := strings.CutPrefix(line, key+": "); found {
			return v
		}
	}
	t.Fatalf("no %q line in <meta>:\n%s", key, meta)
	return ""
}

func TestBuildInputGolden(t *testing.T) {
	got := BuildInput(inputCtx(), inputBatch(inputSegment(1, "dialog", exampleSegment)), "")
	compareGolden(t, filepath.Join("input", "example.golden"), got)
}

// TestBuildInputCodexSource checks that a batch of a codex item has source codex.
//
// @created-by T036
// @spec FR-022
func TestBuildInputCodexSource(t *testing.T) {
	bc := inputCtx()
	bc.SourceKind = "codex"
	got := BuildInput(bc, inputBatch(inputSegment(1, "dialog", "USER: hi")), "")
	if v := metaLine(t, got, "source"); v != "codex" {
		t.Errorf("source = %q, want codex", v)
	}
}

func TestBuildInputHeaderOrder(t *testing.T) {
	got := BuildInput(inputCtx(), inputBatch(inputSegment(1, "dialog", "USER: hi")), "")
	keys := []string{"source", "kind", "date", "project", "known_projects", "title", "mode", "segments", "previous_card"}
	last := -1
	for _, k := range keys {
		i := strings.Index(got, "\n"+k+": ")
		if i <= last { // also fails when the line is missing (-1)
			t.Fatalf("line %q is out of order in:\n%s", k, got)
		}
		last = i
	}
	if !strings.HasPrefix(got, "<meta>\n") || !strings.Contains(got, "\n</meta>\n<content>\n") ||
		!strings.HasSuffix(got, "\n</content>") {
		t.Fatalf("wrong block layout:\n%s", got)
	}
	if v := metaLine(t, got, "source"); v != "claude_code" {
		t.Errorf("source = %q", v)
	}
	if v := metaLine(t, got, "date"); v != "2026-11-01T14:20:00Z" {
		t.Errorf("date = %q", v)
	}
	if v := metaLine(t, got, "project"); v != "tripbot" {
		t.Errorf("project = %q", v)
	}
}

func TestBuildInputUnknowns(t *testing.T) {
	bc := inputCtx()
	bc.ProjectSlug = ""
	bc.ItemTitle = ""
	got := BuildInput(bc, inputBatch(inputSegment(1, "dialog", "USER: hi")), "")
	for key, want := range map[string]string{"project": "unknown", "title": "unknown", "previous_card": "none"} {
		if v := metaLine(t, got, key); v != want {
			t.Errorf("%s = %q, want %q", key, v, want)
		}
	}
}

func TestBuildInputPreviousCard(t *testing.T) {
	bc := inputCtx()
	bc.PreviousTitle = "Webhook timeout"
	bc.PreviousText = "The handler waited for the LLM."
	got := BuildInput(bc, inputBatch(inputSegment(1, "dialog", "USER: hi")), "")
	want := "Webhook timeout — The handler waited for the LLM."
	if v := metaLine(t, got, "previous_card"); v != want {
		t.Errorf("previous_card = %q, want %q", v, want)
	}
}

func TestBuildInputMode(t *testing.T) {
	dialog := BuildInput(inputCtx(), inputBatch(inputSegment(1, "dialog", "USER: hi")), "")
	if v := metaLine(t, dialog, "mode"); v != "dialog" {
		t.Errorf("mode = %q, want dialog", v)
	}
	run := BuildInput(inputCtx(), inputBatch(inputSegment(1, "run", "RUN: digest")), "")
	if v := metaLine(t, run, "mode"); v != "run" {
		t.Errorf("mode = %q, want run", v)
	}
}

func TestBuildInputSegments(t *testing.T) {
	one := BuildInput(inputCtx(), inputBatch(inputSegment(1, "dialog", "a")), "")
	if v := metaLine(t, one, "segments"); v != "1" {
		t.Errorf("segments = %q, want 1", v)
	}
	three := BuildInput(inputCtx(),
		inputBatch(inputSegment(1, "dialog", "a"), inputSegment(2, "dialog", "b"), inputSegment(3, "dialog", "c")), "")
	if v := metaLine(t, three, "segments"); v != "3" {
		t.Errorf("segments = %q, want 3", v)
	}
	part := BuildInput(inputCtx(), inputBatch(inputSegment(1, "dialog", "a")), "part 2 of 3")
	if v := metaLine(t, part, "segments"); v != "part 2 of 3" {
		t.Errorf("segments = %q, want %q", v, "part 2 of 3")
	}
}

func TestBuildInputKnownProjects(t *testing.T) {
	bc := inputCtx()
	bc.KnownProjects = []string{"tripbot", "scribe", "apex", "terra-bot", "lumen"}
	got := BuildInput(bc, inputBatch(inputSegment(1, "dialog", "a")), "")
	want := "apex, lumen, scribe, terra-bot, tripbot"
	if v := metaLine(t, got, "known_projects"); v != want {
		t.Errorf("known_projects = %q, want %q", v, want)
	}
	bc.KnownProjects = []string{"tripbot", "apex"}
	orig := append([]string(nil), bc.KnownProjects...)
	BuildInput(bc, inputBatch(inputSegment(1, "dialog", "a")), "")
	for i := range orig {
		if bc.KnownProjects[i] != orig[i] {
			t.Fatalf("BuildInput sorted the caller slice: %v", bc.KnownProjects)
		}
	}
}

func TestBuildInputJoinsSegments(t *testing.T) {
	got := BuildInput(inputCtx(),
		inputBatch(inputSegment(1, "dialog", "first text"), inputSegment(2, "dialog", "second text")), "")
	want := "<content>\nfirst text\n\nsecond text\n</content>"
	if !strings.HasSuffix(got, want) {
		t.Errorf("content block wrong, input:\n%s", got)
	}
}
