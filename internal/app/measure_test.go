//go:build measure

package app_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/shod/memortex/internal/carder"
	"github.com/shod/memortex/internal/carder/anthropicapi"
	"github.com/shod/memortex/internal/carder/claudecli"
)

// @created-by T050
// @spec SC-003

// measureDir holds the redacted batches. The files stay local (git-ignored).
const measureDir = "../carder/testdata/measure"

// measureModel is the model alias sent to every provider. Both providers
// resolve "haiku" themselves. Override it with the MEASURE_MODEL variable.
const measureModel = "haiku"

// measureTimeout is the time limit of one call.
const measureTimeout = 300 * time.Second

// measureBatch is one redacted batch: the file name and the full model input
// (<meta>...</meta><content>...</content>).
type measureBatch struct {
	name  string
	input string
	mode  string
}

// measureResult is the sum of the calls of one provider.
type measureResult struct {
	calls   int
	valid   int
	cards   int
	costUSD float64
	elapsed time.Duration
}

// loadMeasureBatches reads every *.txt file of measureDir in name order. A
// missing folder or a folder without batch files gives an empty list.
func loadMeasureBatches(t *testing.T) []measureBatch {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join(measureDir, "*.txt"))
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(paths)

	batches := make([]measureBatch, 0, len(paths))
	for _, p := range paths {
		raw, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		input := strings.ReplaceAll(string(raw), "\r\n", "\n")
		mode := "dialog"
		if strings.Contains(input, "\nmode: run\n") {
			mode = "run"
		}
		batches = append(batches, measureBatch{name: filepath.Base(p), input: input, mode: mode})
	}

	return batches
}

// TestMeasureProviders sends the local redacted batches through each ready
// provider and prints cost per card, time per card and the validity rate. It
// prints numbers only, never batch or card text. It runs only with
// -tags measure, so CI never makes these paid calls (research R14, SC-003).
func TestMeasureProviders(t *testing.T) {
	batches := loadMeasureBatches(t)
	if len(batches) == 0 {
		t.Skipf("no *.txt batch files in %s; see its README.md", measureDir)
	}

	model := measureModel
	if m := os.Getenv("MEASURE_MODEL"); m != "" {
		model = m
	}
	providers := []carder.Provider{
		claudecli.New("claude", t.TempDir()),
		anthropicapi.New(),
	}
	set := carder.Settings{PriceIn: 0.10, PriceOut: 0.50}

	for _, p := range providers {
		t.Run(p.Name(), func(t *testing.T) {
			ctx := context.Background()
			if err := p.Ready(ctx); err != nil {
				if errors.Is(err, carder.ErrNotReady) {
					t.Skipf("provider %s is not ready: %v", p.Name(), err)
				}
				t.Fatalf("provider %s: %v", p.Name(), err)
			}

			var res measureResult
			for _, b := range batches {
				start := time.Now()
				resp, err := p.Call(ctx, carder.Request{
					System:  carder.SystemPrompt,
					Input:   b.input,
					Schema:  carder.CardSchema,
					Model:   model,
					Timeout: measureTimeout,
				})
				res.elapsed += time.Since(start)
				res.calls++
				if err != nil {
					t.Logf("%s: call failed: %v", b.name, err)
					continue
				}
				res.costUSD += carder.CallCost(resp, set)
				ans, verr := carder.Validate(resp.Text, b.mode, carder.DefaultProfile().Types)
				if verr != nil {
					t.Logf("%s: invalid answer: %v", b.name, verr)
					continue
				}
				res.valid++
				res.cards += len(ans.Cards)
			}
			logMeasureResult(t, p.Name(), res)
		})
	}
}

// logMeasureResult prints the numbers of one provider.
func logMeasureResult(t *testing.T, name string, r measureResult) {
	t.Helper()
	t.Logf("provider=%s batches=%d valid=%d validity=%.0f%%",
		name, r.calls, r.valid, 100*float64(r.valid)/float64(max(r.calls, 1)))
	if r.cards == 0 {
		t.Logf("provider=%s cards=0; no cost or time per card", name)
		return
	}
	perCard := r.costUSD / float64(r.cards)
	t.Logf("provider=%s cards=%d total_cost_usd=%.4f cost_per_card_usd=%.5f time_per_card=%s",
		name, r.cards, r.costUSD, perCard, (r.elapsed / time.Duration(r.cards)).Round(time.Millisecond))
	t.Logf("provider=%s 300_cards_usd=%.2f within_1_usd=%t", name, perCard*300, perCard*300 <= 1.00)
}
