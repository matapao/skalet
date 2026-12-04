package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"skalet.app/skalet/schemas"
)

// The limits of finding how an MCP server signs in, each with its reason.
const (
	// metadataMax bounds a metadata document or a registration's answer: an authorization server's, OpenID's with its
	// lists of claims included, runs to a few KiB, well within 64 KiB.
	metadataMax = 64 << 10
	// challengeMax bounds the WWW-Authenticate of a 401 that Skalet reads: a few parameters, an address and scopes.
	challengeMax = 8 << 10
	// scopeMax bounds the scopes a sign-in asks for: a long list of them is a few hundred bytes, and they go in the
	// authorization page's address, which browsers and servers keep within 8 KiB.
	scopeMax = 4 << 10
	// discoveryTime bounds what a sign-in does before the owner's browser opens the provider's page: a 401, a few small
	// documents and a registration, each answered in a second or two.
	discoveryTime = 30 * time.Second
)

// scopes are OAuth scopes as a request names them (RFC 6749 section 3.3): tokens, one space between each.
var scopes = regexp.MustCompile(`^[\x21\x23-\x5b\x5d-\x7e]+( [\x21\x23-\x5b\x5d-\x7e]+)*$`)

// challenged is an MCP server's 401: it asks for a sign-in Skalet doesn't hold, or no longer takes the one it held.
// header is its WWW-Authenticate.
type challenged struct{ header string }

func (*challenged) Error() string { return "the MCP server asks for a sign-in" }

// authServer is an authorization server as its metadata describes it (RFC 8414), kept with the sign-in it gave.
type authServer struct {
	Issuer        string   `json:"issuer"`
	Authorization string   `json:"authorization_endpoint"`
	Token         string   `json:"token_endpoint"`
	Registration  string   `json:"registration_endpoint,omitempty"`
	Revocation    string   `json:"revocation_endpoint,omitempty"`
	Challenges    []string `json:"code_challenge_methods_supported,omitempty"`
	ResponseTypes []string `json:"response_types_supported,omitempty"`
	AuthMethods   []string `json:"token_endpoint_auth_methods_supported,omitempty"`
	IssParameter  bool     `json:"authorization_response_iss_parameter_supported,omitempty"`
}

// addresses are the server's addresses Skalet reaches, each one fixed.
func (a *authServer) addresses() []string {
	return []string{a.Issuer, a.Authorization, a.Token, a.Registration, a.Revocation}
}

// found is how an MCP server signs in: its authorization server, the resource a token is asked for (RFC 8707), and the
// scopes to ask for.
type found struct {
	server          *authServer
	resource, scope string
}

// discover finds how the MCP server at address signs in, as MCP's authorization (2025-11-25) describes it: its 401
// names its protected resource metadata, or that is at a well-known address (RFC 9728), and the metadata names its
// authorization server, whose own metadata (RFC 8414, or OpenID's) says the rest.
func (s *Store) discover(ctx context.Context, kind, address string) (*found, error) {
	_, err := s.send(ctx, Request{Action: "discover", Kind: kind, URL: address})
	if err == nil {
		return nil, errors.New("this MCP server takes calls without a sign-in now: add it again")
	}
	asked, ok := errors.AsType[*challenged](err)
	if !ok {
		return nil, errors.New("the MCP server could not be reached")
	}
	params := bearerParams(asked.header)
	server := fixed(address)
	if server == nil {
		return nil, ErrUnavailable
	}
	candidates := wellKnown(server, "oauth-protected-resource")
	if given := params["resource_metadata"]; given != "" {
		candidates = []string{given}
	}
	var resource struct {
		Resource string   `json:"resource"`
		Servers  []string `json:"authorization_servers"`
		Scopes   []string `json:"scopes_supported"`
	}
	if err := first(ctx, candidates, "connector-mcp-resource", &resource); err != nil {
		return nil, errors.New("the MCP server says nothing Skalet reads of how it signs in: " + err.Error())
	}
	if !serves(resource.Resource, server) {
		return nil, errors.New("the MCP server's sign-in is for another resource than this server")
	}
	scope := params["scope"]
	if scope == "" {
		scope = strings.Join(resource.Scopes, " ")
	}
	if scope != "" && (len(scope) > scopeMax || !scopes.MatchString(scope)) {
		return nil, errors.New("the MCP server asks for scopes Skalet can't ask for")
	}
	auth, err := authorization(ctx, resource.Servers[0])
	if err != nil {
		return nil, err
	}
	return &found{server: auth, resource: resource.Resource, scope: scope}, nil
}

// authorization is the authorization server issuer as its metadata describes it, from the first of its well-known
// addresses that has it, as MCP's authorization lists them: held to what a sign-in needs.
func authorization(ctx context.Context, issuer string) (*authServer, error) {
	u := fixed(issuer)
	if u == nil {
		return nil, errors.New("the MCP server's authorization server is not one Skalet reaches")
	}
	candidates := []string{wellKnown(u, "oauth-authorization-server")[0], wellKnown(u, "openid-configuration")[0]}
	if path := strings.TrimSuffix(u.EscapedPath(), "/"); path != "" {
		candidates = append(candidates, u.Scheme+"://"+u.Host+path+"/.well-known/openid-configuration")
	}
	var a authServer
	if err := first(ctx, candidates, "connector-mcp-server", &a); err != nil {
		return nil, errors.New("the authorization server says nothing Skalet reads of itself: " + err.Error())
	}
	switch {
	case a.Issuer != issuer:
		return nil, errors.New("the authorization server's metadata is another issuer's")
	case !slices.Contains(a.Challenges, "S256"):
		return nil, errors.New("the authorization server doesn't take PKCE's S256, which Skalet's sign-in needs")
	case a.ResponseTypes != nil && !slices.Contains(a.ResponseTypes, "code"):
		return nil, errors.New("the authorization server signs in with no code, which Skalet's sign-in needs")
	}
	for _, address := range a.addresses() {
		if address != "" && fixed(address) == nil {
			return nil, errors.New("the authorization server's addresses are HTTPS, or HTTP to this computer, without a query")
		}
	}
	return &a, nil
}

// wellKnown are the addresses of a well-known document of u's: with u's path after it (RFC 9728 and RFC 8414 put it
// there), then at the root.
func wellKnown(u *url.URL, name string) []string {
	root := u.Scheme + "://" + u.Host + "/.well-known/" + name
	if path := strings.TrimSuffix(u.EscapedPath(), "/"); path != "" {
		return []string{root + path, root}
	}
	return []string{root}
}

// first reads the first of the addresses that has a document, held to schema, into v. An address that answers
// anything but 200 has none (its redirects aren't followed); one that answers 200 has its document, or the sign-in fails.
func first(ctx context.Context, addresses []string, schema string, v any) error {
	for _, address := range addresses {
		if fixed(address) == nil {
			return errors.New("its address is not one Skalet reaches")
		}
		r, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
		if err != nil {
			return err
		}
		r.Header.Set("Accept", "application/json")
		r.Header.Set("MCP-Protocol-Version", "2025-11-25")
		reply, err := tokenHTTP.Do(r) // #nosec G704 -- a fixed address the MCP server or its metadata gave, redirects refused
		if err != nil {
			return errors.New("it could not be reached")
		}
		body, err := io.ReadAll(io.LimitReader(reply.Body, metadataMax+1))
		_ = reply.Body.Close()
		if reply.StatusCode != http.StatusOK {
			continue
		}
		if err != nil || len(body) > metadataMax {
			return errors.New("its metadata is too large")
		}
		if _, err := schemas.Parse(schema, body); err != nil {
			return err
		}
		return json.Unmarshal(body, v)
	}
	return errors.New("no metadata was found")
}

// serves is whether a protected resource is the MCP server at u (RFC 9728 section 3.3): its origin, and its path or
// one the server's is under, as MCP's own clients take it.
func serves(resource string, u *url.URL) bool {
	r := fixed(resource)
	if r == nil || u == nil || origin(r) != origin(u) {
		return false
	}
	own, server := strings.TrimSuffix(r.EscapedPath(), "/"), strings.TrimSuffix(u.EscapedPath(), "/")
	return own == server || strings.HasPrefix(server, own+"/")
}

// origin is an address's scheme and host, in lower case and without its scheme's default port.
func origin(u *url.URL) string {
	scheme, host := strings.ToLower(u.Scheme), strings.ToLower(u.Host)
	host = strings.TrimSuffix(host, map[string]string{"https": ":443", "http": ":80"}[scheme])
	return scheme + "://" + host
}

// bearerParams are the parameters of a WWW-Authenticate's first Bearer challenge (RFC 9110 section 11.6.1, RFC 6750
// section 3), names in lower case: none when it has no Bearer challenge, or is past challengeMax.
func bearerParams(header string) map[string]string {
	params := map[string]string{}
	if len(header) > challengeMax {
		return params
	}
	scheme, done := "", false
	for rest := header; ; {
		rest = strings.TrimLeft(rest, " \t,")
		end := strings.IndexFunc(rest, func(r rune) bool { return r <= ' ' || r >= 127 || strings.ContainsRune(`"(),/:;<=>?@[\]{}`, r) })
		if end < 0 {
			end = len(rest)
		}
		if end == 0 {
			return params
		}
		name := rest[:end]
		rest = strings.TrimLeft(rest[end:], " \t")
		if !strings.HasPrefix(rest, "=") {
			done = done || strings.EqualFold(scheme, "bearer")
			scheme = name
			continue
		}
		value := ""
		if value, rest = paramValue(strings.TrimLeft(rest[1:], " \t")); rest == "\x00" {
			return params
		}
		if strings.EqualFold(scheme, "bearer") && !done {
			params[strings.ToLower(name)] = value
		}
	}
}

// paramValue reads an auth parameter's value, a token or a quoted string, and answers the rest after it: "\x00" when
// a quoted string doesn't end.
func paramValue(text string) (string, string) {
	if !strings.HasPrefix(text, `"`) {
		end := strings.IndexAny(text, ", \t")
		if end < 0 {
			end = len(text)
		}
		return text[:end], text[end:]
	}
	var value strings.Builder
	for i := 1; i < len(text); i++ {
		switch text[i] {
		case '\\':
			if i++; i < len(text) {
				value.WriteByte(text[i])
			}
		case '"':
			return value.String(), text[i+1:]
		default:
			value.WriteByte(text[i])
		}
	}
	return "", "\x00"
}
