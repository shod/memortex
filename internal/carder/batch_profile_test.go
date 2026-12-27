package carder

import (
	"bytes"
	"database/sql"
	"slices"
	"testing"
	"time"

	"github.com/shod/memortex/internal/store"
)

// @created-by T014
// @spec FR-020, FR-021

// profileCall is the profile part of one llm_calls row.
type profileCall struct {
	ProfileID      string
	ProfileVersion int
	PromptVersion  int
	Outcome        string
}

// profileCalls reads the profile columns of llm_calls in insert order.
func (r *retryFix) profileCalls() []profileCall {
	r.t.Helper()
	db, err := sql.Open("sqlite", r.dbPath+"?_pragma=busy_timeout(5000)")
	if err != nil {
		r.t.Fatalf("open llm_calls reader: %v", err)
	}
	defer func() { _ = db.Close() }()

	rows, err := db.QueryContext(r.t.Context(),
		`SELECT profile_id, profile_version, prompt_version, outcome FROM llm_calls ORDER BY id`)
	if err != nil {
		r.t.Fatalf("query llm_calls: %v", err)
	}
	defer func() { _ = rows.Close() }()

	var out []profileCall
	for rows.Next() {
		var c profileCall
		if err := rows.Scan(&c.ProfileID, &c.ProfileVersion, &c.PromptVersion, &c.Outcome); err != nil {
			r.t.Fatalf("scan llm_calls: %v", err)
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		r.t.Fatalf("read llm_calls: %v", err)
	}

	return out
}

// incidentProfile is a custom profile with a block and its own type list.
func incidentProfile() Profile {
	return Profile{ID: "ops-notes", Version: 4, Block: "PROFILE ops-notes v4\nWrite decision cards.", Types: []string{"decision", "note"}}
}

// withProfile returns a Carder over the fixture store that uses fn as its ProfileFunc.
func (r *retryFix) withProfile(fn ProfileFunc) *Carder {
	return New(r.st, r.prov, WithClock(r.clock), WithProfile(fn))
}

// incidentAnswer is a valid answer with one card of the given type.
func incidentAnswer(t *testing.T, cardType string) string {
	t.Helper()
	return withCard(t, func(c map[string]any) { c["card_type"] = cardType })
}

func TestProfileFuncCalledOncePerBatchWithContext(t *testing.T) {
	r := newRetryFix(t)
	r.set("llm.max_card_chars", "2000")
	project := r.projects("tripbot", "tripbot")
	item, err := r.st.CreateItem(t.Context(), store.Item{
		SourceID: r.src, ExternalID: "profile-ctx", Kind: "session", Title: "Profile context item",
		ProjectID: project, OccurredAt: carderBase.Add(-time.Hour),
	})
	if err != nil {
		t.Fatalf("CreateItem: %v", err)
	}
	// An oversize segment goes out in 3 parts: still one batch, so one ProfileFunc call.
	r.segment(item, 1, "dialog", oversizeText(), 30)
	for range 3 {
		r.prov.push(Response{Text: incidentAnswer(t, "decision"), Model: "test-model"})
	}

	var got []store.BatchContext
	c := r.withProfile(func(bc store.BatchContext) Profile {
		got = append(got, bc)
		return incidentProfile()
	})
	if took, err := c.RunOnce(t.Context()); err != nil || !took {
		t.Fatalf("RunOnce = %v, %v, want true, nil", took, err)
	}

	if n := r.prov.callCount(); n != 3 {
		t.Fatalf("provider calls = %d, want 3 (one per part)", n)
	}
	if len(got) != 1 {
		t.Fatalf("ProfileFunc calls = %d, want 1 per batch", len(got))
	}
	if got[0].ItemTitle != "Profile context item" || got[0].ItemKind != "session" || got[0].ProjectSlug != "tripbot" {
		t.Errorf("ProfileFunc got %+v, want the BatchContext of the item", got[0])
	}
}

func TestProfileFuncCalledForEachBatch(t *testing.T) {
	r := newRetryFix(t)
	r.set("llm.max_card_chars", "2000")
	item := r.item("two-batches", nil, carderBase.Add(-time.Hour))
	r.segment(item, 1, "dialog", "USER: "+string(bytes.Repeat([]byte("a"), 1500)), 60)
	r.segment(item, 2, "dialog", "USER: "+string(bytes.Repeat([]byte("b"), 1500)), 30)
	r.prov.push(Response{Text: incidentAnswer(t, "decision"), Model: "test-model"})
	r.prov.push(Response{Text: incidentAnswer(t, "decision"), Model: "test-model"})

	calls := 0
	c := r.withProfile(func(store.BatchContext) Profile {
		calls++
		return incidentProfile()
	})
	for range 2 {
		if took, err := c.RunOnce(t.Context()); err != nil || !took {
			t.Fatalf("RunOnce = %v, %v, want true, nil", took, err)
		}
	}
	if calls != 2 {
		t.Errorf("ProfileFunc calls = %d, want 2 (two batches)", calls)
	}
}

func TestNoProfileFuncUsesDefaultProfile(t *testing.T) {
	r := newRetryFix(t)
	item, _ := r.seed()
	r.ok(readAnswer(t, "example.json"))

	if took, err := r.carder().RunOnce(t.Context()); err != nil || !took {
		t.Fatalf("RunOnce = %v, %v, want true, nil", took, err)
	}

	req := r.prov.recorded()[0]
	def := DefaultProfile()
	if req.System != ComposeSystem(def) || req.System != SystemPrompt {
		t.Error("Request.System is not the default system prompt")
	}
	schema, err := ComposeSchema(def, "dialog")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(req.Schema, schema) || !bytes.Equal(req.Schema, CardSchema) {
		t.Error("Request.Schema is not the default schema")
	}
	cards := r.cards(item)
	if len(cards) != 1 || cards[0].ProfileID != "default" || cards[0].ProfileVersion != 1 || cards[0].PromptVersion != 1 {
		t.Errorf("cards = %+v, want one card with profile default v1 and prompt version 1", cards)
	}
	want := []profileCall{{ProfileID: "default", ProfileVersion: 1, PromptVersion: 1, Outcome: "cards"}}
	if got := r.profileCalls(); !slices.Equal(got, want) {
		t.Errorf("llm_calls = %+v, want %+v", got, want)
	}
}

func TestRequestUsesComposedSystemAndSchema(t *testing.T) {
	r := newRetryFix(t)
	item := r.item("compose", nil, carderBase.Add(-time.Hour))
	r.segment(item, 1, "dialog", exampleSegment, 30)
	r.prov.push(Response{Text: incidentAnswer(t, "decision"), Model: "test-model"})

	p := incidentProfile()
	c := r.withProfile(func(store.BatchContext) Profile { return p })
	if took, err := c.RunOnce(t.Context()); err != nil || !took {
		t.Fatalf("RunOnce = %v, %v, want true, nil", took, err)
	}

	req := r.prov.recorded()[0]
	if want := ComposeSystem(p); req.System != want {
		t.Errorf("Request.System = %q, want ComposeSystem(profile) = %q", req.System, want)
	}
	wantSchema, err := ComposeSchema(p, "dialog")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(req.Schema, wantSchema) {
		t.Error("Request.Schema differs from ComposeSchema(profile, dialog)")
	}
}

func TestCardsAndCallsRecordProfileIDAndVersion(t *testing.T) {
	r := newRetryFix(t)
	item := r.item("record", nil, carderBase.Add(-time.Hour))
	r.segment(item, 1, "dialog", exampleSegment, 30)
	r.prov.push(Response{Text: incidentAnswer(t, "decision"), Model: "test-model"})

	p := incidentProfile()
	c := r.withProfile(func(store.BatchContext) Profile { return p })
	if took, err := c.RunOnce(t.Context()); err != nil || !took {
		t.Fatalf("RunOnce = %v, %v, want true, nil", took, err)
	}

	cards := r.cards(item)
	if len(cards) != 1 {
		t.Fatalf("cards = %d, want 1", len(cards))
	}
	if cards[0].ProfileID != p.ID || cards[0].ProfileVersion != p.Version {
		t.Errorf("card profile = %s v%d, want %s v%d", cards[0].ProfileID, cards[0].ProfileVersion, p.ID, p.Version)
	}
	if cards[0].PromptVersion != 1 || PromptVersion != 1 {
		t.Errorf("card prompt version = %d (PromptVersion %d), want 1", cards[0].PromptVersion, PromptVersion)
	}
	want := []profileCall{{ProfileID: p.ID, ProfileVersion: p.Version, PromptVersion: 1, Outcome: "cards"}}
	if got := r.profileCalls(); !slices.Equal(got, want) {
		t.Errorf("llm_calls = %+v, want %+v", got, want)
	}
}

func TestInvalidCallRowsRecordProfile(t *testing.T) {
	r := newRetryFix(t)
	r.seed()
	// "task" is a default type but not in the profile list: both answers are invalid.
	r.prov.push(Response{Text: incidentAnswer(t, "task"), Model: "test-model"})
	r.prov.push(Response{Text: incidentAnswer(t, "task"), Model: "test-model"})

	p := incidentProfile()
	c := r.withProfile(func(store.BatchContext) Profile { return p })
	if took, err := c.RunOnce(t.Context()); err != nil || !took {
		t.Fatalf("RunOnce = %v, %v, want true, nil", took, err)
	}

	want := []profileCall{
		{ProfileID: p.ID, ProfileVersion: p.Version, PromptVersion: 1, Outcome: "invalid"},
		{ProfileID: p.ID, ProfileVersion: p.Version, PromptVersion: 1, Outcome: "invalid"},
	}
	if got := r.profileCalls(); !slices.Equal(got, want) {
		t.Errorf("llm_calls = %+v, want two invalid rows with the profile %+v", got, want)
	}
}

func TestValidateUsesProfileTypes(t *testing.T) {
	t.Run("type in the profile list is accepted", func(t *testing.T) {
		r := newRetryFix(t)
		item, _ := r.seed()
		// "decision" is in the profile list.
		r.prov.push(Response{Text: incidentAnswer(t, "decision"), Model: "test-model"})

		c := r.withProfile(func(store.BatchContext) Profile { return incidentProfile() })
		if took, err := c.RunOnce(t.Context()); err != nil || !took {
			t.Fatalf("RunOnce = %v, %v, want true, nil", took, err)
		}
		cards := r.cards(item)
		if len(cards) != 1 || cards[0].Type != "decision" {
			t.Errorf("cards = %+v, want one decision card", cards)
		}
	})

	t.Run("type outside the profile list is rejected", func(t *testing.T) {
		r := newRetryFix(t)
		item, seg := r.seed()
		r.prov.push(Response{Text: incidentAnswer(t, "task"), Model: "test-model"})
		r.prov.push(Response{Text: incidentAnswer(t, "task"), Model: "test-model"})

		c := r.withProfile(func(store.BatchContext) Profile { return incidentProfile() })
		if took, err := c.RunOnce(t.Context()); err != nil || !took {
			t.Fatalf("RunOnce = %v, %v, want true, nil", took, err)
		}
		if n := len(r.cards(item)); n != 0 {
			t.Errorf("cards = %d, want 0 (type task is not in the profile list)", n)
		}
		if g := r.status(seg); g.Status == "carded" {
			t.Error("segment is carded although the card type is not allowed")
		}
	})
}

// reuseCalls cards the reuse text once under the profile first, then returns the
// provider call count after a rebuild with the same text under the profile second.
func reuseCalls(t *testing.T, first, second Profile) int {
	t.Helper()
	r := newRetryFix(t)
	item := r.apply(r.reuseUpdate(1, 0, reuseText))

	r.prov.push(Response{Text: incidentAnswer(t, "decision"), Model: "test-model"})
	c1 := r.withProfile(func(store.BatchContext) Profile { return first })
	if took, err := c1.RunOnce(t.Context()); err != nil || !took {
		t.Fatalf("first RunOnce = %v, %v, want true, nil", took, err)
	}
	if g := r.segmentBySeq(item, 1); g.Status != "carded" {
		t.Fatalf("segment 1 status = %q, want carded", g.Status)
	}

	// The rebuild keeps segment 1 and adds the same text as segment 2.
	r.apply(r.reuseUpdate(2, 2, reuseText))
	r.prov.push(Response{Text: incidentAnswer(t, "decision"), Model: "test-model"})
	c2 := r.withProfile(func(store.BatchContext) Profile { return second })
	if _, err := c2.RunOnce(t.Context()); err != nil {
		t.Fatalf("second RunOnce: %v", err)
	}

	return r.prov.callCount()
}

func TestFindReuseUsesProfileIDAndVersion(t *testing.T) {
	base := incidentProfile()

	t.Run("same profile and version reuses the answer", func(t *testing.T) {
		if n := reuseCalls(t, base, base); n != 1 {
			t.Errorf("provider calls = %d, want 1 (reuse under the same profile)", n)
		}
	})

	t.Run("new profile version makes a new call", func(t *testing.T) {
		next := base
		next.Version++
		if n := reuseCalls(t, base, next); n != 2 {
			t.Errorf("provider calls = %d, want 2 (a new profile version is not reused)", n)
		}
	})

	t.Run("other profile id makes a new call", func(t *testing.T) {
		other := base
		other.ID = "other-notes"
		if n := reuseCalls(t, base, other); n != 2 {
			t.Errorf("provider calls = %d, want 2 (another profile is not reused)", n)
		}
	})
}
