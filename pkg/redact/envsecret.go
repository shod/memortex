package redact

import (
	"regexp"
	"slices"
	"strings"
)

// Building blocks of the env_secret regexps (research R6).
const (
	// envName is a variable, key or flag name.
	envName = `[A-Za-z_][A-Za-z0-9_.-]*`
	// envValue is a quoted value (the secret is inside the quotes) or an unquoted one.
	// It has three groups: double quoted, single quoted, unquoted.
	envValue = `(?:"([^"\n]*)"|'([^'\n]*)'|([^\s'"]+))`
)

// envForms holds the four forms of env_secret. Each entry lists the groups that
// hold the name and the groups that hold a value. Exactly one name group and
// one value group take part in a match.
var envForms = []struct {
	re     *regexp.Regexp
	names  []int
	values []int
}{
	// 1. Line assignment: NAME=value, optionally after export.
	{
		re:     regexp.MustCompile(`(?m)^[ \t]*(?:export[ \t]+)?(` + envName + `)[ \t]*=[ \t]*` + envValue),
		names:  []int{1},
		values: []int{2, 3, 4},
	},
	// 2. Line key with a colon (.env with ":" and YAML). An unquoted value runs to the
	// end of the line, so prose such as "Token: we need to fix it" is not masked.
	{
		re:     regexp.MustCompile(`(?m)^[ \t]*(?:-[ \t]+)?(` + envName + `)[ \t]*:[ \t]+` + envValue + `(?:[ \t]+#.*)?[ \t]*\r?$`),
		names:  []int{1},
		values: []int{2, 3, 4},
	},
	// 3. JSON key.
	{
		re:     regexp.MustCompile(`"(` + envName + `)"[ \t]*:[ \t]*(?:"([^"\n]*)"|([^,}\]\s'"]+))`),
		names:  []int{1},
		values: []int{2, 3},
	},
	// 4. Long CLI flag (value does not start with "-") and URL query parameter.
	{
		re: regexp.MustCompile(`(?:--(` + envName + `)(?:=|[ \t]+)(?:"([^"\n]*)"|'([^'\n]*)'|([^\s'"-][^\s'"]*))` +
			`|[?&](` + envName + `)=(?:"([^"\n]*)"|'([^'\n]*)'|([^\s&#'"]+)))`),
		names:  []int{1, 5},
		values: []int{2, 3, 4, 6, 7, 8},
	},
}

// envNameWords are the words that make a name secret after normalization.
var envNameWords = []string{"SECRET", "TOKEN", "PASSWORD", "PASS", "APIKEY", "PRIVATE"}

// envNumberRe matches a plain number value.
var envNumberRe = regexp.MustCompile(`^-?[0-9]+(\.[0-9]+)?$`)

// envNameIsSecret reports whether the normalized name contains a secret word.
// Normalization: upper-case, then remove "_", "-" and ".".
func envNameIsSecret(name string) bool {
	norm := strings.NewReplacer("_", "", "-", "", ".", "").Replace(strings.ToUpper(name))
	for _, word := range envNameWords {
		if strings.Contains(norm, word) {
			return true
		}
	}
	return false
}

// envValueIsSkipped reports whether a value is not a secret: empty, a number,
// true, false, null, or an already masked marker.
func envValueIsSkipped(value string) bool {
	if value == "" || envNumberRe.MatchString(value) || strings.HasPrefix(value, "[REDACTED:") {
		return true
	}
	switch strings.ToLower(value) {
	case "true", "false", "null":
		return true
	}
	return false
}

// firstGroup returns the bounds of the first group in groups that took part in loc.
func firstGroup(loc []int, groups []int) (int, int, bool) {
	for _, g := range groups {
		if loc[2*g] >= 0 {
			return loc[2*g], loc[2*g+1], true
		}
	}
	return 0, 0, false
}

// findEnvSecrets returns the byte spans of secret values in text.
func findEnvSecrets(text string) [][2]int {
	var spans [][2]int
	for _, form := range envForms {
		for _, loc := range form.re.FindAllStringSubmatchIndex(text, -1) {
			ns, ne, ok := firstGroup(loc, form.names)
			if !ok || !envNameIsSecret(text[ns:ne]) {
				continue
			}
			vs, ve, ok := firstGroup(loc, form.values)
			if !ok || envValueIsSkipped(text[vs:ve]) {
				continue
			}
			spans = append(spans, [2]int{vs, ve})
		}
	}
	// Drop duplicates found by more than one form.
	slices.SortFunc(spans, func(a, b [2]int) int {
		if a[0] != b[0] {
			return a[0] - b[0]
		}
		return a[1] - b[1]
	})
	return slices.Compact(spans)
}

// envSecretRule returns the env_secret rule: a secret value behind a secret-like name.
func envSecretRule() Rule {
	return Rule{Name: "env_secret", Find: findEnvSecrets}
}
