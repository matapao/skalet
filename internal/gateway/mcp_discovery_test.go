package gateway

import (
	"fmt"
	"maps"
	"strings"
	"testing"

	"skalet.app/skalet/internal/paths"
)

func TestASignInFindsItsServerWhereverMCPSaysItMayBe(t *testing.T) {
	for name, change := range map[string]func(o *oauthMCP){
		"named by its 401": func(*oauthMCP) {},
		"at its path":      func(o *oauthMCP) { o.challenge = `Bearer realm="files", scope="files:read"` },
		"at the root": func(o *oauthMCP) {
			o.challenge, o.resourceAt = `Bearer`, "/.well-known/oauth-protected-resource"
		},
		"a resource the server is under": func(o *oauthMCP) { o.resource = o.mcp.URL },
		"an issuer's path after it": func(o *oauthMCP) {
			o.issuer, o.metadataAt = o.auth.URL+"/tenant", "/.well-known/oauth-authorization-server/tenant"
		},
		"OpenID's after it": func(o *oauthMCP) {
			o.issuer, o.metadataAt = o.auth.URL+"/tenant", "/.well-known/openid-configuration/tenant"
		},
		"OpenID's under the issuer": func(o *oauthMCP) {
			o.issuer, o.metadataAt = o.auth.URL+"/tenant", "/tenant/.well-known/openid-configuration"
		},
		"OpenID's at the root": func(o *oauthMCP) { o.metadataAt = "/.well-known/openid-configuration" },
	} {
		t.Run(name, func(t *testing.T) {
			o := newOAuthMCP(t)
			o.set(change)
			s, e := o.added(t, paths.Account(t.TempDir()))
			if signed := o.signedIn(t, s, e.Revision); !signed.HasSignIn || o.page.Get("resource") != o.resource {
				t.Fatal("not signed in for the resource the server named", o.page)
			}
		})
	}
}

func TestASignInIsHeldToWhatMCPsAuthorizationAsks(t *testing.T) {
	for name, c := range map[string]struct {
		change func(o *oauthMCP)
		says   string
	}{
		"another issuer":    {func(o *oauthMCP) { o.metadata = map[string]any{"issuer": o.auth.URL + "/other"} }, "another issuer"},
		"another server":    {func(o *oauthMCP) { o.resource = o.auth.URL + "/mcp" }, "another resource"},
		"another path":      {func(o *oauthMCP) { o.resource = o.mcp.URL + "/m" }, "another resource"},
		"no PKCE":           {func(o *oauthMCP) { o.metadata = map[string]any{"code_challenge_methods_supported": nil} }, "S256"},
		"PKCE without S256": {func(o *oauthMCP) { o.metadata = map[string]any{"code_challenge_methods_supported": []string{"plain"}} }, "S256"},
		"no code":           {func(o *oauthMCP) { o.metadata = map[string]any{"response_types_supported": []string{"token"}} }, "no code"},
		"an address out of reach": {func(o *oauthMCP) {
			o.metadata = map[string]any{"token_endpoint": strings.Replace(o.auth.URL, "127.0.0.1", "files.example", 1)}
		}, "HTTPS"},
		"a redirect":         {func(o *oauthMCP) { o.challenge = `Bearer resource_metadata="` + o.mcp.URL + `/moved"` }, "no metadata"},
		"no metadata at all": {func(o *oauthMCP) { o.challenge, o.resourceAt = `Bearer`, "/elsewhere" }, "no metadata"},
		"metadata Skalet can't read": {func(o *oauthMCP) {
			o.metadata = map[string]any{"code_challenge_methods_supported": "S256"}
		}, "says nothing Skalet reads"},
		"no registration":        {func(o *oauthMCP) { o.metadata = map[string]any{"registration_endpoint": nil} }, "make your own"},
		"scopes it can't ask":    {func(o *oauthMCP) { o.challenge = `Bearer scope="files\\read"` }, "scopes"},
		"a registration refused": {func(o *oauthMCP) { o.registration = map[string]any{"error": "invalid_client_metadata"} }, "registered no client"},
	} {
		t.Run(name, func(t *testing.T) {
			o := newOAuthMCP(t)
			o.set(c.change)
			s, e := o.added(t, paths.Account(t.TempDir()))
			if page, err := s.SignIn(t.Context(), "files", e.Revision, launcherCallback); err == nil || !strings.Contains(err.Error(), c.says) {
				t.Fatal("began a sign-in it should refuse", page, err)
			}
		})
	}
}

func TestAnMCPServerWithoutASignInWorksAsBefore(t *testing.T) {
	o := newOAuthMCP(t)
	o.open = true
	s, e := o.added(t, paths.Account(t.TempDir()))
	if e.SignIn != nil || len(e.Tools) != 1 {
		t.Fatal("a server that takes calls without a sign-in asks for one", e)
	}
	if err := o.call(t, s); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SignIn(t.Context(), "files", s.List(false)[0].Revision, launcherCallback); err == nil {
		t.Fatal("a sign-in began for a server without one")
	}
	if _, _, _, calls := o.sent(); fmt.Sprint(calls) != "[]" {
		t.Fatal("a call carried a credential", calls)
	}
	o.set(func(o *oauthMCP) { o.open = false })
	if _, err := s.Add(t.Context(), "", Definition{ID: "fixed", Kind: "http", URL: o.mcp.URL + "/mcp"}, "a-bearer-token"); err == nil || !strings.Contains(err.Error(), "refused the bearer token") {
		t.Fatal("a bearer token the server refused was taken", err)
	}
}

func TestTheParametersOfABearerChallenge(t *testing.T) {
	for header, want := range map[string]map[string]string{
		`Bearer resource_metadata="https://files.example/.well-known/oauth-protected-resource", scope="a b"`: {
			"resource_metadata": "https://files.example/.well-known/oauth-protected-resource", "scope": "a b"},
		`Basic realm="x", Bearer Scope=read, error="invalid_token", Bearer scope=other`: {"scope": "read", "error": "invalid_token"},
		`bearer realm="a \"quoted\" one",scope=x`:                                       {"realm": `a "quoted" one`, "scope": "x"},
		`Negotiate abc==, Bearer scope=x`:                                               {"scope": "x"},
		`Basic realm="x"`:                                                               {},
		`Bearer scope="never ends`:                                                      {},
		`Bearer scope=` + strings.Repeat("a", challengeMax):                             {},
	} {
		if got := bearerParams(header); !maps.Equal(got, want) {
			t.Error(header, got)
		}
	}
}
