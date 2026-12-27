package bundle

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"os"
	"path"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"go.yaml.in/yaml/v3"

	"github.com/shod/memortex/pkg/redact"
)

const (
	profilesDir  = "profiles"
	cardTypesDir = "card-types"
	rulesFile    = "rules.yaml"

	maxProfileTitle        = 90
	maxProfileInstructions = 4000
	maxProfileTypes        = 20
	maxTypeDescription     = 300
)

// typeIDPattern is the form of a custom card type id.
//
// @created-by T020
var typeIDPattern = regexp.MustCompile(`^[a-z][a-z0-9-]{1,39}$`)

// isBuiltinTypeID tells whether the id is one of the built-in card type ids. A
// built-in id can have an underscore, which a custom id cannot.
//
// @created-by T028
// @spec FR-018
func isBuiltinTypeID(id string) bool {
	return slices.ContainsFunc(builtinTypes, func(t CardType) bool { return t.ID == id })
}

// profileDoc is the content of one profiles/<name>.yaml file.
//
// @created-by T020
type profileDoc struct {
	Version        int      `yaml:"version"`
	ID             string   `yaml:"id"`
	ProfileVersion int      `yaml:"profile_version"`
	Title          string   `yaml:"title"`
	Instructions   string   `yaml:"instructions"`
	CardTypes      []string `yaml:"card_types"`
}

// cardTypeDoc is the content of one card-types/<name>.yaml file.
//
// @created-by T020
type cardTypeDoc struct {
	Version     int    `yaml:"version"`
	ID          string `yaml:"id"`
	Description string `yaml:"description"`
}

// rulesDoc is the content of profiles/rules.yaml.
//
// @created-by T020
type rulesDoc struct {
	Version int       `yaml:"version"`
	Rules   []ruleDoc `yaml:"rules"`
}

// ruleDoc is one entry of the rules list.
//
// @created-by T020
type ruleDoc struct {
	Source  string `yaml:"source"`
	Glob    string `yaml:"glob"`
	Profile string `yaml:"profile"`
}

// profileDecl is a loaded profile with the position of its declaration. The
// position serves the checks that run after all layers are merged.
//
// @created-by T020
// @modified-by REVIEW-FIX-032
type profileDecl struct {
	Profile   // Profile.File is the file of the declaration
	TypesLine int
	TypesCol  int
	// Entries holds the position of each card_types entry, in list order.
	//
	// @created-by T028
	Entries []yamlPos
}

// yamlPos is a line and a column in a YAML file, both starting at 1.
//
// @created-by T028
type yamlPos struct {
	Line, Col int
}

// layerData is everything one layer declares.
//
// @created-by T020
type layerData struct {
	layer    Layer
	types    []CardType
	profiles []profileDecl
	rules    []Rule
	problems []Problem
}

// loadLayer reads the profiles, the rules and the card types of one layer. The
// prefix is the folder of the layer inside the bundle root: empty for the
// bundle itself. A missing folder is not a problem.
//
// @created-by T020
// @spec FR-001
// @spec FR-020
func loadLayer(root, prefix string, layer Layer) layerData {
	ld := layerData{layer: layer}

	names, problems := listYAML(root, prefix+profilesDir)
	ld.problems = append(ld.problems, problems...)
	seen := map[string]string{}
	for _, name := range names {
		file := prefix + profilesDir + "/" + name
		if name == rulesFile {
			rules, ruleProblems := loadRules(root, file, layer)
			ld.rules = append(ld.rules, rules...)
			ld.problems = append(ld.problems, ruleProblems...)
			continue
		}
		decl, profileProblems := loadProfile(root, file, layer)
		ld.problems = append(ld.problems, profileProblems...)
		if profileProblems != nil {
			continue
		}
		if first, dup := seen[decl.ID]; dup {
			ld.problems = append(ld.problems, Problem{
				File: file, Line: 1, Column: 1,
				Message: "profile id " + quote(decl.ID) + " is already declared in " + first,
			})
			continue
		}
		seen[decl.ID] = file
		ld.profiles = append(ld.profiles, decl)
	}

	names, problems = listYAML(root, prefix+cardTypesDir)
	ld.problems = append(ld.problems, problems...)
	seenTypes := map[string]string{}
	for _, name := range names {
		file := prefix + cardTypesDir + "/" + name
		ct, typeProblems := loadCardType(root, file, layer)
		ld.problems = append(ld.problems, typeProblems...)
		if typeProblems != nil {
			continue
		}
		if first, dup := seenTypes[ct.ID]; dup {
			ld.problems = append(ld.problems, Problem{
				File: file, Line: 1, Column: 1,
				Message: "card type id " + quote(ct.ID) + " is already declared in " + first,
			})
			continue
		}
		seenTypes[ct.ID] = file
		ld.types = append(ld.types, ct)
	}
	return ld
}

// listYAML returns the sorted names of the `.yaml` files in one folder of the
// bundle. A nested folder gives a warning and is ignored. A missing folder
// gives nothing.
//
// @created-by T020
func listYAML(root, dir string) ([]string, []Problem) {
	r, err := os.OpenRoot(root)
	if err != nil {
		return nil, nil
	}
	defer func() { _ = r.Close() }()
	entries, err := fs.ReadDir(r.FS(), dir)
	if err != nil {
		return nil, nil
	}
	var names []string
	var problems []Problem
	for _, e := range entries {
		if e.IsDir() {
			problems = append(problems, Problem{
				File: dir + "/" + e.Name(), Line: 1, Column: 1,
				Message: "nested folder is ignored",
			})
			continue
		}
		if path.Ext(e.Name()) == ".yaml" {
			names = append(names, e.Name())
		}
	}
	return names, problems
}

// loadProfile reads and checks one profile file. Any problem drops the file.
//
// @created-by T020
// @modified-by REVIEW-FIX-032
// @spec FR-020
func loadProfile(root, file string, layer Layer) (profileDecl, []Problem) {
	node, problems := readNode(root, file)
	if problems != nil {
		return profileDecl{}, problems
	}
	if problems = checkKeys(file, node, "version", "id", "profile_version", "title", "instructions", "card_types"); problems != nil {
		return profileDecl{}, problems
	}
	if problems = missingKeys(file, node, "version", "id", "profile_version", "instructions", "card_types"); problems != nil {
		return profileDecl{}, problems
	}
	var doc profileDoc
	if problems = decodeDoc(file, node, &doc); problems != nil {
		return profileDecl{}, problems
	}

	bad := func(key, msg string) {
		line, col := valuePos(node, key)
		problems = append(problems, Problem{File: file, Line: line, Column: col, Message: msg})
	}
	if doc.Version != 1 {
		bad("version", "version must be 1")
	}
	switch {
	case doc.ID == DefaultProfileID:
		bad("id", "profile id "+quote(DefaultProfileID)+" is reserved")
	case !idPattern.MatchString(doc.ID):
		bad("id", "id must match [a-z0-9][a-z0-9-]{0,62}")
	}
	if doc.ProfileVersion < 1 {
		bad("profile_version", "profile_version must be 1 or more")
	}
	if utf8.RuneCountInString(doc.Title) > maxProfileTitle {
		bad("title", fmt.Sprintf("title must have at most %d characters", maxProfileTitle))
	}
	switch {
	case strings.TrimSpace(doc.Instructions) == "":
		bad("instructions", "instructions must not be empty")
	case utf8.RuneCountInString(doc.Instructions) > maxProfileInstructions:
		bad("instructions", fmt.Sprintf("instructions must have at most %d characters", maxProfileInstructions))
	}
	if len(doc.CardTypes) > maxProfileTypes {
		bad("card_types", fmt.Sprintf("card_types must have at most %d ids", maxProfileTypes))
	}
	if problems != nil {
		return profileDecl{}, problems
	}

	line, col := valuePos(node, "card_types")
	versionLine, versionCol := valuePos(node, "profile_version")
	instructions := redact.Redact(strings.TrimSpace(doc.Instructions)).Text
	title := strings.TrimSpace(doc.Title)
	types := slices.Clone(doc.CardTypes)
	var entries []yamlPos
	for _, item := range listItems(node, "card_types") {
		entries = append(entries, yamlPos{Line: item.Line, Col: item.Column})
	}
	return profileDecl{
		Profile: Profile{
			ID:            doc.ID,
			Version:       doc.ProfileVersion,
			Title:         title,
			Instructions:  instructions,
			CardTypes:     types,
			ContentHash:   contentHash(title, instructions, types),
			Layer:         layer,
			State:         ProfileActive,
			File:          file,
			VersionLine:   versionLine,
			VersionColumn: versionCol,
		},
		TypesLine: line, TypesCol: col, Entries: entries,
	}, nil
}

// loadCardType reads and checks one card type file. Any problem drops the file.
//
// @created-by T020
// @spec FR-020
func loadCardType(root, file string, layer Layer) (CardType, []Problem) {
	node, problems := readNode(root, file)
	if problems != nil {
		return CardType{}, problems
	}
	if problems = checkKeys(file, node, "version", "id", "description"); problems != nil {
		return CardType{}, problems
	}
	if problems = missingKeys(file, node, "version", "id", "description"); problems != nil {
		return CardType{}, problems
	}
	var doc cardTypeDoc
	if problems = decodeDoc(file, node, &doc); problems != nil {
		return CardType{}, problems
	}

	bad := func(key, msg string) {
		line, col := valuePos(node, key)
		problems = append(problems, Problem{File: file, Line: line, Column: col, Message: msg})
	}
	if doc.Version != 1 {
		bad("version", "version must be 1")
	}
	if !typeIDPattern.MatchString(doc.ID) && !isBuiltinTypeID(doc.ID) {
		bad("id", "id must match [a-z][a-z0-9-]{1,39}")
	}
	switch {
	case strings.TrimSpace(doc.Description) == "":
		bad("description", "description must not be empty")
	case utf8.RuneCountInString(doc.Description) > maxTypeDescription:
		bad("description", fmt.Sprintf("description must have at most %d characters", maxTypeDescription))
	}
	if problems != nil {
		return CardType{}, problems
	}
	line, _ := valuePos(node, "id")
	return CardType{
		ID:          doc.ID,
		Description: redact.Redact(strings.TrimSpace(doc.Description)).Text,
		Layer:       layer,
		File:        file,
		Line:        line,
	}, nil
}

// loadRules reads and checks profiles/rules.yaml. A bad rule is skipped with a
// problem. A problem in the whole file drops all rules of the file.
//
// @created-by T020
// @spec FR-008
// @spec FR-020
func loadRules(root, file string, layer Layer) ([]Rule, []Problem) {
	node, problems := readNode(root, file)
	if problems != nil {
		return nil, problems
	}
	if problems = checkKeys(file, node, "version", "rules"); problems != nil {
		return nil, problems
	}
	if problems = checkItemKeys(file, node, "rules", "source", "glob", "profile"); problems != nil {
		return nil, problems
	}
	var doc rulesDoc
	if problems = decodeDoc(file, node, &doc); problems != nil {
		return nil, problems
	}
	if doc.Version != 1 {
		line, col := valuePos(node, "version")
		return nil, []Problem{{File: file, Line: line, Column: col, Message: "version must be 1"}}
	}

	var rules []Rule
	for i, item := range listItems(node, "rules") {
		rd := doc.Rules[i]
		fail := func(msg string) {
			problems = append(problems, Problem{File: file, Line: item.Line, Column: item.Column, Message: msg})
		}
		source := rd.Source
		if source == "" {
			source = SourceMarkdown
		}
		switch {
		case source != SourceMarkdown:
			fail("rule source " + quote(source) + " is not supported")
		case rd.Glob == "":
			fail("rule glob must not be empty")
		case rd.Profile == "":
			fail("rule profile must not be empty")
		default:
			if err := ValidGlob(rd.Glob); err != nil {
				fail("rule glob " + quote(rd.Glob) + ": " + err.Error())
				continue
			}
			rules = append(rules, Rule{
				Source: source, Glob: rd.Glob, Profile: rd.Profile,
				Layer: layer, File: file, Line: item.Line, Column: item.Column,
			})
		}
	}
	return rules, problems
}

// missingKeys reports each required top-level key that the mapping lacks.
//
// @created-by T020
func missingKeys(file string, node *yaml.Node, required ...string) []Problem {
	var problems []Problem
	for _, key := range required {
		found := false
		for i := 0; i+1 < len(node.Content); i += 2 {
			if node.Content[i].Value == key {
				found = true
			}
		}
		if !found {
			problems = append(problems, Problem{
				File: file, Line: node.Line, Column: node.Column,
				Message: "missing key " + quote(key),
			})
		}
	}
	return problems
}

// contentHash is the sha256 of the canonical content of a profile: the
// instructions, the sorted card types and the title.
//
// @created-by T020
// @spec FR-026
func contentHash(title, instructions string, types []string) string {
	sorted := slices.Sorted(slices.Values(types))
	h := sha256.New()
	for _, part := range []string{instructions, strings.Join(sorted, "\n"), title} {
		_, _ = h.Write([]byte(part))
		_, _ = h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil))
}
