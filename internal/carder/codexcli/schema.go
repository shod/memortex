package codexcli

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	// maxSchemaDepth limits the nesting of a schema, with the followed refs.
	maxSchemaDepth = 64
	// maxSchemaNodes limits the number of places that the search for optional
	// keys visits. Refs can multiply that number.
	maxSchemaNodes = 10000

	refPrefix = "#/$defs/"

	// fileRetries and fileRetryWait bound the wait for a file that is in use.
	fileRetries   = 50
	fileRetryWait = 10 * time.Millisecond
)

var (
	errSchemaDepth = errors.New("codexcli: the schema is nested too deeply")
	errSchemaSize  = errors.New("codexcli: the schema has too many nodes")

	errSchemaContent = errors.New("codexcli: the schema file has another content")
)

// linkFile publishes the schema file. It is a variable so that a test can act as
// a file system without hard links.
//
// @created-by T009
var linkFile = os.Link

// schemaMu guards the schema file against parallel calls of schemaFile.
var schemaMu sync.Mutex

// optionalKeys is the set of the places of a schema where a property is
// optional: the key is in "properties" of an object schema and not in the
// "required" list of that object. Each entry is a path from the root of the
// answer. A "." joins property names and "[]" stands for the items of an array,
// for example "skip_reason" and "cards[].project_hint". A "$ref" does not show
// in a path: the path follows the answer, not the schema. So the same key name
// can be optional in one object and required in another. A ref that is already in
// use is not followed, so there are no paths below the first level of a
// recursion. A property name with "." or "[]" is not supported.
//
// @created-by T003
type optionalKeys map[string]bool

// strictSchema returns the copy of schema that the codex command accepts: no
// "$schema" and "$id", and each optional property is required and nullable. It
// also returns the places of the optional properties. A schema that is not a
// JSON object is returned as it is. A schema over the limits is returned as it
// is, with an error. Only "properties", "items" and "$defs" are walked.
//
// @created-by T003
// @modified-by T004
func strictSchema(schema []byte) ([]byte, optionalKeys, error) {
	value, ok := decodeOne(schema)
	root, isObject := value.(map[string]any)
	if !ok || !isObject {
		return schema, nil, nil
	}

	// The search reads the "required" lists, so it runs before the changes.
	defs, _ := root["$defs"].(map[string]any)
	finder := keyFinder{defs: defs, keys: optionalKeys{}, open: map[string]bool{}}
	if err := finder.find(root, "", 0); err != nil {
		return schema, nil, err
	}

	delete(root, "$schema")
	delete(root, "$id")
	if err := makeStrict(root, 0); err != nil {
		return schema, nil, err
	}
	strict, err := encodeJSON(root)
	if err != nil {
		return schema, nil, fmt.Errorf("codexcli: encode the schema: %w", err)
	}
	return strict, finder.keys, nil
}

// keyFinder collects the optional keys of a schema along the paths of the
// answer.
//
// @created-by T004
type keyFinder struct {
	defs  map[string]any
	keys  optionalKeys
	open  map[string]bool // the refs that are in use on the current path
	nodes int
}

// find adds the optional keys of the schema node at path.
//
// @created-by T004
func (f *keyFinder) find(node any, path string, depth int) error {
	object, ok := node.(map[string]any)
	if !ok {
		return nil
	}
	if depth > maxSchemaDepth {
		return errSchemaDepth
	}
	if f.nodes++; f.nodes > maxSchemaNodes {
		return errSchemaSize
	}
	if err := f.follow(object, path, depth); err != nil {
		return err
	}

	props, _ := object["properties"].(map[string]any)
	required := requiredNames(object)
	for name, child := range props {
		childPath := joinPath(path, name)
		if !required[name] {
			f.keys[childPath] = true
		}
		if err := f.find(child, childPath, depth+1); err != nil {
			return err
		}
	}
	return f.find(object["items"], path+"[]", depth+1)
}

// follow searches the definition that the "$ref" of object names. A definition
// that is already in use is not searched again, so a ref loop ends.
//
// @created-by T004
func (f *keyFinder) follow(object map[string]any, path string, depth int) error {
	ref, _ := object["$ref"].(string)
	name, local := strings.CutPrefix(ref, refPrefix)
	if !local || f.open[name] {
		return nil
	}
	f.open[name] = true
	defer delete(f.open, name)
	return f.find(f.defs[name], path, depth+1)
}

// makeStrict changes the schema node and the nodes under it: each optional
// property becomes required and nullable.
//
// @created-by T004
func makeStrict(node any, depth int) error {
	object, ok := node.(map[string]any)
	if !ok {
		return nil
	}
	if depth > maxSchemaDepth {
		return errSchemaDepth
	}
	defs, _ := object["$defs"].(map[string]any)
	props, _ := object["properties"].(map[string]any)
	children := slices.AppendSeq([]any{object["items"]}, maps.Values(defs))
	children = slices.AppendSeq(children, maps.Values(props))
	for _, child := range children {
		if err := makeStrict(child, depth+1); err != nil {
			return err
		}
	}
	requireAll(object, props)
	return nil
}

// requireAll adds each optional property of object to its "required" list and
// allows null for it.
//
// @created-by T004
func requireAll(object, props map[string]any) {
	required := requiredNames(object)
	list, _ := object["required"].([]any)
	added := false
	for _, name := range slices.Sorted(maps.Keys(props)) {
		if required[name] {
			continue
		}
		props[name] = nullable(props[name])
		list = append(list, name)
		added = true
	}
	if added {
		object["required"] = list
	}
}

// nullable returns the schema node changed so that it also accepts null. A node
// without a "type" is wrapped in "anyOf".
//
// @created-by T004
func nullable(node any) any {
	object, _ := node.(map[string]any)
	switch kind := object["type"].(type) {
	case string:
		if kind != "null" {
			object["type"] = []any{kind, "null"}
		}
	case []any:
		if !slices.Contains(kind, any("null")) {
			object["type"] = append(kind, "null")
		}
	default:
		return map[string]any{"anyOf": []any{node, map[string]any{"type": "null"}}}
	}
	if enum, ok := object["enum"].([]any); ok && !slices.Contains(enum, nil) {
		object["enum"] = append(enum, nil)
	}
	return object
}

func requiredNames(object map[string]any) map[string]bool {
	list, _ := object["required"].([]any)
	names := make(map[string]bool, len(list))
	for _, item := range list {
		if name, ok := item.(string); ok {
			names[name] = true
		}
	}
	return names
}

func joinPath(path, name string) string {
	if path == "" {
		return name
	}
	return path + "." + name
}

// dropNulls removes from the JSON answer each key that has the value null and
// is in keys. An answer that is not JSON is returned as it is, and so is an
// answer with nothing to remove.
//
// @created-by T003
// @modified-by T004
func dropNulls(answer string, keys optionalKeys) string {
	value, ok := decodeOne([]byte(answer))
	if !ok || !removeNulls(value, "", keys) {
		return answer
	}
	out, err := encodeJSON(value)
	if err != nil {
		return answer
	}
	return string(out)
}

// removeNulls changes value in place and reports whether it removed a key.
//
// @created-by T004
func removeNulls(value any, path string, keys optionalKeys) bool {
	removed := false
	switch node := value.(type) {
	case map[string]any:
		for name, child := range node {
			childPath := joinPath(path, name)
			if child == nil && keys[childPath] {
				delete(node, name)
				removed = true
				continue
			}
			removed = removeNulls(child, childPath, keys) || removed
		}
	case []any:
		for _, child := range node {
			removed = removeNulls(child, path+"[]", keys) || removed
		}
	}
	return removed
}

// decodeOne parses data that holds exactly one JSON value. A number keeps its
// text.
//
// @created-by T004
func decodeOne(data []byte) (any, bool) {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return nil, false
	}
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		return nil, false
	}
	return value, true
}

// encodeJSON writes value on one line and does not escape "<", ">" and "&".
//
// @created-by T004
func encodeJSON(value any) ([]byte, error) {
	var out bytes.Buffer
	encoder := json.NewEncoder(&out)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(out.Bytes(), []byte("\n")), nil
}

// schemaFile returns the path of the file in workDir that holds strict. The name
// comes from the content. A file with that content is not written again; a
// regular file with another content is replaced. Each other entry at the path is
// an error. The caller creates workDir.
//
// @created-by T004
func schemaFile(workDir string, strict []byte) (string, error) {
	sum := sha256.Sum256(strict)
	path := filepath.Join(workDir, "codex-schema-"+hex.EncodeToString(sum[:8])+".json")

	// The lock keeps the calls of this process apart. Another process is handled
	// by publish.
	schemaMu.Lock()
	defer schemaMu.Unlock()

	switch err := checkSchemaFile(path, strict); {
	case err == nil:
		return path, nil
	case errors.Is(err, errSchemaContent):
		if err := removeFile(path); err != nil {
			return "", fmt.Errorf("codexcli: remove the bad schema file: %w", err)
		}
	case !errors.Is(err, fs.ErrNotExist):
		return "", fmt.Errorf("codexcli: check the schema file: %w", err)
	}
	if err := publish(path, strict); err != nil {
		return "", fmt.Errorf("codexcli: write the schema file: %w", err)
	}
	return path, nil
}

// checkSchemaFile reports whether path is a regular file that holds data. A
// regular file with another content gives errSchemaContent.
//
// @created-by T004
func checkSchemaFile(path string, data []byte) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("%s is not a regular file", path)
	}
	var got []byte
	err = retryFile(func() (readErr error) {
		got, readErr = os.ReadFile(filepath.Clean(path))
		return readErr
	})
	if err != nil {
		return err
	}
	if !bytes.Equal(got, data) {
		return errSchemaContent
	}
	return nil
}

// publish writes data to a synced temp file with mode 0600 and links it to path,
// so a parallel reader does not see a part of the file. The link fails when path
// exists: a file that another process published stays as it is. A file system
// without hard links gets a rename instead.
//
// @created-by T004
// @modified-by T009
func publish(path string, data []byte) error {
	temp, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	defer func() {
		// A temp file that stays does no harm, so it does not fail the call.
		_ = removeFile(temp.Name())
	}()
	_, writeErr := temp.Write(data)
	if err := errors.Join(writeErr, temp.Sync(), temp.Close()); err != nil {
		return err
	}
	err = linkFile(temp.Name(), path)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, fs.ErrExist):
		return checkSchemaFile(path, data)
	}
	return renameNew(temp.Name(), path, data)
}

// renameNew moves temp to path when nothing is at path. A rename replaces a
// file, so the check runs first. Another process can write path between the two
// steps; the name comes from the content, so its file has the same content.
//
// @created-by T009
func renameNew(temp, path string, data []byte) error {
	if err := checkSchemaFile(path, data); !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	renameErr := os.Rename(temp, path)
	if renameErr == nil {
		return nil
	}
	// Windows refuses the rename while another process holds the target.
	if err := checkSchemaFile(path, data); !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return renameErr
}

// removeFile removes path. A path that does not exist is not an error.
//
// @created-by T004
func removeFile(path string) error {
	err := retryFile(func() error { return os.Remove(path) })
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

// retryFile runs op again for a short time: Windows refuses to open or remove a
// file for a moment while another process uses it.
//
// @created-by T004
func retryFile(op func() error) error {
	err := op()
	for i := 0; i < fileRetries && err != nil && !errors.Is(err, fs.ErrNotExist); i++ {
		time.Sleep(fileRetryWait)
		err = op()
	}
	return err
}
