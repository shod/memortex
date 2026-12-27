package outcome

import (
	"encoding/binary"
	"encoding/json"
	"math/rand/v2"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// Alphabets for fake secrets. Every secret is built at run time from parts and
// never written as one literal, so the secret scanner stays quiet.
const (
	secAlnum   = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	secURLSafe = secAlnum + "_-"
	secUpper   = "ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	secDigits  = "0123456789"
	secBase64  = secAlnum + "+/"
)

// secretKinds lists the placeholder kinds of testdata/secrets.json.
//
// @created-by T029
var secretKinds = []string{
	"anthropic_key", "openai_key", "github_token", "gitlab_token",
	"aws_key", "telegram_token", "jwt", "private_key",
}

// placeholderRe matches a {{SECRET:kind}} placeholder.
var placeholderRe = regexp.MustCompile(`\{\{SECRET:([a-z0-9_]+)\}\}`)

// secTok returns a deterministic token of n characters. The same seed gives the same token.
func secTok(seed uint64, n int, alphabet string) string {
	var key [32]byte
	binary.LittleEndian.PutUint64(key[:8], seed)
	rng := rand.New(rand.NewChaCha8(key))
	chars := []rune(alphabet)
	var b strings.Builder
	for range n {
		b.WriteRune(chars[rng.IntN(len(chars))])
	}
	return b.String()
}

// fakeSecret builds a fake secret of the given kind at run time. A different
// variant gives a different value of the same kind. It returns false for an unknown kind.
//
// @created-by T029
func fakeSecret(kind string, variant int) (string, bool) {
	// One seed range per kind and variant, so no two tokens are equal.
	base := uint64(variant)*1000 + 1
	for i, k := range secretKinds {
		if k == kind {
			base += uint64(i) * 10
		}
	}
	switch kind {
	case "anthropic_key":
		return "sk-" + "ant-" + secTok(base, 30, secURLSafe), true
	case "openai_key":
		return "sk-" + secTok(base, 32, secURLSafe), true
	case "github_token":
		return "ghp_" + secTok(base, 36, secAlnum), true
	case "gitlab_token":
		return "glpat-" + secTok(base, 24, secURLSafe), true
	case "aws_key":
		return "AKI" + "A" + secTok(base, 16, secUpper), true
	case "telegram_token":
		return secTok(base, 9, secDigits) + ":" + secTok(base+1, 35, secURLSafe), true
	case "jwt":
		return "eyJ" + secTok(base, 20, secURLSafe) + ".eyJ" + secTok(base+1, 30, secURLSafe) +
			"." + secTok(base+2, 40, secURLSafe), true
	case "private_key":
		return "-----BEGIN " + "RSA PRIVATE KEY-----\n" + secTok(base, 64, secBase64) + "\n" +
			secTok(base+1, 40, secBase64) + "\n-----END " + "RSA PRIVATE KEY-----", true
	}
	return "", false
}

// loadSecretsInput decodes testdata/secrets.json and expands every placeholder
// into a fake secret of the given variant. It returns the input and the raw secrets.
// An unknown placeholder kind fails the test.
//
// @created-by T029
func loadSecretsInput(t *testing.T, variant int) (Input, []string) {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", "secrets.json"))
	if err != nil {
		t.Fatalf("read secrets fixture: %v", err)
	}
	seen := map[string]bool{}
	var secrets []string
	expanded := placeholderRe.ReplaceAllStringFunc(string(raw), func(m string) string {
		kind := placeholderRe.FindStringSubmatch(m)[1]
		val, ok := fakeSecret(kind, variant)
		if !ok {
			t.Fatalf("unknown secret placeholder kind %q", kind)
		}
		if !seen[kind] {
			seen[kind] = true
			secrets = append(secrets, val)
		}
		// The value goes into a JSON string, so escape it.
		enc, err := json.Marshal(val)
		if err != nil {
			t.Fatalf("encode secret: %v", err)
		}
		return string(enc[1 : len(enc)-1])
	})
	var in Input
	if err := json.Unmarshal([]byte(expanded), &in); err != nil {
		t.Fatalf("decode secrets fixture: %v", err)
	}
	return in, secrets
}

// textFields returns every free-text field of the outcome with its name.
//
// @created-by T029
func textFields(in Input) map[string]string {
	out := map[string]string{"summary": in.Summary}
	for i, d := range in.Decisions {
		out["decisions["+strconv.Itoa(i)+"].text"] = d.Text
		out["decisions["+strconv.Itoa(i)+"].reason"] = d.Reason
	}
	for i, r := range in.Rejected {
		out["rejected["+strconv.Itoa(i)+"].option"] = r.Option
		out["rejected["+strconv.Itoa(i)+"].reason"] = r.Reason
	}
	for i, p := range in.Problems {
		out["problems["+strconv.Itoa(i)+"].problem"] = p.Problem
		out["problems["+strconv.Itoa(i)+"].fix"] = p.Fix
	}
	return out
}
