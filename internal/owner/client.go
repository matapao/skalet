package owner

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
)

// proofBytes bounds a proof's answer: its JSON is a boot id and 64 hex characters.
const proofBytes = 4096

// Proof is what ProofPath answers: the Skalet's boot, and its proof for the nonce asked.
type Proof struct {
	Boot  string `json:"boot"`
	Proof string `json:"proof"`
}

// Client calls a Skalet's owner surfaces for the person, as their skalet command and skalet mcp do. It never follows a
// redirect, and it sends the owner's token only to a Skalet that has just proven, for a new nonce and its own port,
// that it holds the token's hash (ProofPath): nothing else on a loopback port ever sees the token. Whatever can't prove
// it gets the request without the token, which a Skalet refuses: a program that took the port since, or a Skalet that
// holds another token's hash.
type Client struct {
	token string
	http  *http.Client
}

// NewClient is the person's client, with their token ("" for none).
func NewClient(token string) *Client {
	return &Client{
		token: token,
		// A redirect would carry the token's header to wherever it points: a credential-bearing client follows none.
		http: &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
	}
}

// Do sends r: with the owner's token when credential is set and the Skalet at r's origin proves, before this request,
// that it holds the token's hash. Discovery and health ask for no credential, and never send the token.
func (c *Client) Do(r *http.Request, credential bool) (*http.Response, error) {
	r.Header.Del(Header)
	if credential && c.token != "" && c.proves(r) {
		r.Header.Set(Header, c.token)
	}
	return c.http.Do(r) // #nosec G704 -- a Skalet's launcher on loopback, found by its claim or its announcement
}

// DoVerified sends a private owner payload only after this launcher proves its identity.
func (c *Client) DoVerified(r *http.Request) (*http.Response, error) {
	if c.token == "" || r.URL.Hostname() != "127.0.0.1" || !c.proves(r) {
		return nil, errors.New("this operation requires the verified dedicated Skalet service and its native owner token")
	}
	r.Header.Set(Header, c.token)
	return c.http.Do(r) // #nosec G704 -- local launcher authenticated by a fresh proof, redirects disabled.
}

// proves is whether the Skalet at r's origin holds the hash of the token: asked with a new nonce for every request
// that would carry the token, so an answer never serves twice and a program that took the port since can't pass.
func (c *Client) proves(r *http.Request) bool {
	port, err := strconv.Atoi(r.URL.Port())
	if err != nil || r.URL.Scheme != "http" {
		return false
	}
	nonce, err := NewNonce()
	if err != nil {
		return false
	}
	ask, err := http.NewRequestWithContext(r.Context(), http.MethodGet,
		"http://"+r.URL.Host+ProofPath+"?nonce="+nonce, http.NoBody) // #nosec G704 -- the same loopback origin as r
	if err != nil {
		return false
	}
	response, err := c.http.Do(ask) // #nosec G704 -- the same loopback origin as r, without the token
	if err != nil {
		return false
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode != http.StatusOK {
		return false
	}
	var answer Proof
	if json.NewDecoder(io.LimitReader(response.Body, proofBytes)).Decode(&answer) != nil {
		return false
	}
	return Proven(c.token, nonce, port, answer.Proof)
}
