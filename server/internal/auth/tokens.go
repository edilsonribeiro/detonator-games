package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"strings"
)

// codeAlphabet has 32 symbols and leaves out the ones people mix up (0/O, 1/I).
const codeAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"

// NewToken returns a 256-bit random token for sessions and devices.
func NewToken() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic(err) // no randomness: nothing safe can be done
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

// HashToken is what gets stored instead of a token or code: a database leak does not leak credentials.
// Tokens are random, so a fast hash is enough (unlike passwords).
func HashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// SameHash compares two HashToken results in constant time.
func SameHash(a, b string) bool {
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

func randomCode(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	for i := range b {
		b[i] = codeAlphabet[b[i]&31] // 256 is a multiple of 32: no bias
	}
	return string(b)
}

// NewPairingCode returns the short code a person types on the handheld (40 bits; short-lived and rate-limited).
func NewPairingCode() string { return randomCode(8) }

// NewRecoveryCode returns the code shown once at sign-up, the only way to reset a forgotten password (100 bits).
func NewRecoveryCode() string {
	c := randomCode(20)
	return c[:5] + "-" + c[5:10] + "-" + c[10:15] + "-" + c[15:]
}

// NormalizeCode undoes what people do when typing a code: lower case, spaces and dashes.
func NormalizeCode(s string) string {
	s = strings.ToUpper(s)
	return strings.NewReplacer(" ", "", "-", "").Replace(s)
}
