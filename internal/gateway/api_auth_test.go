package gateway

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"skalet.app/skalet/internal/paths"
)

// provider is an API with its own token and revocation endpoints. Its API answers with the credential it was sent.
type provider struct {
	*httptest.Server
	mu      sync.Mutex
	token   func(r *http.Request) (int, string)
	tokens  atomic.Int32
	calls   atomic.Int32
	revoked []string
}

func newProvider(t *testing.T, token func(r *http.Request) (int, string)) *provider {
	t.Helper()
	p := &provider{token: token}
	p.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/token":
			p.tokens.Add(1)
			if r.Method != http.MethodPost {
				t.Error("a token request that isn't a POST")
			}
			p.mu.Lock()
			status, body := p.token(r)
			p.mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(status)
			_, _ = w.Write([]byte(body))
		case "/revoke":
			_ = r.ParseForm()
			p.mu.Lock()
			p.revoked = append(p.revoked, r.PostForm.Get("token_type_hint")+" "+r.PostForm.Get("token")+" "+r.Header.Get("Authorization"))
			p.mu.Unlock()
		default:
			p.calls.Add(1)
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]string{"path": r.URL.Path, "credential": r.Header.Get("Authorization")})
		}
	}))
	t.Cleanup(p.Close)
	return p
}

func (p *provider) revocations() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]string{}, p.revoked...)
}

func basic(user, password string) string {
	return "Basic " + base64.StdEncoding.EncodeToString([]byte(user+":"+password))
}

// credentialOf calls the connector's one tool and answers the credential the API saw.
func credentialOf(t *testing.T, s *Store, e Entry) (string, error) {
	t.Helper()
	raw, err := s.Call(t.Context(), "ledger", "whoami", json.RawMessage(`{}`), "reports", nil, e.Revision, nil)
	if err != nil {
		return "", err
	}
	var result struct {
		StructuredContent struct{ Credential, Path string }
	}
	if err := json.Unmarshal(raw, &result); err != nil {
		t.Fatal(err)
	}
	return result.StructuredContent.Credential, nil
}

// lapse has the token a connector holds lapse now.
func lapse(s *Store) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.records["ledger"].Token.Until = time.Now()
}

func TestAClientCredentialsGrantsTokenIsKeptRefreshedAndRevoked(t *testing.T) {
	var issued atomic.Int32
	p := newProvider(t, func(r *http.Request) (int, string) {
		_ = r.ParseForm()
		if r.PostForm.Get("grant_type") != "client_credentials" || r.PostForm.Get("scope") != "read write" || r.PostForm.Get("audience") != "cid" ||
			r.Header.Get("Authorization") != basic("cid", "secret-1") || r.PostForm.Get("client_secret") != "" {
			return 400, `{"error":"invalid_request"}`
		}
		return 200, fmt.Sprintf(`{"access_token":"tok-%d","token_type":"Bearer","expires_in":"3600"}`, issued.Add(1))
	})
	description := `{"name":"Books","api":{"baseUrl":"` + p.URL + `/v1","operations":[{"name":"whoami","method":"GET","path":"/teams/{team}/me"}]},
	"inputs":[{"name":"client_id","label":"Client ID"},{"name":"client_secret","label":"Client secret","secret":true},{"name":"team","label":"Team"}],
	"auth":{"grant":"client","tokenUrl":"` + p.URL + `/token","revocationUrl":"` + p.URL + `/revoke","clientId":"{client_id}","clientSecret":"client_secret",
	"scopes":["read","write"],"tokenParams":{"audience":"{client_id}"}}}`
	s, e := added(t, paths.Account(t.TempDir()), description, map[string]string{"client_id": "cid", "client_secret": "secret-1", "team": "a"})
	for range 2 {
		if got, err := credentialOf(t, s, e); err != nil || got != "Bearer tok-1" || p.tokens.Load() != 1 {
			t.Fatal("the token wasn't got once and kept", got, err, p.tokens.Load())
		}
	}
	lapse(s)
	if got, err := credentialOf(t, s, e); err != nil || got != "Bearer tok-2" {
		t.Fatal("a token that lapses wasn't replaced first", got, err)
	}
	listed, _ := json.Marshal(s.List(false))
	if strings.Contains(string(listed), "tok-2") || strings.Contains(string(listed), "secret-1") || s.List(false)[0].Revision != e.Revision {
		t.Fatal("a token showed, or its refresh changed the revision", string(listed))
	}
	// an input the auth doesn't read keeps the sign-in; one it reads ends it, revoked with the client it was got by
	e, err := s.SetInputs(t.Context(), "ledger", e.Revision, map[string]string{"team": "b"})
	if err != nil || len(p.revocations()) != 0 {
		t.Fatal(err)
	}
	if got, err := credentialOf(t, s, e); err != nil || got != "Bearer tok-2" {
		t.Fatal("another team ended the sign-in", got, err)
	}
	if e, err = s.SetInputs(t.Context(), "ledger", e.Revision, map[string]string{"client_secret": "secret-2"}); err != nil {
		t.Fatal(err)
	}
	if got := p.revocations(); len(got) != 1 || got[0] != "access_token tok-2 "+basic("cid", "secret-1") {
		t.Fatal("the token of the old secret wasn't revoked with it", got)
	}
	if _, err := credentialOf(t, s, e); !errors.Is(err, errNotSent) || errors.Is(err, ErrNoReply) || !strings.Contains(err.Error(), "400") || p.calls.Load() != 4 {
		t.Fatal("a call went without a token", err)
	}
	if err := s.Remove(t.Context(), "ledger", e.Revision); err != nil || len(p.revocations()) != 1 {
		t.Fatal("removing a connector without a token revoked one", err)
	}
}

func TestARefreshGrantKeepsTheTokenItWasGivenNext(t *testing.T) {
	current := "r0"
	p := newProvider(t, func(r *http.Request) (int, string) {
		_ = r.ParseForm()
		if r.PostForm.Get("grant_type") != "refresh_token" || r.PostForm.Get("refresh_token") != current || r.PostForm.Get("client_id") != "cid" ||
			r.PostForm.Get("client_secret") != "cs" || r.Header.Get("Authorization") != "" {
			return 400, `{"error":"invalid_grant"}`
		}
		next := current + "+"
		current = next
		return 200, `{"access_token":"a-` + next + `","refresh_token":"` + next + `","expires_in":0}`
	})
	description := `{"name":"Books","api":{"baseUrl":"` + p.URL + `","operations":[{"name":"whoami","method":"GET","path":"/me"}]},
	"inputs":[{"name":"client_secret","label":"Client secret","secret":true},{"name":"refresh_token","label":"Refresh token","secret":true}],
	"auth":{"grant":"refresh","tokenUrl":"` + p.URL + `/token","clientId":"cid","clientSecret":"client_secret","tokenAuth":"post","refreshToken":"refresh_token","revocationUrl":"` + p.URL + `/revoke"}}`
	account := paths.Account(t.TempDir())
	s, e := added(t, account, description, map[string]string{"client_secret": "cs", "refresh_token": "r0"})
	if got, err := credentialOf(t, s, e); err != nil || got != "Bearer a-r0+" {
		t.Fatal(got, err)
	}
	s.Close()
	again, err := Open(account, TransportRequest)
	if err != nil {
		t.Fatal(err)
	}
	defer again.Close()
	if got, err := credentialOf(t, again, e); err != nil || got != "Bearer a-r0++" {
		t.Fatal("the refresh token the provider gave next wasn't kept", got, err)
	}
	if err := again.Remove(t.Context(), "ledger", e.Revision); err != nil || len(again.List(false)) != 0 {
		t.Fatal(err)
	}
	if got := p.revocations(); len(got) != 1 || got[0] != "refresh_token r0++ " {
		t.Fatal("removing the connector didn't revoke its refresh token", got)
	}
}

func TestALoginGrantPostsItsBodyAndSendsItsTokenAsBasic(t *testing.T) {
	var fail atomic.Bool
	p := newProvider(t, func(r *http.Request) (int, string) {
		var body map[string]string
		if fail.Load() || r.Header.Get("Content-Type") != "application/json" || r.Header.Get("X-Client") != "skalet-ct" || json.NewDecoder(r.Body).Decode(&body) != nil {
			return 401, `{}`
		}
		until := time.Now().Add(2*time.Hour + loginGrace).UTC().Format(time.DateOnly)
		if body["consumerToken"] != "ct" || body["employeeToken"] != "et" || body["expirationDate"] != until {
			return 422, `{}`
		}
		return 200, `{"value":{"token":"session-1","id":3}}`
	})
	description := `{"name":"Books","api":{"baseUrl":"` + p.URL + `","operations":[{"name":"whoami","method":"GET","path":"/me"}]},
	"inputs":[{"name":"consumer_token","label":"Consumer token","secret":true},{"name":"employee_token","label":"Employee token","secret":true}],
	"auth":{"grant":"login","basicUser":"0","tokenUrl":"` + p.URL + `/token","tokenBody":{"consumerToken":"{consumer_token}","employeeToken":"{employee_token}"},
	"tokenField":"value.token","tokenUntil":"expirationDate","tokenTtl":7200,"tokenHeaders":{"X-Client":"skalet-{consumer_token}"}}}`
	s, e := added(t, paths.Account(t.TempDir()), description, map[string]string{"consumer_token": "ct", "employee_token": "et"})
	if got, err := credentialOf(t, s, e); err != nil || got != basic("0", "session-1") {
		t.Fatal(got, err)
	}
	lapse(s)
	fail.Store(true)
	if _, err := credentialOf(t, s, e); !errors.Is(err, errNotSent) || !strings.Contains(err.Error(), "401") || p.calls.Load() != 1 {
		t.Fatal("a call went though its sign-in failed", err)
	}
}

func TestAStaticValueNeedsItsInputs(t *testing.T) {
	p := newProvider(t, func(*http.Request) (int, string) { return 500, "" })
	description := `{"name":"Books","api":{"baseUrl":"` + p.URL + `","operations":[{"name":"whoami","method":"GET","path":"/me"}]},
	"inputs":[{"name":"api_key","label":"API key","secret":true}],"auth":{"value":"key-{api_key}","prefix":"Token "}}`
	s, e := added(t, paths.Account(t.TempDir()), description, nil)
	if _, err := credentialOf(t, s, e); !errors.Is(err, errNotSent) || !strings.Contains(err.Error(), "fill in API key") || p.calls.Load() != 0 {
		t.Fatal("a call went without its key", err)
	}
	e, err := s.SetInputs(t.Context(), "ledger", e.Revision, map[string]string{"api_key": "k1"})
	if err != nil {
		t.Fatal(err)
	}
	if got, err := credentialOf(t, s, e); err != nil || got != "Token key-k1" {
		t.Fatal(got, err)
	}
}
