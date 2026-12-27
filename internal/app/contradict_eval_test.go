//go:build llmeval

package app

// Quality evaluation of the contradiction check (research R13, SC-001). It calls the real
// model, so it costs money and is not part of `mise run check`. Run it by hand:
//
//	mise exec -- go test -tags llmeval -run TestContradictEvalPairs -count=1 -v ./internal/app/
//
// The test lives in internal/app because it builds the real claude-cli provider, and the
// contradict package may not import provider packages (.go-arch-lint.yml).
//
// It sends each pair of internal/contradict/testdata/eval_pairs.json through the same prompt
// (SystemPrompt, BuildInput, VerdictSchema) and the same answer check (ParseAnswer, one repeat
// after an invalid answer) as the detector.
//
// Environment variables (all optional):
//
//	EVAL_CLAUDE_COMMAND  the claude command (default: "claude" from PATH)
//	EVAL_MODEL           the model name (default: the carder default, "haiku")
//	EVAL_TIMEOUT         the timeout of one call as a Go duration (default: "120s")
//
// A pair counts as linked when the verdict is supersedes or conflicts. The test fails when
// fewer than 8 of the 10 contradictions are linked or more than 1 of the 10 other pairs is
// linked.

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/shod/memortex/internal/carder"
	"github.com/shod/memortex/internal/carder/claudecli"
	"github.com/shod/memortex/internal/contradict"
)

const (
	evalMinRecall     = 8 // of 10 contradictions
	evalMaxFalseLinks = 1 // of 10 other pairs
	evalDefaultModel  = "haiku"
	evalDefaultWait   = 120 * time.Second
	evalAnswerTries   = 2 // the first answer and one repeat, like the detector
)

// evalCard is one card of eval_pairs.json.
//
// @created-by T019
type evalCard struct {
	ID      int64    `json:"id"`
	UID     string   `json:"uid"`
	Date    string   `json:"date"`
	Type    string   `json:"type"`
	Title   string   `json:"title"`
	Summary string   `json:"summary"`
	Atoms   []string `json:"atoms"`
}

// text converts the fixture card to the prompt input card.
//
// @created-by T019
func (c evalCard) text(t *testing.T) contradict.CardText {
	t.Helper()
	day, err := time.Parse("2006-01-02", c.Date)
	if err != nil {
		t.Fatalf("fixture date %q: %v", c.Date, err)
	}
	return contradict.CardText{ID: c.ID, Date: day, Type: c.Type, Title: c.Title, Summary: c.Summary, Atoms: c.Atoms}
}

// evalPair is one pair of eval_pairs.json with the expected verdict.
//
// @created-by T019
type evalPair struct {
	Older    evalCard `json:"older"`
	Newer    evalCard `json:"newer"`
	Expected string   `json:"expected"`
}

// evalProvider builds the claude-cli provider like newProvider does.
//
// @created-by T019
func evalProvider(t *testing.T) carder.Provider {
	t.Helper()
	command := os.Getenv("EVAL_CLAUDE_COMMAND")
	if command == "" {
		command = "claude"
	}
	if path, err := exec.LookPath(command); err == nil {
		command = path
	}
	p := claudecli.New(command, t.TempDir())
	if err := p.Ready(t.Context()); err != nil {
		t.Fatalf("provider is not ready: %v", err)
	}
	return p
}

// evalJudge asks the provider about one pair and returns the checked answer. It repeats the
// call once with the validation error after an invalid answer, like the detector.
//
// @created-by T019
func evalJudge(t *testing.T, p carder.Provider, model string, timeout time.Duration, pair evalPair) contradict.Answer {
	t.Helper()
	older, newer := pair.Older.text(t), pair.Newer.text(t)
	input := contradict.BuildInput(older, newer)
	for attempt := 1; ; attempt++ {
		resp, err := p.Call(t.Context(), carder.Request{
			System:  contradict.SystemPrompt,
			Input:   input,
			Schema:  contradict.VerdictSchema,
			Model:   model,
			Timeout: timeout,
		})
		if err != nil {
			t.Fatalf("pair %s / %s: provider call: %v", pair.Older.UID, pair.Newer.UID, err)
		}
		ans, verr := contradict.ParseAnswer(resp.Text)
		if verr == nil {
			return ans
		}
		if attempt >= evalAnswerTries {
			t.Logf("pair %s / %s: invalid answer twice (%v); counted as none", pair.Older.UID, pair.Newer.UID, verr)
			return contradict.Answer{Verdict: contradict.VerdictNone}
		}
		input = contradict.BuildRepeatInput(older, newer, verr.Error())
	}
}

// TestContradictEvalPairs measures recall and false links on the evaluation pairs (SC-001).
//
// @created-by T019
// @spec SC-001
func TestContradictEvalPairs(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "contradict", "testdata", "eval_pairs.json"))
	if err != nil {
		t.Fatalf("read eval pairs: %v", err)
	}
	var pairs []evalPair
	if err := json.Unmarshal(raw, &pairs); err != nil {
		t.Fatalf("parse eval pairs: %v", err)
	}

	model := os.Getenv("EVAL_MODEL")
	if model == "" {
		model = evalDefaultModel
	}
	timeout := evalDefaultWait
	if v := os.Getenv("EVAL_TIMEOUT"); v != "" {
		d, perr := time.ParseDuration(v)
		if perr != nil || d <= 0 {
			t.Fatalf("EVAL_TIMEOUT %q is not a positive duration", v)
		}
		timeout = d
	}
	p := evalProvider(t)

	var contradictions, found, others, falseLinks, exact int
	for _, pair := range pairs {
		ans := evalJudge(t, p, model, timeout, pair)
		linked := ans.Verdict != contradict.VerdictNone
		expectLink := pair.Expected != contradict.VerdictNone
		if ans.Verdict == pair.Expected {
			exact++
		}
		switch {
		case expectLink:
			contradictions++
			if linked {
				found++
			}
		default:
			others++
			if linked {
				falseLinks++
			}
		}
		t.Logf("%s / %s: expected %-10s got %-10s", pair.Older.UID, pair.Newer.UID, pair.Expected, ans.Verdict)
	}

	t.Logf("contradictions found: %d of %d (recall)", found, contradictions)
	t.Logf("other pairs linked:   %d of %d (false positives)", falseLinks, others)
	t.Logf("exact verdict match:  %d of %d", exact, len(pairs))

	if contradictions != 10 || others != 10 {
		t.Fatalf("fixture has %d contradictions and %d other pairs, want 10 and 10", contradictions, others)
	}
	if found < evalMinRecall {
		t.Errorf("recall %d of %d, want at least %d", found, contradictions, evalMinRecall)
	}
	if falseLinks > evalMaxFalseLinks {
		t.Errorf("false positives %d of %d, want at most %d", falseLinks, others, evalMaxFalseLinks)
	}
}
