package codexcli

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/shod/memortex/internal/carder"
)

// decodeJSON parses text for a comparison by value. It sorts each "required"
// list, because the order of that list has no meaning.
func decodeJSON(t *testing.T, text string) any {
	t.Helper()
	var v any
	if err := json.Unmarshal([]byte(text), &v); err != nil {
		t.Fatalf("not JSON: %v: %q", err, text)
	}
	sortRequired(v)
	return v
}

func sortRequired(v any) {
	switch node := v.(type) {
	case map[string]any:
		if req, ok := node["required"].([]any); ok {
			slices.SortFunc(req, func(a, b any) int {
				x, _ := a.(string)
				y, _ := b.(string)
				if x < y {
					return -1
				}
				if x > y {
					return 1
				}
				return 0
			})
		}
		for _, child := range node {
			sortRequired(child)
		}
	case []any:
		for _, child := range node {
			sortRequired(child)
		}
	}
}

func assertJSON(t *testing.T, got, want string) {
	t.Helper()
	if !reflect.DeepEqual(decodeJSON(t, got), decodeJSON(t, want)) {
		t.Errorf("JSON differs\n got: %s\nwant: %s", got, want)
	}
}

func assertKeys(t *testing.T, got, want optionalKeys) {
	t.Helper()
	if !maps.Equal(got, want) {
		t.Errorf("optional keys = %v, want %v", got, want)
	}
}

func TestStrictSchema(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		in   string
		want string
		keys optionalKeys
	}{
		{
			name: "removes $schema and $id",
			in: `{"$schema":"https://json-schema.org/draft/2020-12/schema","$id":"x/v1",
				"type":"object","required":["a"],"properties":{"a":{"type":"string"}}}`,
			want: `{"type":"object","required":["a"],"properties":{"a":{"type":"string"}}}`,
		},
		{
			name: "optional plain type becomes required and nullable",
			in: `{"type":"object","required":["a"],"properties":{
				"a":{"type":"string"},"b":{"type":"string","maxLength":5}}}`,
			want: `{"type":"object","required":["a","b"],"properties":{
				"a":{"type":"string"},"b":{"type":["string","null"],"maxLength":5}}}`,
			keys: optionalKeys{"b": true},
		},
		{
			name: "object without a required list",
			in:   `{"type":"object","properties":{"a":{"type":"integer"}}}`,
			want: `{"type":"object","required":["a"],"properties":{"a":{"type":["integer","null"]}}}`,
			keys: optionalKeys{"a": true},
		},
		{
			name: "type list without null gets null",
			in:   `{"type":"object","required":[],"properties":{"a":{"type":["string","integer"]}}}`,
			want: `{"type":"object","required":["a"],"properties":{"a":{"type":["string","integer","null"]}}}`,
			keys: optionalKeys{"a": true},
		},
		{
			name: "type list with null does not change",
			in:   `{"type":"object","required":[],"properties":{"a":{"type":["string","null"]}}}`,
			want: `{"type":"object","required":["a"],"properties":{"a":{"type":["string","null"]}}}`,
			keys: optionalKeys{"a": true},
		},
		{
			name: "enum with a type gets null in the type and in the enum",
			in:   `{"type":"object","required":[],"properties":{"a":{"type":"string","enum":["x","y"]}}}`,
			want: `{"type":"object","required":["a"],"properties":{
				"a":{"type":["string","null"],"enum":["x","y",null]}}}`,
			keys: optionalKeys{"a": true},
		},
		{
			name: "enum without a type is wrapped in anyOf",
			in:   `{"type":"object","required":[],"properties":{"a":{"enum":["x","y"]}}}`,
			want: `{"type":"object","required":["a"],"properties":{
				"a":{"anyOf":[{"enum":["x","y"]},{"type":"null"}]}}}`,
			keys: optionalKeys{"a": true},
		},
		{
			name: "$ref is wrapped in anyOf and its optional keys follow the answer path",
			in: `{"type":"object","required":[],"properties":{"a":{"$ref":"#/$defs/d"}},
				"$defs":{"d":{"type":"object","required":[],"properties":{"b":{"type":"string"}}}}}`,
			want: `{"type":"object","required":["a"],"properties":{
				"a":{"anyOf":[{"$ref":"#/$defs/d"},{"type":"null"}]}},
				"$defs":{"d":{"type":"object","required":["b"],"properties":{"b":{"type":["string","null"]}}}}}`,
			keys: optionalKeys{"a": true, "a.b": true},
		},
		{
			name: "required property does not change",
			in: `{"type":"object","required":["a","b"],"properties":{
				"a":{"$ref":"#/$defs/d"},"b":{"type":"string","enum":["x"]}},
				"$defs":{"d":{"type":"string"}}}`,
			want: `{"type":"object","required":["a","b"],"properties":{
				"a":{"$ref":"#/$defs/d"},"b":{"type":"string","enum":["x"]}},
				"$defs":{"d":{"type":"string"}}}`,
		},
		{
			name: "nested objects under properties and items",
			in: `{"type":"object","required":["o","list"],"properties":{
				"o":{"type":"object","required":[],"properties":{"x":{"type":"string"}}},
				"list":{"type":"array","items":{"type":"object","required":["k"],
					"properties":{"k":{"type":"string"},"x":{"type":"boolean"}}}}}}`,
			want: `{"type":"object","required":["o","list"],"properties":{
				"o":{"type":"object","required":["x"],"properties":{"x":{"type":["string","null"]}}},
				"list":{"type":"array","items":{"type":"object","required":["k","x"],
					"properties":{"k":{"type":"string"},"x":{"type":["boolean","null"]}}}}}}`,
			keys: optionalKeys{"o.x": true, "list[].x": true},
		},
		{
			name: "optional object property is nullable and strict inside",
			in: `{"type":"object","required":[],"properties":{
				"o":{"type":"object","required":[],"properties":{"x":{"type":"string"}}}}}`,
			want: `{"type":"object","required":["o"],"properties":{
				"o":{"type":["object","null"],"required":["x"],"properties":{"x":{"type":["string","null"]}}}}}`,
			keys: optionalKeys{"o": true, "o.x": true},
		},
		{
			name: "same key is required in one object and optional in another",
			in: `{"type":"object","required":["note","a"],"properties":{"note":{"type":"string"},
				"a":{"type":"object","required":[],"properties":{"note":{"type":"string"}}}}}`,
			want: `{"type":"object","required":["note","a"],"properties":{"note":{"type":"string"},
				"a":{"type":"object","required":["note"],"properties":{"note":{"type":["string","null"]}}}}}`,
			keys: optionalKeys{"a.note": true},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, keys, err := strictSchema([]byte(tt.in))
			if err != nil {
				t.Fatalf("strictSchema: %v", err)
			}
			assertJSON(t, string(got), tt.want)
			assertKeys(t, keys, tt.keys)
		})
	}
}

func TestStrictSchemaCardSchema(t *testing.T) {
	t.Parallel()
	got, keys, err := strictSchema(carder.CardSchema)
	if err != nil {
		t.Fatalf("strictSchema: %v", err)
	}
	assertKeys(t, keys, optionalKeys{"skip_reason": true, "cards[].project_hint": true})

	// The card schema already allows null for both properties. So the only
	// changes are the two required lists and the two removed keys.
	want, ok := decodeJSON(t, string(carder.CardSchema)).(map[string]any)
	if !ok {
		t.Fatal("the card schema is not an object")
	}
	delete(want, "$schema")
	delete(want, "$id")
	addRequired(t, want, "skip_reason")
	defs, _ := want["$defs"].(map[string]any)
	card, ok := defs["card"].(map[string]any)
	if !ok {
		t.Fatal("the card schema has no $defs.card")
	}
	addRequired(t, card, "project_hint")

	wantText, err := json.Marshal(want)
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	assertJSON(t, string(got), string(wantText))
}

func addRequired(t *testing.T, object map[string]any, name string) {
	t.Helper()
	req, ok := object["required"].([]any)
	if !ok || slices.Contains(req, any(name)) {
		t.Fatalf("required = %v, want a list without %q", object["required"], name)
	}
	object["required"] = append(req, name)
}

func TestStrictSchemaNotAnObject(t *testing.T) {
	t.Parallel()
	for _, in := range []string{`[1,2]`, `"text"`, `true`, `null`, `not json`} {
		t.Run(in, func(t *testing.T) {
			t.Parallel()
			got, keys, err := strictSchema([]byte(in))
			if err != nil {
				t.Fatalf("strictSchema: %v", err)
			}
			if string(got) != in {
				t.Errorf("schema = %q, want %q", got, in)
			}
			assertKeys(t, keys, nil)
		})
	}
}

func TestDropNulls(t *testing.T) {
	t.Parallel()
	cardKeys := optionalKeys{"skip_reason": true, "cards[].project_hint": true}
	tests := []struct {
		name   string
		answer string
		keys   optionalKeys
		want   string
	}{
		{
			name: "removes the optional nulls of a card answer",
			answer: `{"skip":false,"skip_reason":null,"cards":[
				{"title":"one","project_hint":null},{"title":"two","project_hint":"memortex"}]}`,
			keys: cardKeys,
			want: `{"skip":false,"cards":[{"title":"one"},{"title":"two","project_hint":"memortex"}]}`,
		},
		{
			name:   "keeps an optional value that is not null",
			answer: `{"skip":true,"skip_reason":"greeting","cards":[]}`,
			keys:   cardKeys,
			want:   `{"skip":true,"skip_reason":"greeting","cards":[]}`,
		},
		{
			name:   "keeps the null of a required key",
			answer: `{"skip":null,"skip_reason":null,"cards":[{"title":null,"project_hint":null}]}`,
			keys:   cardKeys,
			want:   `{"skip":null,"cards":[{"title":null}]}`,
		},
		{
			name:   "removes a null only at the optional place",
			answer: `{"note":null,"a":{"note":null}}`,
			keys:   optionalKeys{"a.note": true},
			want:   `{"note":null,"a":{}}`,
		},
		{
			name:   "keeps each null without optional keys",
			answer: `{"skip_reason":null}`,
			want:   `{"skip_reason":null}`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assertJSON(t, dropNulls(tt.answer, tt.keys), tt.want)
		})
	}
}

func TestDropNullsNotJSON(t *testing.T) {
	t.Parallel()
	keys := optionalKeys{"skip_reason": true}
	for _, in := range []string{`no answer`, `{"skip_reason":null`, `{"skip_reason":null} and more`} {
		t.Run(in, func(t *testing.T) {
			t.Parallel()
			if got := dropNulls(in, keys); got != in {
				t.Errorf("dropNulls = %q, want %q", got, in)
			}
		})
	}
}

func TestStrictSchemaRefLoop(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		in   string
		keys optionalKeys
	}{
		{
			name: "a definition that is a reference to itself",
			in:   `{"type":"object","properties":{"a":{"$ref":"#/$defs/d"}},"$defs":{"d":{"$ref":"#/$defs/d"}}}`,
			keys: optionalKeys{"a": true},
		},
		{
			name: "a definition with a property that refers to it",
			in: `{"type":"object","required":["a"],"properties":{"a":{"$ref":"#/$defs/d"}},
				"$defs":{"d":{"type":"object","properties":{"next":{"$ref":"#/$defs/d"}}}}}`,
			keys: optionalKeys{"a.next": true},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, keys, err := strictSchema([]byte(tt.in))
			if err != nil {
				t.Fatalf("strictSchema: %v", err)
			}
			decodeJSON(t, string(got))
			assertKeys(t, keys, tt.keys)
		})
	}
}

func TestStrictSchemaLimits(t *testing.T) {
	t.Parallel()
	deep := strings.Repeat(`{"items":`, maxSchemaDepth+1) + `{}` + strings.Repeat(`}`, maxSchemaDepth+1)

	// Each definition refers to each other definition. The ref loop guard alone
	// does not bound the number of paths through them.
	var props, defs []string
	for i := range 12 {
		props = append(props, fmt.Sprintf(`"p%d":{"$ref":"#/$defs/d%d"}`, i, i))
	}
	for i := range 12 {
		defs = append(defs, fmt.Sprintf(`"d%d":{"properties":{%s}}`, i, strings.Join(props, ",")))
	}
	wide := fmt.Sprintf(`{"properties":{%s},"$defs":{%s}}`, strings.Join(props, ","), strings.Join(defs, ","))

	// No property uses the definition, so only the strict step reaches its depth.
	unused := `{"$defs":{"d":` + deep + `}}`

	tests := []struct {
		name, in string
		want     error
	}{
		{name: "too deep", in: deep, want: errSchemaDepth},
		{name: "too deep in an unused definition", in: unused, want: errSchemaDepth},
		{name: "too many nodes", in: wide, want: errSchemaSize},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			in := tt.in
			got, keys, err := strictSchema([]byte(in))
			if !errors.Is(err, tt.want) {
				t.Fatalf("strictSchema: %v, want %v", err, tt.want)
			}
			if string(got) != in {
				t.Error("the schema changed")
			}
			assertKeys(t, keys, nil)
		})
	}
}

func shortTempDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "kb")
	if err != nil {
		t.Fatalf("temp dir: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return dir
}

func writeSchemaFile(t *testing.T, dir, strict string) string {
	t.Helper()
	path, err := schemaFile(dir, []byte(strict))
	if err != nil {
		t.Fatalf("schemaFile: %v", err)
	}
	return path
}

func TestSchemaFile(t *testing.T) {
	t.Parallel()
	dir := shortTempDir(t)
	const strict = `{"type":"object"}`
	path := writeSchemaFile(t, dir, strict)

	sum := sha256.Sum256([]byte(strict))
	want := filepath.Join(dir, "codex-schema-"+hex.EncodeToString(sum[:])[:16]+".json")
	if path != want {
		t.Errorf("path = %q, want %q", path, want)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if string(got) != strict {
		t.Errorf("content = %q, want %q", got, strict)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat: %v", err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Errorf("mode = %o, want 600", info.Mode().Perm())
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read dir: %v", err)
	}
	if len(entries) != 1 {
		t.Errorf("files = %d, want 1 (no temp file left)", len(entries))
	}
}

func assertOnlySchemaFile(t *testing.T, dir, path, want string) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if string(got) != want {
		t.Errorf("content = %q, want %q", got, want)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read dir: %v", err)
	}
	if len(entries) != 1 || entries[0].Name() != filepath.Base(path) {
		t.Errorf("files = %v, want only %s", entries, filepath.Base(path))
	}
}

func TestSchemaFileExists(t *testing.T) {
	t.Parallel()
	const strict = `{"type":"object"}`
	// The last content has the size of the right one.
	for name, bad := range map[string]string{"marker": "marker", "empty": "", "same size": `{"type":"OBJECT"}`} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := shortTempDir(t)
			path := writeSchemaFile(t, dir, strict)
			if err := os.WriteFile(path, []byte(bad), 0o600); err != nil {
				t.Fatalf("write the bad file: %v", err)
			}

			if again := writeSchemaFile(t, dir, strict); again != path {
				t.Errorf("path = %q, want %q", again, path)
			}
			assertOnlySchemaFile(t, dir, path, strict)
			if other := writeSchemaFile(t, dir, `{"type":"array"}`); other == path {
				t.Errorf("different bytes give the same path %q", other)
			}
		})
	}
}

func TestSchemaFileKeepsGoodFile(t *testing.T) {
	t.Parallel()
	dir := shortTempDir(t)
	path := writeSchemaFile(t, dir, `{}`)
	before, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat: %v", err)
	}

	writeSchemaFile(t, dir, `{}`)

	after, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat: %v", err)
	}
	if !os.SameFile(before, after) {
		t.Error("the good file was replaced")
	}
}

func TestSchemaFileNotRegular(t *testing.T) {
	t.Parallel()
	dir := shortTempDir(t)
	path := writeSchemaFile(t, dir, `{}`)
	if err := os.Remove(path); err != nil {
		t.Fatalf("remove: %v", err)
	}
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}

	got, err := schemaFile(dir, []byte(`{}`))
	if err == nil || !strings.Contains(err.Error(), "not a regular file") {
		t.Errorf("schemaFile = %q, %v, want a \"not a regular file\" error", got, err)
	}
}

// publish is the step that two processes can run at the same time: it must not
// replace a file that exists.
func TestPublishDoesNotReplace(t *testing.T) {
	t.Parallel()
	dir := shortTempDir(t)
	path := filepath.Join(dir, "schema.json")
	if err := publish(path, []byte("first")); err != nil {
		t.Fatalf("publish: %v", err)
	}
	before, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat: %v", err)
	}

	if err := publish(path, []byte("first")); err != nil {
		t.Errorf("publish of the same bytes: %v", err)
	}
	if err := publish(path, []byte("second")); !errors.Is(err, errSchemaContent) {
		t.Errorf("publish of other bytes: %v, want %v", err, errSchemaContent)
	}

	after, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat: %v", err)
	}
	if !os.SameFile(before, after) {
		t.Error("the file was replaced")
	}
	assertOnlySchemaFile(t, dir, path, "first")
}

// runParallel runs call in many goroutines that start together.
func runParallel(call func()) {
	var ready, done sync.WaitGroup
	start := make(chan struct{})
	for range 32 {
		ready.Add(1)
		done.Go(func() {
			ready.Done()
			<-start
			call()
		})
	}
	ready.Wait()
	close(start)
	done.Wait()
}

func TestSchemaFileParallel(t *testing.T) {
	t.Parallel()
	dir := shortTempDir(t)
	const strict = `{"type":"object"}`

	runParallel(func() {
		path, err := schemaFile(dir, []byte(strict))
		if err != nil {
			t.Errorf("schemaFile: %v", err)
			return
		}
		got, err := os.ReadFile(path)
		if err != nil || string(got) != strict {
			t.Errorf("read = %q, %v, want %q", got, err, strict)
		}
	})

	assertOnlySchemaFile(t, dir, writeSchemaFile(t, dir, strict), strict)
}

// The calls of publish have no common lock, like the calls of two processes.
func TestPublishParallel(t *testing.T) {
	t.Parallel()
	dir := shortTempDir(t)
	path := filepath.Join(dir, "schema.json")
	const strict = `{"type":"object"}`

	runParallel(func() {
		if err := publish(path, []byte(strict)); err != nil {
			t.Errorf("publish: %v", err)
		}
	})

	assertOnlySchemaFile(t, dir, path, strict)
}

func TestSchemaFileWriteFails(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(shortTempDir(t), "missing")
	if path, err := schemaFile(dir, []byte(`{}`)); err == nil {
		t.Errorf("schemaFile = %q, want an error", path)
	}
}

// withoutHardLinks makes each link fail, like a FAT or exFAT file system. A test
// that uses it must not run in parallel.
func withoutHardLinks(t *testing.T) {
	t.Helper()
	old := linkFile
	linkFile = func(oldname, newname string) error {
		return &os.LinkError{Op: "link", Old: oldname, New: newname, Err: errors.ErrUnsupported}
	}
	t.Cleanup(func() { linkFile = old })
}

func TestSchemaFileWithoutHardLinks(t *testing.T) {
	withoutHardLinks(t)
	dir := shortTempDir(t)
	const strict = `{"type":"object"}`
	path := writeSchemaFile(t, dir, strict)
	assertOnlySchemaFile(t, dir, path, strict)

	if again := writeSchemaFile(t, dir, strict); again != path {
		t.Errorf("path = %q, want %q", again, path)
	}
	assertOnlySchemaFile(t, dir, path, strict)
}

func TestPublishWithoutHardLinksDoesNotReplace(t *testing.T) {
	withoutHardLinks(t)
	dir := shortTempDir(t)
	path := filepath.Join(dir, "schema.json")
	if err := publish(path, []byte("first")); err != nil {
		t.Fatalf("publish: %v", err)
	}
	if err := publish(path, []byte("first")); err != nil {
		t.Errorf("publish of the same bytes: %v", err)
	}
	if err := publish(path, []byte("second")); !errors.Is(err, errSchemaContent) {
		t.Errorf("publish of other bytes: %v, want %v", err, errSchemaContent)
	}
	assertOnlySchemaFile(t, dir, path, "first")
}

func TestPublishParallelWithoutHardLinks(t *testing.T) {
	withoutHardLinks(t)
	dir := shortTempDir(t)
	path := filepath.Join(dir, "schema.json")
	const strict = `{"type":"object"}`

	runParallel(func() {
		if err := publish(path, []byte(strict)); err != nil {
			t.Errorf("publish: %v", err)
		}
	})

	assertOnlySchemaFile(t, dir, path, strict)
}
