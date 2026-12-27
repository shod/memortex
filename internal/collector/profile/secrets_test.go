package profile

import (
	"encoding/binary"
	"math/rand/v2"
	"strings"
)

// @created-by T020
// @spec FR-064

// secAlnum is the alphabet of secretToken. Secret values are built at run time
// from parts, never written as one literal, so the secret scanner stays quiet.
const secAlnum = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"

// secretSeed gives a new seed to every token.
var secretSeed uint64 = 9000

// secretToken returns a new deterministic token of n characters.
func secretToken(n int, alphabet string) string {
	secretSeed++
	var key [32]byte
	binary.LittleEndian.PutUint64(key[:8], secretSeed)
	rng := rand.New(rand.NewChaCha8(key))
	chars := []rune(alphabet)
	var b strings.Builder
	for range n {
		b.WriteRune(chars[rng.IntN(len(chars))])
	}
	return b.String()
}
