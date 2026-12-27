package redact_test

import (
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/shod/memortex/pkg/redact"
)

// maxCleanCorpusChangeRate is the largest share of clean lines that may change (SC-002).
const maxCleanCorpusChangeRate = 0.01

// TestCleanCorpus checks that ordinary developer text is almost never masked (SC-002).
// It never logs line text, because a changed line could hold a real secret.
func TestCleanCorpus(t *testing.T) {
	data, err := os.ReadFile("testdata/clean_corpus.txt")
	if err != nil {
		t.Fatalf("read corpus: %v", err)
	}

	text := strings.ReplaceAll(string(data), "\r\n", "\n")
	text = strings.TrimSuffix(text, "\n")
	lines := strings.Split(text, "\n")
	if text == "" {
		t.Fatal("corpus is empty")
	}

	r := redact.Default()
	changed := 0
	for i, line := range lines {
		res := r.Redact(line)
		if res.Text == line {
			continue
		}
		changed++
		types := make([]string, 0, len(res.ByType))
		for name := range res.ByType {
			types = append(types, name)
		}
		slices.Sort(types)
		t.Logf("line %d changed, types: %s", i+1, strings.Join(types, ","))
	}

	rate := float64(changed) / float64(len(lines))
	t.Logf("changed %d of %d lines, rate %.4f", changed, len(lines), rate)
	if rate > maxCleanCorpusChangeRate {
		t.Errorf("change rate %.4f exceeds %.2f (SC-002)", rate, maxCleanCorpusChangeRate)
	}
}
