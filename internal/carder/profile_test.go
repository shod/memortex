package carder

import (
	"bytes"
	"encoding/json"
	"reflect"
	"testing"
)

// schemaEnum parses a schema and returns the document and the card_type enum.
func schemaEnum(t *testing.T, raw []byte) (map[string]any, []any) {
	t.Helper()
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("schema is not valid JSON: %v", err)
	}
	defs, _ := doc["$defs"].(map[string]any)
	card, _ := defs["card"].(map[string]any)
	props, _ := card["properties"].(map[string]any)
	ct, _ := props["card_type"].(map[string]any)
	enum, _ := ct["enum"].([]any)
	return doc, enum
}

// setEnum replaces the card_type enum of a parsed schema.
func setEnum(doc map[string]any, enum []any) {
	defs := doc["$defs"].(map[string]any)
	card := defs["card"].(map[string]any)
	props := card["properties"].(map[string]any)
	props["card_type"].(map[string]any)["enum"] = enum
}

func toAny(ss []string) []any {
	out := make([]any, len(ss))
	for i, s := range ss {
		out[i] = s
	}
	return out
}

// @created-by T010
func TestDefaultProfile(t *testing.T) {
	p := DefaultProfile()
	if p.ID != "default" || p.Version != 1 || p.Block != "" {
		t.Fatalf("DefaultProfile = %+v, want id default, version 1, empty block", p)
	}
	if !reflect.DeepEqual(p.Types, cardTypes) {
		t.Fatalf("DefaultProfile types = %v, want %v", p.Types, cardTypes)
	}
}

// @created-by T010
func TestComposeSystemDefaultEqualsSystemPrompt(t *testing.T) {
	if got := ComposeSystem(DefaultProfile()); got != SystemPrompt {
		t.Fatalf("default system prompt differs from SystemPrompt (got %d bytes, want %d)", len(got), len(SystemPrompt))
	}
}

// @created-by T010
func TestComposeSystemAppendsBlock(t *testing.T) {
	p := Profile{ID: "meeting-notes", Version: 3, Block: "PROFILE meeting-notes v3\nrules", Types: []string{"decision", "task"}}
	want := SystemPrompt + "\n\n" + p.Block
	if got := ComposeSystem(p); got != want {
		t.Fatalf("system prompt = %q, want SystemPrompt + blank line + block", got)
	}
}

// @created-by T010
func TestComposeSchemaDefaultEqualsCardSchema(t *testing.T) {
	for _, mode := range []string{"dialog", "run"} {
		got, err := ComposeSchema(DefaultProfile(), mode)
		if err != nil {
			t.Fatalf("mode %s: %v", mode, err)
		}
		if !bytes.Equal(got, CardSchema) {
			t.Fatalf("mode %s: default schema differs from CardSchema byte for byte", mode)
		}
	}
}

// @created-by T010
func TestComposeSchemaReplacesEnumOnly(t *testing.T) {
	p := Profile{ID: "x", Version: 1, Block: "b", Types: []string{"task", "incident", "decision"}}
	raw, err := ComposeSchema(p, "dialog")
	if err != nil {
		t.Fatal(err)
	}
	got, enum := schemaEnum(t, raw)
	if !reflect.DeepEqual(enum, toAny(p.Types)) {
		t.Fatalf("enum = %v, want %v", enum, p.Types)
	}
	setEnum(got, nil)
	wantDoc, _ := schemaEnum(t, CardSchema)
	setEnum(wantDoc, nil)
	if !reflect.DeepEqual(got, wantDoc) {
		t.Fatal("schema differs from CardSchema outside the card_type enum")
	}
}

// @created-by T010
func TestComposeSchemaRunModeAddsRun(t *testing.T) {
	p := Profile{ID: "x", Version: 1, Types: []string{"task", "incident"}}
	raw, err := ComposeSchema(p, "run")
	if err != nil {
		t.Fatal(err)
	}
	_, enum := schemaEnum(t, raw)
	if !reflect.DeepEqual(enum, toAny([]string{"task", "incident", "run"})) {
		t.Fatalf("run mode enum = %v, want types plus run", enum)
	}

	// run already listed: no duplicate, order kept.
	p.Types = []string{"run", "task"}
	raw, err = ComposeSchema(p, "run")
	if err != nil {
		t.Fatal(err)
	}
	_, enum = schemaEnum(t, raw)
	if !reflect.DeepEqual(enum, toAny([]string{"run", "task"})) {
		t.Fatalf("run mode enum = %v, want %v", enum, p.Types)
	}

	// dialog mode never adds run.
	p.Types = []string{"task", "incident"}
	raw, err = ComposeSchema(p, "dialog")
	if err != nil {
		t.Fatal(err)
	}
	_, enum = schemaEnum(t, raw)
	if !reflect.DeepEqual(enum, toAny(p.Types)) {
		t.Fatalf("dialog mode enum = %v, want %v", enum, p.Types)
	}
}

// @created-by T010
func TestComposeSchemaEnumFollowsTypesOrder(t *testing.T) {
	p := Profile{ID: "x", Version: 1, Types: []string{"idea", "note", "decision"}}
	raw, err := ComposeSchema(p, "dialog")
	if err != nil {
		t.Fatal(err)
	}
	_, enum := schemaEnum(t, raw)
	if !reflect.DeepEqual(enum, toAny(p.Types)) {
		t.Fatalf("enum = %v, want order %v", enum, p.Types)
	}
}

// An empty Types list means the built-in card types: the same rule as
// Validate, so the schema enum and the validator allow the same list.
//
// @created-by REVIEW-FIX-032
func TestComposeSchemaEmptyTypesUsesBuiltin(t *testing.T) {
	for _, mode := range []string{"dialog", "run"} {
		for _, types := range [][]string{nil, {}} {
			// Without a block the profile is the default one: CardSchema byte for byte.
			got, err := ComposeSchema(Profile{ID: "x", Version: 1, Types: types}, mode)
			if err != nil {
				t.Fatalf("mode %s: %v", mode, err)
			}
			if !bytes.Equal(got, CardSchema) {
				t.Errorf("mode %s, types %#v, no block: schema differs from CardSchema", mode, types)
			}

			// With a block only the block changes; the enum is the built-in list.
			raw, err := ComposeSchema(Profile{ID: "x", Version: 1, Block: "b", Types: types}, mode)
			if err != nil {
				t.Fatalf("mode %s: %v", mode, err)
			}
			_, enum := schemaEnum(t, raw)
			if !reflect.DeepEqual(enum, toAny(cardTypes)) {
				t.Errorf("mode %s, types %#v: enum = %v, want the built-in list %v", mode, types, enum, cardTypes)
			}
		}
	}
}
