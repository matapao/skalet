package gateway

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"skalet.app/skalet/internal/paths"
)

const launcherCallback = "http://127.0.0.1:4100/api/connector-signed-in"

// browserSignIn is a provider that signs the owner in with a code, which it exchanges once for the PKCE verifier of
// the challenge its authorization page was given, at the redirect it was given.
func browserSignIn(t *testing.T, redirectPort int) (*provider, string, *atomic.Pointer[url.Values]) {
	t.Helper()
	var authorized atomic.Pointer[url.Values]
	p := newProvider(t, func(r *http.Request) (int, string) {
		_ = r.ParseForm()
		page := authorized.Load()
		if page == nil {
			return 400, `{"error":"invalid_grant"}`
		}
		sum := sha256.Sum256([]byte(r.PostForm.Get("code_verifier")))
		if r.PostForm.Get("grant_type") != "authorization_code" || r.PostForm.Get("code") != "code-1" || r.PostForm.Get("client_id") != "cid" ||
			r.PostForm.Get("redirect_uri") != page.Get("redirect_uri") || base64.RawURLEncoding.EncodeToString(sum[:]) != page.Get("code_challenge") {
			return 400, `{"error":"invalid_grant"}`
		}
		return 200, `{"access_token":"access-one","refresh_token":"refresh-one","expires_in":3600}`
	})
	port := ""
	if redirectPort != 0 {
		port = `,"redirectPort":` + strconv.Itoa(redirectPort)
	}
	description := `{"name":"Books","api":{"baseUrl":"` + p.URL + `","operations":[{"name":"whoami","method":"GET","path":"/me"}]},
	"inputs":[{"name":"client_id","label":"Client ID"}],
	"auth":{"grant":"code","authorizationUrl":"https://books.example/authorize","tokenUrl":"` + p.URL + `/token","revocationUrl":"` + p.URL + `/revoke",
	"clientId":"{client_id}","tokenAuth":"none","scopes":["contacts","offline"],"authParams":{"prompt":"consent","state":"not-this"}` + port + `}}`
	return p, description, &authorized
}

// begin is the provider's page a sign-in opens, as the browser reaches it.
func begin(t *testing.T, s *Store, revision string, authorized *atomic.Pointer[url.Values]) url.Values {
	t.Helper()
	page, err := s.SignIn(t.Context(), "ledger", revision, launcherCallback)
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(page)
	if err != nil || u.Host != "books.example" || u.Path != "/authorize" {
		t.Fatal("not the provider's page", page, err)
	}
	q := u.Query()
	authorized.Store(&q)
	return q
}

func back(t *testing.T, s *Store, query string) *httptest.ResponseRecorder {
	t.Helper()
	w := httptest.NewRecorder()
	s.Callback(w, httptest.NewRequestWithContext(t.Context(), "GET", "/api/connector-signed-in?"+query, nil))
	return w
}

func TestABrowserSignInExchangesItsCodeOnceWithItsVerifier(t *testing.T) {
	p, description, authorized := browserSignIn(t, 0)
	s, e := added(t, paths.Account(t.TempDir()), description, map[string]string{"client_id": "cid"})
	if e.HasSignIn {
		t.Fatal("signed in before a sign-in")
	}
	if _, err := credentialOf(t, s, e); !errors.Is(err, errNotSent) || !strings.Contains(err.Error(), "sign in") {
		t.Fatal("a call went before a sign-in", err)
	}
	if _, err := s.SignIn(t.Context(), "ledger", "stale", launcherCallback); !errors.Is(err, ErrChanged) {
		t.Fatal(err)
	}
	q := begin(t, s, e.Revision, authorized)
	state := q.Get("state")
	if q.Get("response_type") != "code" || q.Get("client_id") != "cid" || q.Get("redirect_uri") != launcherCallback || q.Get("code_challenge_method") != "S256" ||
		len(q.Get("code_challenge")) != 43 || q.Get("scope") != "contacts offline" || q.Get("prompt") != "consent" || len(state) < 26 || state == "not-this" {
		t.Fatal("not a code sign-in with PKCE", q)
	}
	for _, refused := range []string{"state=" + state + "x&code=code-1", "state=" + state + "&code=code-1&code=code-2", "code=code-1", "state=" + state + "&code=" + url.QueryEscape("a b")} {
		if w := back(t, s, refused); w.Code != 400 || p.tokens.Load() != 0 {
			t.Fatal("took a callback that isn't the sign-in's", refused, w.Code)
		}
	}
	w := back(t, s, "state="+state+"&code=code-1&iss=books")
	if w.Code != 200 || !strings.Contains(w.Body.String(), "Signed in.") || !strings.HasPrefix(w.Header().Get("Content-Security-Policy"), "default-src 'none'") || p.tokens.Load() != 1 {
		t.Fatal("the sign-in wasn't completed", w.Code, w.Body.String())
	}
	if again := back(t, s, "state="+state+"&code=code-1"); again.Code != 400 || p.tokens.Load() != 1 {
		t.Fatal("a sign-in's state was good twice")
	}
	signed := s.List(false)[0]
	listed, _ := json.Marshal(signed)
	if !signed.HasSignIn || signed.Revision == e.Revision || strings.Contains(string(listed), "access-one") || strings.Contains(string(listed), "refresh-one") {
		t.Fatal("the sign-in isn't kept as it should", string(listed))
	}
	if got, err := credentialOf(t, s, signed); err != nil || got != "Bearer access-one" {
		t.Fatal(got, err)
	}
	if err := s.SignOut(t.Context(), "ledger", signed.Revision); err != nil || s.List(false)[0].HasSignIn {
		t.Fatal("not signed out", err)
	}
	if got := p.revocations(); len(got) != 1 || got[0] != "refresh_token refresh-one " {
		t.Fatal("signing out didn't revoke", got)
	}
	// a sign-in the owner declined at the provider ends there, and its page hears why
	q = begin(t, s, s.List(false)[0].Revision, authorized)
	if e := s.List(false)[0]; !e.SigningIn || e.SignInError != "" {
		t.Fatal("a sign-in that waits isn't said to", e.SigningIn, e.SignInError)
	}
	if w := back(t, s, "state="+q.Get("state")+"&error=access_denied"); w.Code != 400 || !strings.Contains(w.Body.String(), "access_denied") {
		t.Fatal(w.Code, w.Body.String())
	}
	if e := s.List(false)[0]; e.SigningIn || e.SignInError != "The provider ended the sign-in: access_denied." {
		t.Fatal("a declined sign-in's end isn't said", e.SigningIn, e.SignInError)
	}
	if w := back(t, s, "state="+q.Get("state")+"&code=code-1"); w.Code != 400 || p.tokens.Load() != 1 {
		t.Fatal("a declined sign-in went on")
	}
	q = begin(t, s, s.List(false)[0].Revision, authorized)
	if e := s.List(false)[0]; !e.SigningIn || e.SignInError != "" {
		t.Fatal("a new sign-in kept the last one's end", e.SignInError)
	}
	if w := back(t, s, "state="+q.Get("state")+"&error="+url.QueryEscape("Not A Code")); w.Code != 400 || s.List(false)[0].SignInError != "The sign-in was not completed." {
		t.Fatal("a provider's error not in its form was named", w.Body.String(), s.List(false)[0].SignInError)
	}
	q = begin(t, s, s.List(false)[0].Revision, authorized)
	if w := back(t, s, "state="+q.Get("state")+"&code=code-1"); w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	if e := s.List(false)[0]; e.SigningIn || e.SignInError != "" || !e.HasSignIn {
		t.Fatal("a sign-in that ended with a token isn't said to", e.SigningIn, e.SignInError)
	}
}

// freePort is a port free on 127.0.0.1 that isn't one of Skalet's.
func freePort(t *testing.T) int {
	t.Helper()
	free, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address, _ := free.Addr().(*net.TCPAddr)
	_ = free.Close()
	if address.Port >= skaletPortsFrom && address.Port <= skaletPortsTo {
		t.Skip("the free port is one of Skalet's")
	}
	return address.Port
}

// fetch is a GET of target naming host, and its status and body; status 0 when nothing answered.
func fetch(t *testing.T, target, host string) (int, string) {
	t.Helper()
	r, err := http.NewRequestWithContext(t.Context(), "GET", target, nil)
	if err != nil {
		t.Fatal(err)
	}
	r.Host = host
	reply, err := http.DefaultClient.Do(r)
	if err != nil {
		return 0, err.Error()
	}
	defer func() { _ = reply.Body.Close() }()
	body, _ := io.ReadAll(reply.Body)
	return reply.StatusCode, string(body)
}

func TestAProvidersOwnPortServesItsOneSignIn(t *testing.T) {
	address := &net.TCPAddr{Port: freePort(t)}
	callback := fmt.Sprintf("http://127.0.0.1:%d/callback", address.Port)
	p, description, authorized := browserSignIn(t, address.Port)
	s, e := added(t, paths.Account(t.TempDir()), description, map[string]string{"client_id": "cid"})
	first := begin(t, s, e.Revision, authorized)
	q := begin(t, s, e.Revision, authorized)
	if q.Get("redirect_uri") != callback {
		t.Fatal("not the provider's own port", q.Get("redirect_uri"))
	}
	get := func(target, host string) (int, string) { return fetch(t, target, host) }
	host := "127.0.0.1:" + strconv.Itoa(address.Port)
	if code, _ := get(callback+"?state="+q.Get("state")+"&code=code-1", "elsewhere.example:"+strconv.Itoa(address.Port)); code != 403 {
		t.Fatal("another host name reached the sign-in", code)
	}
	if code, _ := get(strings.TrimSuffix(callback, "callback")+"other", host); code != 404 {
		t.Fatal("the listener serves more than its callback", code)
	}
	if code, _ := get(callback+"?state="+first.Get("state")+"&code=code-1", host); code != 400 || p.tokens.Load() != 0 {
		t.Fatal("a sign-in begun again kept the first one's state", code)
	}
	if code, body := get(callback+"?state="+q.Get("state")+"&code=code-1", host); code != 200 || !strings.Contains(body, "Signed in.") {
		t.Fatal(code, body)
	}
	for deadline := time.Now().Add(5 * time.Second); ; {
		if code, _ := get(callback, host); code == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the sign-in's listener outlived it")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if got, err := credentialOf(t, s, s.List(false)[0]); err != nil || got != "Bearer access-one" {
		t.Fatal(got, err)
	}
}

func TestSignInsAreBounded(t *testing.T) {
	_, description, _ := browserSignIn(t, 0)
	s, e := added(t, paths.Account(t.TempDir()), description, map[string]string{"client_id": "cid"})
	for i := range signInsAtOnce {
		id := "books-" + strconv.Itoa(i)
		row, err := s.Add(t.Context(), "", Definition{ID: id, Kind: "api", API: json.RawMessage(description)}, "")
		if err == nil {
			row, err = s.SetInputs(t.Context(), id, row.Revision, map[string]string{"client_id": "cid"})
		}
		if err == nil {
			_, err = s.SignIn(t.Context(), id, row.Revision, launcherCallback)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.SignIn(t.Context(), "ledger", e.Revision, launcherCallback); err == nil {
		t.Fatal("a sign-in past the bound began")
	}
	if err := s.Change("books-0", s.List(false)[0].Revision, false, true); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SignIn(t.Context(), "ledger", e.Revision, launcherCallback); err != nil {
		t.Fatal("removing a connector didn't end its sign-in", err)
	}
}

// A provider that wants its redirect at localhost is answered on 127.0.0.1 and ::1, each one Skalet can bind; with
// neither, the sign-in says the port is in use.
func TestALocalhostRedirectIsAnsweredOnEitherLoopback(t *testing.T) {
	port := freePort(t)
	ipv6 := false
	if l, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp6", net.JoinHostPort("::1", strconv.Itoa(port))); err == nil {
		ipv6 = true
		_ = l.Close()
	}
	_, description, authorized := browserSignIn(t, port)
	description = strings.Replace(description, `"redirectPort":`, `"redirectHost":"localhost","redirectPort":`, 1)
	s, e := added(t, paths.Account(t.TempDir()), description, map[string]string{"client_id": "cid"})
	q := begin(t, s, e.Revision, authorized)
	callback := fmt.Sprintf("http://localhost:%d/callback", port)
	host := "localhost:" + strconv.Itoa(port)
	if q.Get("redirect_uri") != callback {
		t.Fatal("not a localhost redirect", q.Get("redirect_uri"))
	}
	addresses := []string{"127.0.0.1"}
	if ipv6 {
		addresses = append(addresses, "[::1]")
	}
	for _, address := range addresses {
		if code, _ := fetch(t, fmt.Sprintf("http://%s:%d/other", address, port), host); code != 404 {
			t.Fatal("nothing answers on", address, code)
		}
	}
	if code, body := fetch(t, fmt.Sprintf("http://127.0.0.1:%d/callback?state=%s&code=code-1", port, q.Get("state")), host); code != 200 || !strings.Contains(body, "Signed in.") {
		t.Fatal(code, body)
	}
	held := []net.Listener{}
	for _, network := range [][2]string{{"tcp4", "127.0.0.1"}, {"tcp6", "::1"}} {
		if l, err := (&net.ListenConfig{}).Listen(t.Context(), network[0], net.JoinHostPort(network[1], strconv.Itoa(port))); err == nil {
			held = append(held, l)
		}
	}
	defer func() {
		for _, l := range held {
			_ = l.Close()
		}
	}()
	if len(held) == 0 {
		t.Skip("the sign-in's listener still holds the port")
	}
	if len(held) == len(addresses) {
		if _, err := s.SignIn(t.Context(), "ledger", s.List(false)[0].Revision, launcherCallback); err == nil || !strings.Contains(err.Error(), "is in use") {
			t.Fatal("a sign-in began without its port", err)
		}
	}
}
