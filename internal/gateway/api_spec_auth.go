package gateway

import (
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
)

// skaletPorts are the ports Skalet keeps for itself (the launcher, the door and the apps' fronts): a provider's sign-in
// listener (redirectPort) takes none of them.
const skaletPortsFrom, skaletPortsTo = 4100, 4999

// apiAuth is how an api connector's calls carry a credential, and how Skalet gets it.
type apiAuth struct {
	Header           string            `json:"header"`
	Prefix           string            `json:"prefix"`
	BasicUser        string            `json:"basicUser"`
	Value            string            `json:"value"`
	Grant            string            `json:"grant"`
	AuthorizationURL string            `json:"authorizationUrl"`
	TokenURL         string            `json:"tokenUrl"`
	RevocationURL    string            `json:"revocationUrl"`
	Scopes           []string          `json:"scopes"`
	ClientID         string            `json:"clientId"`
	ClientSecret     string            `json:"clientSecret"`
	AuthParams       map[string]string `json:"authParams"`
	TokenParams      map[string]string `json:"tokenParams"`
	TokenHeaders     map[string]string `json:"tokenHeaders"`
	TokenAuth        string            `json:"tokenAuth"`
	RefreshToken     string            `json:"refreshToken"`
	TokenBody        map[string]string `json:"tokenBody"`
	TokenField       string            `json:"tokenField"`
	TokenUntil       string            `json:"tokenUntil"`
	TokenTTL         int               `json:"tokenTtl"`
	RedirectPort     int               `json:"redirectPort"`
	// RedirectHost is the host name of the redirect a provider with its own port wants: 127.0.0.1, or localhost.
	RedirectHost string `json:"redirectHost"`
	// ClientPage is where the owner makes their own client at the provider, which Settings link to.
	ClientPage string `json:"clientPage"`
}

func (a *apiAuth) check(s *apiSpec) error {
	if (a.Value == "") == (a.Grant == "") {
		return errors.New("auth gives a value or a grant")
	}
	if a.BasicUser != "" && (a.Header != "" || a.Prefix != "") {
		return errors.New("auth sends HTTP Basic or a header of its own, not both")
	}
	templates := []string{a.Value, a.ClientID}
	for _, set := range []map[string]string{a.AuthParams, a.TokenParams, a.TokenHeaders, a.TokenBody} {
		templates = append(templates, slices.Collect(maps.Values(set))...)
	}
	for _, t := range templates {
		for _, m := range placeholder.FindAllStringSubmatch(t, -1) {
			if s.input(m[1]) == nil {
				return fmt.Errorf("auth: {%s} names no input", m[1])
			}
		}
	}
	for _, name := range []string{a.ClientSecret, a.RefreshToken} {
		if in := s.input(name); name != "" && (in == nil || !in.Secret) {
			return fmt.Errorf("auth: %s names a secret input", name)
		}
	}
	for _, address := range []string{a.AuthorizationURL, a.TokenURL, a.RevocationURL, a.ClientPage} {
		if address != "" && fixed(address) == nil {
			return errors.New("auth: its addresses are HTTPS, or HTTP to this computer, without a query")
		}
	}
	for name := range a.TokenHeaders {
		if reservedHeader(name, nil) {
			return fmt.Errorf("auth: tokenHeaders can't set %s", name)
		}
	}
	needs := map[string]bool{
		"client":  a.TokenURL != "" && a.ClientID != "",
		"refresh": a.TokenURL != "" && a.RefreshToken != "",
		"login":   a.TokenURL != "" && len(a.TokenBody) > 0 && a.TokenField != "" && a.TokenBody[a.TokenUntil] == "",
		"code":    a.TokenURL != "" && a.AuthorizationURL != "" && a.ClientID != "",
	}
	if a.Grant != "" && !needs[a.Grant] {
		return fmt.Errorf("auth: grant %s needs its addresses and fields", a.Grant)
	}
	if a.RedirectPort != 0 && (a.Grant != "code" || a.RedirectPort >= skaletPortsFrom && a.RedirectPort <= skaletPortsTo) {
		return fmt.Errorf("auth: redirectPort is for grant code, outside Skalet's ports %d-%d", skaletPortsFrom, skaletPortsTo)
	}
	if a.RedirectHost != "" && a.RedirectPort == 0 {
		return errors.New("auth: redirectHost goes with redirectPort")
	}
	return nil
}

// redirect is where a provider with a loopback port of its own sends the owner's browser back: its host name, and the
// addresses its listener answers on, all on its port.
func (a *apiAuth) redirect() (string, []string) {
	if a.RedirectHost == "localhost" {
		return "localhost", []string{"127.0.0.1", "::1"}
	}
	return "127.0.0.1", []string{"127.0.0.1"}
}

// reservedHeader reports a header no parameter sets: one a credential, cookie or the connection travels in, or that
// Skalet sets itself, or the auth's own.
func reservedHeader(name string, auth *apiAuth) bool {
	name = http.CanonicalHeaderKey(name)
	reserved := []string{"Authorization", "Proxy-Authorization", "Cookie", "Host", "Content-Length", "Content-Type",
		"Transfer-Encoding", "Connection", "Keep-Alive", "Te", "Trailer", "Upgrade", "Expect"}
	if auth != nil {
		reserved = append(reserved, http.CanonicalHeaderKey(auth.header()))
	}
	return slices.Contains(reserved, name) || strings.HasPrefix(name, "Proxy-") || strings.HasPrefix(name, "Sec-")
}

func (a *apiAuth) header() string {
	if a.BasicUser != "" || a.Header == "" {
		return "Authorization"
	}
	return a.Header
}

func (a *apiAuth) prefix() string {
	if a.Prefix == "" && http.CanonicalHeaderKey(a.header()) == "Authorization" {
		return "Bearer "
	}
	return a.Prefix
}
