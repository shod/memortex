package bundle

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"
)

// State is the state of the bundle allowlist.
//
// @created-by T009
type State string

// The states of a Snapshot.
//
// @created-by T009
const (
	StateNone    State = "none"
	StateOK      State = "ok"
	StateInvalid State = "invalid"
)

// Snapshot is the parsed state of one bundle folder.
//
// @created-by T009
type Snapshot struct {
	State    State
	ID       string
	Root     string
	Patterns []string
	Folders  map[string]string
	Problems []Problem
}

const (
	bundleFile  = "bundle.yaml"
	sourcesFile = "sources.yaml"
)

var (
	idPattern   = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)
	errLineText = regexp.MustCompile(`line (\d+)`)
)

// bundleDoc is the content of bundle.yaml that Load needs. The `packs` key has
// no field: readPacks reads it from the YAML node, so a packs value of the
// wrong shape never makes Load fail (the catalog reports it).
//
// @created-by T010
// @modified-by REVIEW-FIX-032
type bundleDoc struct {
	Version int    `yaml:"version"`
	ID      string `yaml:"id"`
	Name    string `yaml:"name"`
}

// packsShapeMessage is the catalog problem for a packs value that is not a
// list of pack ids.
//
// @created-by REVIEW-FIX-032
const packsShapeMessage = "packs must be a list of pack ids"

// packsDir is the folder of the packs inside the bundle root.
//
// @created-by T036
const packsDir = "packs"

// packRef is a checked pack entry of bundle.yaml.
//
// @created-by T036
type packRef struct {
	ID   string
	Line int
	Col  int
}

// sourcesDoc is the content of sources.yaml.
//
// @created-by T010
type sourcesDoc struct {
	Version int      `yaml:"version"`
	Repos   []string `yaml:"repos"`
	Folders []string `yaml:"folders"`
}

// Load reads the bundle folder at path. An empty path gives the state none.
// The folders map holds the logical folder names mapped to local paths.
// A problem in a whole file makes the snapshot invalid with no patterns and no
// folders (fail closed, FR-017). A rejected pattern or an unmapped folder is a
// problem too, but the state stays ok.
//
// @created-by T009
// @modified-by T010
// @spec FR-006
// @spec FR-007
func Load(path string, folders map[string]string) Snapshot {
	if path == "" {
		return Snapshot{State: StateNone}
	}
	root, err := filepath.Abs(path)
	if err != nil {
		root = path
	}
	snap := Snapshot{State: StateOK, Root: filepath.Clean(root)}
	if info, statErr := os.Stat(snap.Root); statErr != nil || !info.IsDir() {
		snap.Problems = []Problem{{File: bundleFile, Line: 1, Column: 1, Message: "bundle folder is not readable"}}
		return invalid(snap)
	}

	id, bundleProblems := loadBundle(snap.Root)
	patterns, mapped, sourceProblems, sourcesFatal := loadSources(snap.Root, folders)
	snap.ID = id
	snap.Problems = slices.Concat(bundleProblems, sourceProblems)
	if len(bundleProblems) > 0 || sourcesFatal {
		return invalid(snap)
	}
	snap.Patterns = patterns
	snap.Folders = mapped
	return snap
}

// invalid turns a snapshot into the fail-closed invalid state.
//
// @created-by T010
func invalid(snap Snapshot) Snapshot {
	snap.State = StateInvalid
	snap.ID = ""
	snap.Patterns = nil
	snap.Folders = nil
	return snap
}

// loadBundle reads bundle.yaml. Any problem is a whole-file problem.
//
// @created-by T010
func loadBundle(root string) (string, []Problem) {
	node, problems := readNode(root, bundleFile)
	if problems != nil {
		return "", problems
	}
	if problems = checkKeys(bundleFile, node, "version", "id", "name", "packs"); problems != nil {
		return "", problems
	}
	var doc bundleDoc
	if problems = decodeDoc(bundleFile, node, &doc); problems != nil {
		return "", problems
	}
	if doc.Version != 1 {
		line, col := valuePos(node, "version")
		return "", []Problem{{File: bundleFile, Line: line, Column: col, Message: "version must be 1"}}
	}
	if !idPattern.MatchString(doc.ID) {
		line, col := valuePos(node, "id")
		return "", []Problem{{File: bundleFile, Line: line, Column: col, Message: "id must match [a-z0-9][a-z0-9-]{0,62}"}}
	}
	return doc.ID, nil
}

// readPacks reads the `packs` key of bundle.yaml from the YAML node and checks
// each entry. A packs value that is not a sequence is one problem at the value;
// an entry that is not a scalar is a problem at the entry. A bad id, a repeated
// id or a missing pack folder is a problem at the entry too; the entry is left
// out. A problem of the whole file is not reported here: Load reports it, so
// the result is empty then.
//
// @created-by T036
// @modified-by REVIEW-FIX-032
// @spec FR-001
func readPacks(root string) ([]packRef, []Problem) {
	node, problems := readNode(root, bundleFile)
	if problems != nil {
		return nil, nil
	}
	value := keyValue(node, "packs")
	if value == nil || (value.Kind == yaml.ScalarNode && value.Tag == "!!null") {
		return nil, nil
	}
	if value.Kind != yaml.SequenceNode {
		return nil, []Problem{{File: bundleFile, Line: value.Line, Column: value.Column, Message: packsShapeMessage}}
	}
	var refs []packRef
	seen := map[string]bool{}
	for _, item := range value.Content {
		id := item.Value
		fail := func(msg string) {
			problems = append(problems, Problem{File: bundleFile, Line: item.Line, Column: item.Column, Message: msg})
		}
		switch {
		case item.Kind != yaml.ScalarNode:
			fail(packsShapeMessage)
		case !idPattern.MatchString(id):
			fail("pack id " + quote(id) + " must match [a-z0-9][a-z0-9-]{0,62}")
		case seen[id]:
			fail("pack " + quote(id) + " is listed more than once")
		case !isDir(root, packsDir+"/"+id):
			seen[id] = true
			fail("pack " + quote(id) + " not found")
		default:
			seen[id] = true
			refs = append(refs, packRef{ID: id, Line: item.Line, Col: item.Column})
		}
	}
	return refs, problems
}

// isDir tells whether the path inside the bundle root is a folder.
//
// @created-by T036
func isDir(root, name string) bool {
	dir, err := os.OpenRoot(root)
	if err != nil {
		return false
	}
	defer func() { _ = dir.Close() }()
	info, err := dir.Stat(name)
	return err == nil && info.IsDir()
}

// loadSources reads sources.yaml. The last result is true for a whole-file
// problem. Problems of single list items are returned with fatal false.
//
// @created-by T010
func loadSources(root string, folderMap map[string]string) (patterns []string, folders map[string]string, problems []Problem, fatal bool) {
	node, problems := readNode(root, sourcesFile)
	if problems != nil {
		return nil, nil, problems, true
	}
	if problems = checkKeys(sourcesFile, node, "version", "repos", "folders"); problems != nil {
		return nil, nil, problems, true
	}
	var doc sourcesDoc
	if problems = decodeDoc(sourcesFile, node, &doc); problems != nil {
		return nil, nil, problems, true
	}
	if doc.Version != 1 {
		line, col := valuePos(node, "version")
		return nil, nil, []Problem{{File: sourcesFile, Line: line, Column: col, Message: "version must be 1"}}, true
	}

	patterns = []string{}
	for i, item := range listItems(node, "repos") {
		if msg := checkPattern(doc.Repos[i]); msg != "" {
			problems = append(problems, Problem{File: sourcesFile, Line: item.Line, Column: item.Column, Message: msg})
			continue
		}
		patterns = append(patterns, doc.Repos[i])
	}
	folders = map[string]string{}
	for i, item := range listItems(node, "folders") {
		name := doc.Folders[i]
		local, ok := folderMap[name]
		if !ok || local == "" {
			problems = append(problems, Problem{
				File: sourcesFile, Line: item.Line, Column: item.Column,
				Message: "folder " + quote(name) + " has no path in [bundle.folders] of the local config",
			})
			continue
		}
		folders[name] = local
	}
	return patterns, folders, problems, false
}

// readNode reads and parses one YAML file of the bundle into a mapping node.
//
// @created-by T010
func readNode(root, name string) (*yaml.Node, []Problem) {
	data, err := readFile(root, name)
	if err != nil {
		msg := "file is not readable"
		if errors.Is(err, fs.ErrNotExist) {
			msg = "file is missing"
		}
		return nil, []Problem{{File: name, Line: 1, Column: 1, Message: msg}}
	}
	var doc yaml.Node
	if err := yaml.NewDecoder(bytes.NewReader(data)).Decode(&doc); err != nil {
		if errors.Is(err, io.EOF) {
			return nil, []Problem{{File: name, Line: 1, Column: 1, Message: "file is empty"}}
		}
		return nil, []Problem{yamlProblem(name, err)}
	}
	if len(doc.Content) != 1 || doc.Content[0].Kind != yaml.MappingNode {
		return nil, []Problem{{File: name, Line: max(doc.Line, 1), Column: max(doc.Column, 1), Message: "file must be a mapping of keys"}}
	}
	return doc.Content[0], nil
}

// readFile reads one file inside the bundle folder. The root keeps the read
// inside the folder.
//
// @created-by T010
func readFile(root, name string) ([]byte, error) {
	dir, err := os.OpenRoot(root)
	if err != nil {
		return nil, err
	}
	defer func() { _ = dir.Close() }()
	return dir.ReadFile(name)
}

// checkKeys reports every top-level key that is not in the known list. The
// position is the position of the key node.
//
// @created-by T010
func checkKeys(file string, node *yaml.Node, known ...string) []Problem {
	var problems []Problem
	for i := 0; i+1 < len(node.Content); i += 2 {
		key := node.Content[i]
		if !slices.Contains(known, key.Value) {
			problems = append(problems, Problem{
				File: file, Line: key.Line, Column: key.Column,
				Message: "unknown key " + quote(key.Value),
			})
		}
	}
	return problems
}

// checkItemKeys reports every key that is not in the known list in the mapping
// items of a top-level sequence key. It is the list form of checkKeys. The
// position is the position of the key node.
//
// @created-by T020
// @spec FR-020
func checkItemKeys(file string, node *yaml.Node, listKey string, known ...string) []Problem {
	var problems []Problem
	for _, item := range listItems(node, listKey) {
		if item.Kind != yaml.MappingNode {
			continue
		}
		problems = append(problems, checkKeys(file, item, known...)...)
	}
	return problems
}

// decodeDoc decodes the node into the struct and turns a type error into a
// problem with the line of the parser.
//
// @created-by T010
func decodeDoc(file string, node *yaml.Node, out any) []Problem {
	if err := node.Decode(out); err != nil {
		return []Problem{yamlProblem(file, err)}
	}
	return nil
}

// yamlProblem converts a parser error to a problem. The parser gives only a
// line, so the column is 1.
//
// @created-by T010
func yamlProblem(file string, err error) Problem {
	var typeErr *yaml.TypeError
	text := err.Error()
	if errors.As(err, &typeErr) && len(typeErr.Errors) > 0 {
		text = typeErr.Errors[0]
	}
	line := 1
	if m := errLineText.FindStringSubmatch(text); m != nil {
		if n, convErr := strconv.Atoi(m[1]); convErr == nil && n > 0 {
			line = n
		}
	}
	text = strings.TrimPrefix(text, "yaml: ")
	text = strings.TrimSpace(strings.TrimPrefix(text, fmt.Sprintf("line %d:", line)))
	return Problem{File: file, Line: line, Column: 1, Message: text}
}

// valuePos returns the position of the value of a top-level key, or the
// position of the mapping when the key is absent.
//
// @created-by T010
func valuePos(node *yaml.Node, key string) (int, int) {
	for i := 0; i+1 < len(node.Content); i += 2 {
		if node.Content[i].Value == key {
			return node.Content[i+1].Line, node.Content[i+1].Column
		}
	}
	return node.Line, node.Column
}

// keyValue returns the value node of a top-level key, or nil when the key is
// absent.
//
// @created-by REVIEW-FIX-032
func keyValue(node *yaml.Node, key string) *yaml.Node {
	for i := 0; i+1 < len(node.Content); i += 2 {
		if node.Content[i].Value == key {
			return node.Content[i+1]
		}
	}
	return nil
}

// listItems returns the item nodes of a top-level sequence key. The decoder
// already checked the type, so a missing or empty key gives no items.
//
// @created-by T010
func listItems(node *yaml.Node, key string) []*yaml.Node {
	for i := 0; i+1 < len(node.Content); i += 2 {
		if node.Content[i].Value == key && node.Content[i+1].Kind == yaml.SequenceNode {
			return node.Content[i+1].Content
		}
	}
	return nil
}
