// Package owner tells the owner from anyone else on this computer while Skalet runs as its own user. Loopback is open
// to every local user, so the owner's surfaces then ask for the owner's token: skalet system install makes it, puts
// it in the installing person's own account folder (TokenFile, theirs alone), and gives Skalet only its SHA-256
// (HashFile). The person's desktop app, the skalet command and skalet mcp send it in Header; Skalet compares its hash
// in constant time. A Skalet run as the person (--as-me) asks for none: the person and Skalet are the same user then.
package owner

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

const (
	// Header carries the token on every request to an owner surface. A front takes it off before a request reaches
	// an app (Strip): the token is Skalet's and the person's, never an app's.
	Header = "x-skalet-owner"
	// TokenFile is the token, in the person's account folder.
	TokenFile = "owner-token"
	// HashFile is its SHA-256 in hex, where Skalet's own user reads it.
	HashFile = "owner-token.sha256"
)

// tokenBytes is the token's randomness: 256 bits, so its hash says nothing of it and no one guesses it.
const tokenBytes = 32

// tokenChars bounds a token read from a file or a header: base64url of tokenBytes is 43 characters; anything far longer
// isn't one.
const tokenChars = 128

// NewToken is a new token and its hash, as HashFile holds it.
func NewToken() (token, hash string, err error) {
	random := make([]byte, tokenBytes)
	if _, err := rand.Read(random); err != nil {
		return "", "", err
	}
	token = base64.RawURLEncoding.EncodeToString(random)
	return token, HashOf(token), nil
}

// HashOf is a token's SHA-256 in hex.
func HashOf(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// Gate lets the owner's requests through: those that carry the token whose hash it holds. A nil Gate lets every
// request through: Skalet runs as the person.
type Gate struct{ hash [sha256.Size]byte }

// NewGate is the gate for a hash as HashFile holds it.
func NewGate(hash string) (*Gate, error) {
	raw, err := hex.DecodeString(strings.TrimSpace(hash))
	if err != nil || len(raw) != sha256.Size {
		return nil, errors.New("the owner's token's hash isn't a SHA-256 in hex")
	}
	g := &Gate{}
	copy(g.hash[:], raw)
	return g, nil
}

// LoadGate reads the hash at path.
func LoadGate(path string) (*Gate, error) {
	data, err := os.ReadFile(path) // #nosec G304 -- Skalet's own hash file, at the path of its layout
	if err != nil {
		return nil, err
	}
	return NewGate(string(data))
}

// Allows is whether r carries the owner's token. The hashes are compared in constant time: how long a refusal takes
// says nothing of the token.
func (g *Gate) Allows(r *http.Request) bool {
	if g == nil {
		return true
	}
	given := r.Header.Get(Header)
	if given == "" || len(given) > tokenChars {
		return false
	}
	sum := sha256.Sum256([]byte(given))
	return subtle.ConstantTimeCompare(sum[:], g.hash[:]) == 1
}

// Refuse answers a request without the token: 401, and nothing else.
func Refuse(w http.ResponseWriter) { w.WriteHeader(http.StatusUnauthorized) }

// Strip takes the token off a request's headers before they go anywhere else.
func Strip(h http.Header) { h.Del(Header) }

// ReadToken is the token in an account folder, or "" when there is none (Skalet doesn't run as its own user here, or
// wasn't installed by this person).
func ReadToken(account string) string {
	data, err := os.ReadFile(filepath.Join(account, TokenFile)) // #nosec G304 -- the person's own account folder
	if err != nil {
		return ""
	}
	token := strings.TrimSpace(string(data))
	if len(token) > tokenChars {
		return ""
	}
	return token
}
