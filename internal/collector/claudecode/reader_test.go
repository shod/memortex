package claudecode

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type gotLine struct {
	text       string
	isNil      bool
	start, end int64
}

func collect(t *testing.T, path string, from int64) ([]gotLine, int64, error) {
	t.Helper()
	var got []gotLine
	next, err := readLines(path, from, func(line []byte, start, end int64) error {
		got = append(got, gotLine{text: string(line), isNil: line == nil, start: start, end: end})
		return nil
	})
	return got, next, err
}

func writeTemp(t *testing.T, name string, data []byte) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestReadLinesPartialLine(t *testing.T) {
	path := filepath.Join("testdata", "partial_line.jsonl")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	lastNL := bytes.LastIndexByte(data, '\n')
	if lastNL < 0 || lastNL == len(data)-1 {
		t.Fatal("fixture must end inside a line")
	}
	got, next, err := collect(t, path, 0)
	if err != nil {
		t.Fatal(err)
	}
	if next != int64(lastNL+1) {
		t.Fatalf("next = %d, want %d", next, lastNL+1)
	}
	if len(got) != bytes.Count(data, []byte("\n")) {
		t.Fatalf("lines = %d, want %d", len(got), bytes.Count(data, []byte("\n")))
	}
	if got[0].start != 0 || got[len(got)-1].end != next {
		t.Fatalf("offsets: first start %d, last end %d", got[0].start, got[len(got)-1].end)
	}
	// Reading again from next gives nothing and keeps the offset.
	got2, next2, err := collect(t, path, next)
	if err != nil || len(got2) != 0 || next2 != next {
		t.Fatalf("second read: %d lines, next %d, err %v", len(got2), next2, err)
	}
}

func TestReadLinesFromOffset(t *testing.T) {
	path := writeTemp(t, "a.jsonl", []byte("one\ntwo\nthree\n"))
	got, next, err := collect(t, path, 4)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].text != "two" || got[0].start != 4 || got[0].end != 8 ||
		got[1].text != "three" || next != 14 {
		t.Fatalf("got %+v next %d", got, next)
	}
}

func TestReadLinesCRLF(t *testing.T) {
	path := filepath.Join("testdata", "dialog_bugfix.jsonl")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(data, []byte("\r\n")) {
		t.Fatal("fixture must use CRLF")
	}
	got, next, err := collect(t, path, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) == 0 || next != int64(len(data)) {
		t.Fatalf("lines %d, next %d, size %d", len(got), next, len(data))
	}
	for _, l := range got {
		if strings.HasSuffix(l.text, "\r") || strings.HasSuffix(l.text, "\n") {
			t.Fatal("a line keeps its line ending")
		}
		if !strings.HasPrefix(l.text, "{") {
			t.Fatal("unexpected line start")
		}
	}
}

func TestReadLinesEmptyLine(t *testing.T) {
	path := writeTemp(t, "e.jsonl", []byte("a\n\nb\n"))
	got, next, err := collect(t, path, 0)
	if err != nil || len(got) != 3 || got[1].isNil || got[1].text != "" || next != 5 {
		t.Fatalf("got %+v next %d err %v", got, next, err)
	}
}

func TestReadLinesPathWithSpacesAndCyrillic(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "my földer with spaces")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "séssion 1.jsonl")
	if err := os.WriteFile(path, []byte("héllo\nwörld\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, _, err := collect(t, path, 0)
	if err != nil || len(got) != 2 || got[0].text != "héllo" || got[1].text != "wörld" {
		t.Fatalf("got %+v err %v", got, err)
	}
}

func TestReadLinesTooLongLowLimit(t *testing.T) {
	old := maxLineBytes
	maxLineBytes = 100
	t.Cleanup(func() { maxLineBytes = old })

	big := strings.Repeat("x", 200_000) // larger than the bufio buffer
	exact := strings.Repeat("y", 100)
	over := strings.Repeat("z", 101)
	data := "first\n" + big + "\n" + exact + "\n" + over + "\r\nlast\n"
	path := writeTemp(t, "l.jsonl", []byte(data))
	got, next, err := collect(t, path, 0)
	if err != nil {
		t.Fatal(err)
	}
	if next != int64(len(data)) {
		t.Fatalf("next %d, want %d", next, len(data))
	}
	want := []struct {
		text  string
		isNil bool
	}{{"first", false}, {"", true}, {exact, false}, {"", true}, {"last", false}}
	if len(got) != len(want) {
		t.Fatalf("lines = %d, want %d", len(got), len(want))
	}
	for i, w := range want {
		if got[i].isNil != w.isNil || got[i].text != w.text {
			t.Fatalf("line %d: nil=%v len=%d", i, got[i].isNil, len(got[i].text))
		}
	}
	if got[1].start != 6 || got[1].end != 6+200_000+1 {
		t.Fatalf("offsets of the long line: %d..%d", got[1].start, got[1].end)
	}
}

func TestReadLinesTooLongIncompleteStaysUnread(t *testing.T) {
	old := maxLineBytes
	maxLineBytes = 10
	t.Cleanup(func() { maxLineBytes = old })
	path := writeTemp(t, "i.jsonl", []byte("ok\n"+strings.Repeat("q", 50)))
	got, next, err := collect(t, path, 0)
	if err != nil || len(got) != 1 || next != 3 {
		t.Fatalf("got %+v next %d err %v", got, next, err)
	}
}

func TestReadLines33MBLine(t *testing.T) {
	if testing.Short() {
		t.Skip("writes a 33 MB file")
	}
	if maxLineBytes != 32<<20 {
		t.Fatalf("maxLineBytes = %d, want 32 MB", maxLineBytes)
	}
	path := filepath.Join(t.TempDir(), "huge.jsonl")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	chunk := bytes.Repeat([]byte("a"), 1<<20)
	_, _ = f.WriteString("before\n")
	for range 33 {
		_, _ = f.Write(chunk)
	}
	_, _ = f.WriteString("\nafter\n")
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	st, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	got, next, err := collect(t, path, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || got[0].text != "before" || !got[1].isNil || got[2].text != "after" || next != st.Size() {
		t.Fatalf("lines %d, next %d, size %d", len(got), next, st.Size())
	}
}

func TestReadLinesCallbackError(t *testing.T) {
	path := writeTemp(t, "c.jsonl", []byte("a\nb\nc\n"))
	boom := errors.New("boom")
	n := 0
	next, err := readLines(path, 0, func(_ []byte, _, _ int64) error {
		n++
		if n == 2 {
			return boom
		}
		return nil
	})
	if !errors.Is(err, boom) || next != 2 {
		t.Fatalf("next %d err %v", next, err)
	}
}

func TestReadLinesMissingFile(t *testing.T) {
	_, next, err := collect(t, filepath.Join(t.TempDir(), "none.jsonl"), 7)
	if err == nil || next != 7 {
		t.Fatalf("next %d err %v", next, err)
	}
}
