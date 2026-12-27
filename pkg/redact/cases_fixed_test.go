package redact_test

import (
	"strings"
	"testing"

	"github.com/shod/memortex/pkg/redact"
)

// Alphabets for token(). All secrets here are built at run time from parts,
// never written as one literal, so the secret scanner stays quiet (research R9).
const (
	fixedAlnum   = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	fixedURLSafe = fixedAlnum + "_-"
	fixedUpper   = "ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	fixedDigits  = "0123456789"
	fixedBase64  = fixedAlnum + "+/"
)

// fixedSeed hands out a new seed for every token, so tokens differ but stay stable.
var fixedSeed uint64 = 1000

// fixedTok returns a new deterministic token of n characters.
func fixedTok(n int, alphabet string) string {
	fixedSeed++
	return token(fixedSeed, n, alphabet)
}

// lowEntropy returns n characters of a repeating letter pair. It has no digits and
// a very low entropy, so a later entropy rule never masks it.
func lowEntropy(n int) string {
	return strings.Repeat("aB", n/2+1)[:n]
}

// contextCases puts one secret into the text shapes of research R5: bare, in quotes,
// in brackets, after the word Bearer and at the end of a sentence.
func contextCases(secret, typeName string) []posCase {
	m := marker(typeName)
	one := map[string]int{typeName: 1}
	return []posCase{
		{in: "token " + secret + " done", want: "token " + m + " done", types: one},
		{in: `"` + secret + `"`, want: `"` + m + `"`, types: one},
		{in: "[" + secret + "]", want: "[" + m + "]", types: one},
		{in: "Authorization: Bearer " + secret, want: "Authorization: Bearer " + m, types: one},
		{in: "The key is " + secret + ".", want: "The key is " + m + ".", types: one},
	}
}

// pemBlock builds a private key block. kind is the word before "PRIVATE KEY"
// (may be empty). withEnd false truncates the block: no END line.
func pemBlock(kind, nl string, withEnd bool) string {
	label := kind + "PRIVATE KEY"
	block := "-----BEGIN " + label + "-----" + nl +
		fixedTok(64, fixedBase64) + nl +
		fixedTok(40, fixedBase64)
	if withEnd {
		block += nl + "-----END " + label + "-----"
	}
	return block
}

func init() {
	registerFixedKeys()
	registerFixedTokens()
	registerFixedStructured()
}

// registerFixedKeys registers the key types with a text prefix.
func registerFixedKeys() {
	antKey := func() string { return "sk-" + "ant-" + fixedTok(30, fixedURLSafe) }
	register("anthropic_key", typeCases{
		pos: append(contextCases(antKey(), "anthropic_key"),
			// FR-008: an sk-ant key counts as anthropic_key only, never as openai_key.
			posCase{
				in:    "ANTHROPIC " + antKey() + " end",
				want:  "ANTHROPIC " + marker("anthropic_key") + " end",
				types: map[string]int{"anthropic_key": 1},
			}),
		neg: []string{
			"sk-" + "ant-" + fixedTok(10, fixedAlnum),
			"ask-" + "ant-" + fixedTok(23, fixedAlnum),
			"the sk-" + "ant- prefix marks Anthropic keys",
		},
	})

	oai := func() string { return "sk-" + fixedTok(32, fixedURLSafe) }
	register("openai_key", typeCases{
		pos: append(contextCases(oai(), "openai_key"),
			posCase{
				in:    "use sk-" + "proj-" + fixedTok(40, fixedURLSafe) + " now",
				want:  "use " + marker("openai_key") + " now",
				types: map[string]int{"openai_key": 1},
			}),
		neg: []string{
			"sk-" + fixedTok(10, fixedAlnum),
			"sk-" + fixedTok(19, fixedAlnum),
			"desk-" + fixedTok(25, fixedAlnum),
			"my-sk-" + fixedTok(22, fixedAlnum),
		},
	})

	gh := func(prefix string) string { return prefix + fixedTok(36, fixedAlnum) }
	one := map[string]int{"github_token": 1}
	register("github_token", typeCases{
		pos: append(contextCases(gh("ghp_"), "github_token"),
			posCase{in: "a " + gh("gho_"), want: "a " + marker("github_token"), types: one},
			posCase{in: "a " + gh("ghu_"), want: "a " + marker("github_token"), types: one},
			posCase{in: "a " + gh("ghs_"), want: "a " + marker("github_token"), types: one},
			posCase{in: "a " + gh("ghr_"), want: "a " + marker("github_token"), types: one},
			posCase{
				in:    "pat github_" + "pat_" + fixedTok(50, fixedAlnum+"_") + " end",
				want:  "pat " + marker("github_token") + " end",
				types: one,
			}),
		neg: []string{
			"ghp_" + fixedTok(10, fixedAlnum),
			"ghp_" + fixedTok(27, fixedAlnum),
			"ghx_" + fixedTok(27, fixedAlnum),
			"xghp_" + fixedTok(26, fixedAlnum),
		},
	})

	register("gitlab_token", typeCases{
		pos: append(contextCases("glpat-"+fixedTok(24, fixedURLSafe), "gitlab_token"),
			posCase{
				in:    "ci glpat-" + fixedTok(20, fixedURLSafe) + " end",
				want:  "ci " + marker("gitlab_token") + " end",
				types: map[string]int{"gitlab_token": 1},
			}),
		neg: []string{
			"glpat-" + fixedTok(10, fixedAlnum),
			"xglpat-" + fixedTok(20, fixedAlnum),
			"glpat_" + fixedTok(20, fixedAlnum),
			"a glpat- prefix alone",
		},
	})
}

// registerFixedTokens registers the types with an exact length: aws_key, telegram_token.
func registerFixedTokens() {
	awsKey := func() string { return "AKI" + "A" + fixedTok(16, fixedUpper) }
	k1, k2 := awsKey(), awsKey()
	register("aws_key", typeCases{
		pos: append(contextCases(awsKey(), "aws_key"),
			// Two keys split by one comma: both must be found (research R5 note).
			posCase{
				in:    k1 + "," + k2,
				want:  marker("aws_key") + "," + marker("aws_key"),
				types: map[string]int{"aws_key": 2},
			}),
		neg: []string{
			"AKI" + "A" + fixedTok(15, fixedUpper),
			"AKI" + "A" + fixedTok(17, fixedUpper),
			"x" + "AKI" + "A" + fixedTok(16, fixedUpper),
			"AKI" + "A" + strings.ToLower(fixedTok(16, fixedUpper)),
		},
	})

	tg := func(idLen int) string {
		return fixedTok(idLen, fixedDigits) + ":" + fixedTok(35, fixedURLSafe)
	}
	one := map[string]int{"telegram_token": 1}
	register("telegram_token", typeCases{
		pos: append(contextCases(tg(9), "telegram_token"),
			posCase{in: "bot " + tg(8) + " end", want: "bot " + marker("telegram_token") + " end", types: one},
			posCase{in: "bot " + tg(10) + " end", want: "bot " + marker("telegram_token") + " end", types: one}),
		neg: []string{
			"12345678:word",
			fixedTok(9, fixedDigits) + ":" + lowEntropy(34),
			fixedTok(9, fixedDigits) + ":" + lowEntropy(36),
			fixedTok(7, fixedDigits) + ":" + lowEntropy(35),
		},
	})
}

// registerFixedStructured registers the types with a structure: jwt and private_key.
func registerFixedStructured() {
	jwt := func() string {
		return "eyJ" + fixedTok(20, fixedURLSafe) + ".eyJ" + fixedTok(30, fixedURLSafe) + "." + fixedTok(40, fixedURLSafe)
	}
	register("jwt", typeCases{
		pos: append(contextCases(jwt(), "jwt"),
			posCase{in: "jwt=" + jwt() + ";", want: "jwt=" + marker("jwt") + ";", types: map[string]int{"jwt": 1}}),
		neg: []string{
			"eyJ" + fixedTok(10, fixedAlnum) + ".eyJ" + fixedTok(10, fixedAlnum),
			"eyJ" + fixedTok(7, fixedAlnum) + "." + fixedTok(7, fixedAlnum) + "." + fixedTok(7, fixedAlnum),
			"x" + "eyJ" + fixedTok(7, fixedAlnum) + ".eyJ" + fixedTok(7, fixedAlnum) + "." + fixedTok(7, fixedAlnum),
		},
	})

	block := func(kind, nl string) posCase {
		return posCase{
			in:    "before" + nl + pemBlock(kind, nl, true) + nl + "after",
			want:  "before" + nl + marker("private_key") + nl + "after",
			types: map[string]int{"private_key": 1},
		}
	}
	// A truncated block (no END line) is masked to the end of the text.
	truncated := func(kind, nl string) posCase {
		return posCase{
			in:    "head" + nl + pemBlock(kind, nl, false),
			want:  "head" + nl + marker("private_key"),
			types: map[string]int{"private_key": 1},
		}
	}
	two := pemBlock("RSA ", "\n", true) + "\nmiddle\n" + pemBlock("EC ", "\n", true)
	register("private_key", typeCases{
		pos: []posCase{
			block("RSA ", "\n"),
			block("EC ", "\r\n"),
			block("OPENSSH ", "\n"),
			block("", "\r\n"),
			block("RSA ", "\r\n"),
			truncated("RSA ", "\n"),
			truncated("", "\r\n"),
			{
				in:    two,
				want:  marker("private_key") + "\nmiddle\n" + marker("private_key"),
				types: map[string]int{"private_key": 2},
			},
		},
		neg: []string{
			// A PUBLIC KEY block stays.
			"-----BEGIN PUBLIC KEY-----\n" + fixedTok(24, fixedAlnum) + "\n-----END PUBLIC KEY-----",
			"-----BEGIN CERTIFICATE-----\n" + fixedTok(24, fixedAlnum) + "\n-----END CERTIFICATE-----",
			"-----BEGIN PRIVATE KEY header without closing dashes",
			"a private key is a secret",
		},
	})
}

// TestFixed runs the table cases of the fixed-format types.
func TestFixed(t *testing.T) {
	for _, name := range []string{
		"private_key", "jwt", "anthropic_key", "openai_key",
		"github_token", "gitlab_token", "aws_key", "telegram_token",
	} {
		t.Run(name, func(t *testing.T) {
			runTypeCases(t, name)
		})
	}
}

// TestFixedMixed checks US1 scenario 2: one text with 4 types gives the right counts.
func TestFixedMixed(t *testing.T) {
	ant := "sk-" + "ant-" + fixedTok(30, fixedURLSafe)
	gh := "ghp_" + fixedTok(36, fixedAlnum)
	aws := "AKI" + "A" + fixedTok(16, fixedUpper)
	jwt := "eyJ" + fixedTok(20, fixedURLSafe) + ".eyJ" + fixedTok(30, fixedURLSafe) + "." + fixedTok(40, fixedURLSafe)

	in := "first " + ant + "\nsecond " + gh + " and " + aws + "\nthird " + jwt + "\nplain tail\n"
	want := "first " + marker("anthropic_key") + "\nsecond " + marker("github_token") +
		" and " + marker("aws_key") + "\nthird " + marker("jwt") + "\nplain tail\n"

	got := redact.Redact(in)
	if got.Text != want {
		t.Errorf("Text = %q, want %q", got.Text, want)
	}
	if got.Total != 4 {
		t.Errorf("Total = %d, want 4", got.Total)
	}
	wantTypes := map[string]int{"anthropic_key": 1, "github_token": 1, "aws_key": 1, "jwt": 1}
	if len(got.ByType) != len(wantTypes) {
		t.Fatalf("ByType = %v, want %v", got.ByType, wantTypes)
	}
	for k, v := range wantTypes {
		if got.ByType[k] != v {
			t.Errorf("ByType[%s] = %d, want %d", k, got.ByType[k], v)
		}
	}
}
