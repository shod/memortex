package redact_test

import (
	"maps"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/shod/memortex/pkg/redact"
)

// rx builds a test-only rule whose secret is the whole match of pattern.
func rx(name, pattern string) redact.Rule {
	return redact.RegexpRule(name, regexp.MustCompile(pattern), 0)
}

// spans builds a rule that always returns the given spans.
func spans(name string, s ...[2]int) redact.Rule {
	return redact.Rule{
		Name: name,
		Find: func(string) [][2]int { return s },
	}
}

// mustNew builds a Redactor or fails the test.
func mustNew(t *testing.T, rules ...redact.Rule) *redact.Redactor {
	t.Helper()
	r, err := redact.New(rules...)
	if err != nil {
		t.Fatalf("New: unexpected error: %v", err)
	}
	return r
}

// checkResult compares a result with the expected text and counts.
func checkResult(t *testing.T, got redact.Result, text string, byType map[string]int) {
	t.Helper()
	if got.Text != text {
		t.Errorf("Text = %q, want %q", got.Text, text)
	}
	total := 0
	for _, n := range byType {
		total += n
	}
	if got.Total != total {
		t.Errorf("Total = %d, want %d", got.Total, total)
	}
	if len(byType) == 0 {
		if got.ByType != nil {
			t.Errorf("ByType = %v, want nil", got.ByType)
		}
		return
	}
	if !maps.Equal(got.ByType, byType) {
		t.Errorf("ByType = %v, want %v", got.ByType, byType)
	}
}

// TestNewValidation covers contract C7.
func TestNewValidation(t *testing.T) {
	find := func(string) [][2]int { return nil }

	bad := map[string][]redact.Rule{
		"empty name":         {{Name: "", Find: find}},
		"upper-case name":    {{Name: "Alpha", Find: find}},
		"dash in name":       {{Name: "al-pha", Find: find}},
		"space in name":      {{Name: "al pha", Find: find}},
		"duplicate name":     {{Name: "alpha", Find: find}, {Name: "alpha", Find: find}},
		"upper-case marker":  {{Name: "alpha", Marker: "Shown", Find: find}},
		"bracket in marker":  {{Name: "alpha", Marker: "a]b", Find: find}},
		"nil find":           {{Name: "alpha"}},
		"nil find after ok":  {{Name: "alpha", Find: find}, {Name: "beta"}},
		"marker with colon":  {{Name: "alpha", Marker: "a:b", Find: find}},
		"marker with spaces": {{Name: "alpha", Marker: "a b", Find: find}},
	}
	for name, rules := range bad {
		t.Run("bad/"+name, func(t *testing.T) {
			r, err := redact.New(rules...)
			if err == nil {
				t.Fatalf("New returned no error, redactor = %v", r)
			}
		})
	}

	good := map[string][]redact.Rule{
		"no rules":          {},
		"digits and under":  {{Name: "a_1", Find: find}},
		"explicit marker":   {{Name: "alpha", Marker: "shown_1", Find: find}},
		"two distinct ones": {{Name: "alpha", Find: find}, {Name: "beta", Find: find}},
	}
	for name, rules := range good {
		t.Run("good/"+name, func(t *testing.T) {
			if _, err := redact.New(rules...); err != nil {
				t.Fatalf("New: unexpected error: %v", err)
			}
		})
	}
}

// TestTypes checks that Types returns the names in priority order.
func TestTypes(t *testing.T) {
	r := mustNew(t, rx("beta", `B+`), rx("alpha", `A+`), rx("gamma", `G+`))
	got := r.Types()
	want := []string{"beta", "alpha", "gamma"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("Types = %v, want %v", got, want)
	}
}

// TestMarkerAndCounts covers contract C1.
func TestMarkerAndCounts(t *testing.T) {
	alpha := rx("alpha", `AAA[0-9]+`)
	beta := rx("beta", `BBB[0-9]+`)
	beta.Marker = "shown"
	r := mustNew(t, alpha, beta)

	got := r.Redact("x AAA123 y BBB45 z AAA9")
	checkResult(t, got,
		"x "+marker("alpha")+" y "+marker("shown")+" z "+marker("alpha"),
		map[string]int{"alpha": 2, "beta": 1})
}

// TestRegexpRuleGroup checks that only the capture group is replaced.
func TestRegexpRuleGroup(t *testing.T) {
	rule := redact.RegexpRule("grp", regexp.MustCompile(`key=([A-Z]+);`), 1)
	r := mustNew(t, rule)

	got := r.Redact("key=ABC; and key=DEF;")
	checkResult(t, got,
		"key="+marker("grp")+"; and key="+marker("grp")+";",
		map[string]int{"grp": 2})
}

// TestOverlap covers contract C3.
func TestOverlap(t *testing.T) {
	const in = "0123456789"

	t.Run("earlier rule wins", func(t *testing.T) {
		r := mustNew(t, rx("first", `AB123`), rx("second", `123CD`))
		got := r.Redact("xAB123CDy")
		checkResult(t, got, "x"+marker("first")+"CDy", map[string]int{"first": 1})
	})

	t.Run("rule order is the priority", func(t *testing.T) {
		r := mustNew(t, rx("second", `123CD`), rx("first", `AB123`))
		got := r.Redact("xAB123CDy")
		checkResult(t, got, "xAB"+marker("second")+"y", map[string]int{"second": 1})
	})

	t.Run("earlier rule wins over earlier start", func(t *testing.T) {
		r := mustNew(t, spans("a", [2]int{4, 8}), spans("b", [2]int{0, 5}))
		got := r.Redact(in)
		checkResult(t, got, "0123"+marker("a")+"89", map[string]int{"a": 1})
	})

	t.Run("same rule: earlier start wins", func(t *testing.T) {
		// The later span is listed first on purpose.
		r := mustNew(t, spans("r", [2]int{3, 7}, [2]int{0, 5}))
		got := r.Redact(in)
		checkResult(t, got, marker("r")+"56789", map[string]int{"r": 1})
	})

	t.Run("same rule: longer span wins", func(t *testing.T) {
		r := mustNew(t, spans("r", [2]int{2, 4}, [2]int{2, 6}))
		got := r.Redact(in)
		checkResult(t, got, "01"+marker("r")+"6789", map[string]int{"r": 1})
	})

	t.Run("adjacent spans both count", func(t *testing.T) {
		r := mustNew(t, spans("r", [2]int{0, 3}, [2]int{3, 6}))
		got := r.Redact(in)
		checkResult(t, got, marker("r")+marker("r")+"6789", map[string]int{"r": 2})
	})

	t.Run("total equals sum of ByType", func(t *testing.T) {
		r := mustNew(t, rx("one", `1+`), rx("two", `2+`), rx("tri", `[1-3]+`))
		got := r.Redact("11 22 123 33")
		sum := 0
		for _, n := range got.ByType {
			sum += n
		}
		if got.Total != sum {
			t.Errorf("Total = %d, sum(ByType) = %d", got.Total, sum)
		}
		// C3: inside "123" the earlier rules "one" and "two" take "1" and "2",
		// so the longer "tri" span is rejected and its "3" stays.
		want := map[string]int{"one": 2, "two": 2, "tri": 1}
		checkResult(t, got,
			marker("one")+" "+marker("two")+" "+marker("one")+marker("two")+"3 "+marker("tri"), want)
	})
}

// TestInvalidSpans covers contract C8.
func TestInvalidSpans(t *testing.T) {
	r := mustNew(t, spans("r",
		[2]int{-1, 3},
		[2]int{5, 2},
		[2]int{4, 4},
		[2]int{0, 100},
		[2]int{9, 11},
		[2]int{1, 3},
	))

	got := r.Redact("0123456789")
	checkResult(t, got, "0"+marker("r")+"3456789", map[string]int{"r": 1})
}

// TestExistingMarkers covers contract C4 and FR-009.
func TestExistingMarkers(t *testing.T) {
	t.Run("kept and not counted", func(t *testing.T) {
		r := mustNew(t, rx("tok", `TOK[0-9]+`))
		in := "a " + marker("old_type") + " b TOK1 c " + marker("x")
		got := r.Redact(in)
		checkResult(t, got,
			"a "+marker("old_type")+" b "+marker("tok")+" c "+marker("x"),
			map[string]int{"tok": 1})
	})

	t.Run("rule inside a marker does not fire", func(t *testing.T) {
		r := mustNew(t, rx("word", `REDACTED`))
		in := marker("x") + " REDACTED"
		got := r.Redact(in)
		checkResult(t, got, marker("x")+" "+marker("word"), map[string]int{"word": 1})
	})

	t.Run("only markers", func(t *testing.T) {
		r := mustNew(t, rx("tok", `TOK[0-9]+`))
		in := marker("a") + marker("b")
		checkResult(t, r.Redact(in), in, nil)
	})

	t.Run("idempotent", func(t *testing.T) {
		r := mustNew(t, rx("tok", `TOK[0-9]+`), rx("num", `[0-9]{4}`))
		first := r.Redact("TOK1 and 1234 and plain " + marker("old"))
		second := r.Redact(first.Text)
		if second.Text != first.Text {
			t.Errorf("second Text = %q, want %q", second.Text, first.Text)
		}
		if second.Total != 0 {
			t.Errorf("second Total = %d, want 0", second.Total)
		}
		if second.ByType != nil {
			t.Errorf("second ByType = %v, want nil", second.ByType)
		}
	})
}

// TestBytesOutsideSpansUnchanged covers contract C2 and FR-010.
func TestBytesOutsideSpansUnchanged(t *testing.T) {
	r := mustNew(t, rx("sec", `SEC[0-9]+`))

	const (
		head = "line1\r\nHéllo \U0001F600 \xff\xfe "
		tail = " \xc3\x28 \xe2\x82 end\r\n"
	)
	got := r.Redact(head + "SEC12" + tail)
	checkResult(t, got, head+marker("sec")+tail, map[string]int{"sec": 1})

	// Text with no secret must come back byte for byte.
	plain := head + tail
	checkResult(t, r.Redact(plain), plain, nil)
}

// TestEmptyAndNoMatch covers contract C9.
func TestEmptyAndNoMatch(t *testing.T) {
	r := mustNew(t, rx("sec", `SEC[0-9]+`))

	got := r.Redact("")
	if got.Text != "" || got.Total != 0 || got.ByType != nil {
		t.Errorf("empty input: got %+v, want zero Result", got)
	}

	const in = "nothing to see here"
	got = r.Redact(in)
	checkResult(t, got, in, nil)

	empty := mustNew(t)
	checkResult(t, empty.Redact("SEC1"), "SEC1", nil)
}

// TestDeterministic covers contract C5: the same input gives the same result.
func TestDeterministic(t *testing.T) {
	r := mustNew(t, rx("one", `ONE[0-9]+`), rx("two", `TWO[0-9]+`), rx("any", `[A-Z]{3}[0-9]+`))
	const in = "ONE1 TWO2 THE3 ONE4 \xff TWO5"

	first := r.Redact(in)
	if first.Total == 0 {
		t.Fatalf("first run found nothing: %+v", first)
	}
	for i := range 100 {
		got := r.Redact(in)
		if got.Text != first.Text || got.Total != first.Total || !maps.Equal(got.ByType, first.ByType) {
			t.Fatalf("run %d: got %+v, want %+v", i, got, first)
		}
	}
}

// TestConcurrent covers contract C5 and FR-012: one Redactor, many goroutines.
func TestConcurrent(t *testing.T) {
	r := mustNew(t, rx("one", `ONE[0-9]+`), rx("two", `TWO[0-9]+`))
	const (
		in         = "a ONE1 b TWO2 c ONE3"
		goroutines = 16
	)
	want := r.Redact(in)
	if want.Total != 3 {
		t.Fatalf("Total = %d, want 3", want.Total)
	}

	results := make([]redact.Result, goroutines)
	var wg sync.WaitGroup
	for i := range goroutines {
		wg.Add(1)
		go func() {
			defer wg.Done()
			results[i] = r.Redact(in)
		}()
	}
	wg.Wait()

	for i, got := range results {
		if got.Text != want.Text || got.Total != want.Total || !maps.Equal(got.ByType, want.ByType) {
			t.Errorf("goroutine %d: got %+v, want %+v", i, got, want)
		}
	}
}
