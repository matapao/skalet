// Package owner tells the owner from anyone else on this computer while Skalet runs as its own user. Loopback is open
// to every local user, so the owner's surfaces then ask for the owner's token: skalet system install makes it, puts
// it in the installing person's own account folder (TokenFile, theirs alone), and gives Skalet only its SHA-256
// (HashFile). The skalet command and skalet mcp send it in Header; Skalet compares its hash
// in constant time. A Skalet run as the person (--as-me) asks for none: the person and Skalet are the same user then.
//
// The token goes only to a Skalet that has just proven it holds the token's hash (Client): a stale announcement or a
// loopback port another program took since would otherwise be handed the owner's credential. The client sends a new
// nonce to ProofPath, which asks for no token; Skalet answers with an HMAC of the nonce and its own launcher's port,
// keyed by the hash it holds (Gate.Prove); the client, which hashes its own token, checks it, and only then sends the
// token. The port in it keeps a program on another port from passing the real Skalet's answer along as its own.
package owner

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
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
	// ProofPath is where a Skalet proves it holds the token's hash, before anyone sends it the token: GET with a nonce,
	// asking for no token itself.
	ProofPath = "/api/owner/proof"
)

// nonceChars is a proof's nonce: 32 random bytes in hex, new for each proof, so no answer serves twice.
const nonceChars = 64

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

// Equal compares two credentials in constant time, so how much of one matched shows in no timing; an empty one
// equals nothing.
func Equal(a, b string) bool {
	return a != "" && b != "" && subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

// Prove is the proof of holding the hash, for a nonce and the launcher's own port: hex of HMAC-SHA256 keyed by the hash.
// "" for a nonce that isn't one (64 hex characters).
func (g *Gate) Prove(nonce string, port int) string {
	if g == nil || !isNonce(nonce) {
		return ""
	}
	return proof(g.hash[:], nonce, port)
}

// Proven is whether answer proves, for nonce and port, that whoever made it holds the hash of token: what a client
// checks before it sends the token. Compared in constant time.
func Proven(token, nonce string, port int, answer string) bool {
	if token == "" || !isNonce(nonce) {
		return false
	}
	sum := sha256.Sum256([]byte(token))
	want := proof(sum[:], nonce, port)
	return subtle.ConstantTimeCompare([]byte(want), []byte(answer)) == 1
}

// NewNonce is a new nonce for one proof.
func NewNonce() (string, error) {
	random := make([]byte, nonceChars/2)
	if _, err := rand.Read(random); err != nil {
		return "", err
	}
	return hex.EncodeToString(random), nil
}

func proof(key []byte, nonce string, port int) string {
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write([]byte("skalet owner proof\x00" + nonce + "\x00" + strconv.Itoa(port)))
	return hex.EncodeToString(mac.Sum(nil))
}

func isNonce(nonce string) bool {
	if len(nonce) != nonceChars {
		return false
	}
	_, err := hex.DecodeString(nonce)
	return err == nil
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
