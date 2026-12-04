package gateway

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"testing"

	"skalet.app/skalet/internal/paths"
)

func TestAnMCPServerThatAsksForASignInGetsOneAsARegisteredClient(t *testing.T) {
	o := newOAuthMCP(t)
	account := paths.Account(t.TempDir())
	s, e := o.added(t, account)
	if e.SignIn == nil || e.HasSignIn || len(e.Tools) != 0 || e.Fingerprint != "" || e.SignIn.RedirectHost != "127.0.0.1" {
		t.Fatal("not added to sign in first", e)
	}
	if err := o.call(t, s); !errors.Is(err, ErrUnavailable) {
		t.Fatal("a tool before a sign-in", err)
	}
	e = s.List(false)[0]
	q := o.signIn(t, s, e.Revision)
	tokens, registrations, _, _ := o.sent()
	if len(registrations) != 1 || registrations[0]["client_name"] != "Skalet" || registrations[0]["token_endpoint_auth_method"] != "none" ||
		fmt.Sprint(registrations[0]["redirect_uris"]) != "["+launcherCallback+"]" || len(tokens) != 0 {
		t.Fatal("not registered as a public client for its redirect, at the authorization server's own endpoint", registrations)
	}
	if q.Get("client_id") != "dyn-1" || q.Get("redirect_uri") != launcherCallback || q.Get("resource") != o.mcp.URL+"/mcp" || q.Get("scope") != "files:read offline_access" ||
		q.Get("code_challenge_method") != "S256" || len(q.Get("code_challenge")) != 43 || q.Get("response_type") != "code" || len(q.Get("state")) < 26 {
		t.Fatal("not a code sign-in with PKCE, for the server's resource and the scopes its 401 named", q)
	}
	if w := back(t, s, "state="+q.Get("state")+"&code=code-1&iss="+url.QueryEscape(o.issuer)); w.Code != 200 || !strings.Contains(w.Body.String(), "Signed in.") {
		t.Fatal("not signed in", w.Code, w.Body.String())
	}
	tokens, _, _, _ = o.sent()
	if len(tokens) != 1 || tokens[0].Get("client_id") != "dyn-1" || tokens[0].Get("authorization") != "" || tokens[0].Get("client_secret") != "" {
		t.Fatal("the code wasn't exchanged as the public client", tokens)
	}
	signed := s.List(false)[0]
	listed, _ := json.Marshal(signed)
	for _, secret := range []string{"access-1", "refresh-1", "dyn-1"} {
		if strings.Contains(string(listed), secret) {
			t.Fatal("the sign-in shows", secret, string(listed))
		}
	}
	if !signed.HasSignIn || signed.Enabled || len(signed.Tools) != 1 || signed.Tools[0].Name != "files" || signed.Revision == e.Revision {
		t.Fatal("its tools weren't listed for the owner to review", signed)
	}
	if err := o.call(t, s); err != nil {
		t.Fatal(err)
	}
	again, err := Open(account, TransportRequest)
	if err != nil {
		t.Fatal("the sign-in wasn't kept as Skalet reads it", err)
	}
	defer again.Close()
	if err := o.call(t, again); err != nil {
		t.Fatal(err)
	}
	if _, _, _, calls := o.sent(); fmt.Sprint(calls) != "[Bearer access-1 Bearer access-1]" {
		t.Fatal("calls didn't carry the token", calls)
	}
	o.signIn(t, s, s.List(false)[0].Revision)
	if _, registrations, _, _ := o.sent(); len(registrations) != 1 {
		t.Fatal("registered again for the same redirect")
	}
}

func TestAnMCPSignInIsRefreshedThenGivenUpAndRevoked(t *testing.T) {
	o := newOAuthMCP(t)
	s, e := o.added(t, paths.Account(t.TempDir()))
	o.signedIn(t, s, e.Revision)
	lapseMCP(s)
	if err := o.call(t, s); err != nil {
		t.Fatal(err)
	}
	tokens, _, _, calls := o.sent()
	if len(tokens) != 2 || tokens[1].Get("grant_type") != "refresh_token" || tokens[1].Get("refresh_token") != "refresh-1" || tokens[1].Get("resource") != o.resource ||
		calls[0] != "Bearer access-2" {
		t.Fatal("a lapsing token wasn't refreshed for its resource first", tokens, calls)
	}
	o.set(func(o *oauthMCP) { o.refuse = true })
	if err := o.call(t, s); !errors.Is(err, errNotSent) || !strings.Contains(err.Error(), "sign in again") {
		t.Fatal("a call the server refused after a refresh didn't ask for a sign-in", err)
	}
	if tokens, _, _, _ = o.sent(); len(tokens) != 3 || tokens[2].Get("refresh_token") != "refresh-2" || s.List(false)[0].HasSignIn {
		t.Fatal("the refresh token that came in place of the one sent wasn't kept, or the sign-in wasn't given up", tokens)
	}
	o.set(func(o *oauthMCP) { o.refuse = false })
	o.signedIn(t, s, s.List(false)[0].Revision)
	lapseMCP(s)
	o.set(func(o *oauthMCP) { o.refresh = "" })
	if err := o.call(t, s); !errors.Is(err, errNotSent) || !strings.Contains(err.Error(), "sign in again") || s.List(false)[0].HasSignIn {
		t.Fatal("a refresh the provider refused didn't ask for a sign-in", err)
	}
	signed := o.signedIn(t, s, s.List(false)[0].Revision)
	if err := s.SignOut(t.Context(), "files", signed.Revision); err != nil || s.List(false)[0].HasSignIn {
		t.Fatal("not signed out", err)
	}
	signed = o.signedIn(t, s, s.List(false)[0].Revision)
	if err := s.Remove(t.Context(), "files", signed.Revision); err != nil {
		t.Fatal(err)
	}
	if _, _, revoked, _ := o.sent(); fmt.Sprint(revoked) != "[refresh_token refresh-5 refresh_token refresh-6]" {
		t.Fatal("signing out and removing didn't revoke", revoked)
	}
}

func TestTheOwnersOwnClientSignsInAtLocalhost(t *testing.T) {
	o := newOAuthMCP(t)
	s, e := o.added(t, paths.Account(t.TempDir()))
	secret := "own-secret"
	if _, err := s.SetClient(t.Context(), "files", e.Revision, "own-id", &secret, "example.com"); err == nil {
		t.Fatal("took a redirect host of its own")
	}
	e, err := s.SetClient(t.Context(), "files", e.Revision, "own-id", &secret, "localhost")
	listed, _ := json.Marshal(s.List(false))
	if err != nil || e.SignIn.ClientID != "own-id" || !e.SignIn.HasSecret || e.SignIn.RedirectHost != "localhost" || strings.Contains(string(listed), "own-secret") {
		t.Fatal("the owner's client isn't kept as it should", string(listed), err)
	}
	o.set(func(o *oauthMCP) { o.client = [2]string{"own-id", "own-secret"} })
	q := o.signIn(t, s, e.Revision)
	if q.Get("client_id") != "own-id" || q.Get("redirect_uri") != "http://localhost:4100/api/connector-signed-in" {
		t.Fatal("not the owner's client at localhost", q)
	}
	if w := back(t, s, "state="+q.Get("state")+"&code=code-1"); w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	tokens, registrations, _, _ := o.sent()
	if len(registrations) != 0 || tokens[0].Get("authorization") != basic("own-id", "own-secret") || tokens[0].Get("client_secret") != "" {
		t.Fatal("the owner's client didn't send its secret as HTTP Basic, or Skalet registered one", tokens, registrations)
	}
	signed := s.List(false)[0]
	if e, err = s.SetClient(t.Context(), "files", signed.Revision, "own-id", nil, "127.0.0.1"); err != nil || !e.HasSignIn || !e.SignIn.HasSecret {
		t.Fatal("another redirect host ended the sign-in, or lost the secret", err)
	}
	if e, err = s.SetClient(t.Context(), "files", e.Revision, "other-id", nil, "127.0.0.1"); err != nil || e.HasSignIn || e.SignIn.HasSecret {
		t.Fatal("another client kept the sign-in, or the secret of the one before", err)
	}
	if _, _, revoked, _ := o.sent(); len(revoked) != 1 {
		t.Fatal("the sign-in of the client before wasn't revoked", revoked)
	}
	o.set(func(o *oauthMCP) {
		o.metadata = map[string]any{"token_endpoint_auth_methods_supported": []string{"client_secret_post"}}
		o.client = [2]string{"other-id", "other-secret"}
	})
	secret = "other-secret"
	e, _ = s.SetClient(t.Context(), "files", e.Revision, "other-id", &secret, "127.0.0.1")
	o.signedIn(t, s, e.Revision)
	if tokens, _, _, _ = o.sent(); tokens[1].Get("client_secret") != "other-secret" || tokens[1].Get("authorization") != "" {
		t.Fatal("a secret the token endpoint takes in its form alone went otherwise", tokens[1])
	}
}

func TestARegisteredClientsSecretIsSentAsTheServerSays(t *testing.T) {
	for method, sends := range map[string]string{"client_secret_post": "form", "client_secret_basic": "basic", "": "basic", "private_key_jwt": "nothing"} {
		t.Run(sends+method, func(t *testing.T) {
			o := newOAuthMCP(t)
			o.registration = map[string]any{"client_id": "dyn-2", "client_secret": "dyn-secret", "client_secret_expires_at": 0, "token_endpoint_auth_method": method}
			o.client = [2]string{"dyn-2", "dyn-secret"}
			s, e := o.added(t, paths.Account(t.TempDir()))
			if sends == "nothing" {
				if _, err := s.SignIn(t.Context(), "files", e.Revision, launcherCallback); err == nil || !strings.Contains(err.Error(), "secret") {
					t.Fatal("took a client that sends its secret in a way Skalet doesn't", err)
				}
				return
			}
			o.signedIn(t, s, e.Revision)
			tokens, _, _, _ := o.sent()
			viaForm, viaBasic := tokens[0].Get("client_secret") == "dyn-secret", tokens[0].Get("authorization") == basic("dyn-2", "dyn-secret")
			if viaForm != (sends == "form") || viaBasic != (sends == "basic") {
				t.Fatal("the registered secret didn't go as the server said", tokens[0])
			}
			if listed, _ := json.Marshal(s.List(false)); strings.Contains(string(listed), "dyn-secret") {
				t.Fatal("the registered secret shows")
			}
		})
	}
}

func TestTheSignInComesBackFromTheServerItWentTo(t *testing.T) {
	o := newOAuthMCP(t)
	o.metadata = map[string]any{"authorization_response_iss_parameter_supported": true}
	s, e := o.added(t, paths.Account(t.TempDir()))
	for _, iss := range []string{"", "&iss=" + url.QueryEscape(o.auth.URL+"/other")} {
		q := o.signIn(t, s, e.Revision)
		if w := back(t, s, "state="+q.Get("state")+"&code=code-1"+iss); w.Code != 400 {
			t.Fatal("took a sign-in that came back without its issuer", iss, w.Code)
		}
	}
	if tokens, _, _, _ := o.sent(); len(tokens) != 0 {
		t.Fatal("a code went to the token endpoint from a sign-in that came back from elsewhere")
	}
	e = o.signedIn(t, s, e.Revision)
	o.set(func(o *oauthMCP) { o.metadata = nil })
	q := o.signIn(t, s, e.Revision)
	if w := back(t, s, "state="+q.Get("state")+"&code=code-1&iss=other"); w.Code != 400 {
		t.Fatal("took an issuer named that isn't the server's", w.Code)
	}
	q = o.signIn(t, s, e.Revision)
	if w := back(t, s, "state="+q.Get("state")+"&code=code-1"); w.Code != 200 {
		t.Fatal("a server that says nothing of iss had to", w.Code, w.Body.String())
	}
}
