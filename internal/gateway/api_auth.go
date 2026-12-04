package gateway

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"skalet.app/skalet/internal/jsonschema"
	"skalet.app/skalet/schemas"
)

// The limits of an api connector's credentials, each with its reason.
const (
	// tokenTime bounds one request to a token endpoint: a provider answers in seconds, and a call waits on it.
	tokenTime = 30 * time.Second
	// tokenAnswerMax bounds a token endpoint's answer: a token and a few fields, the longest JWTs many times over.
	tokenAnswerMax = 64 << 10
	// tokenMax bounds a token or static credential: JWTs with many claims run to a few KiB, and a header past 8 KiB is
	// one many servers refuse.
	tokenMax = 8192
	// inputMax bounds an input's value: an API key, a client secret or an account's name, the longest of them well
	// within 4 KiB (schemas/connector-api-inputs.schema.json says the same).
	inputMax = 4096
	// tokenEarly is how long before it lapses a token is replaced: a call made with it reaches the API while it is
	// still good, past any clock skew between the two computers.
	tokenEarly = 2 * time.Minute
	// tokenLife is a token's life when its provider names none: long enough that calls seldom wait on a token request,
	// short enough that one the provider revoked fails calls for an hour at most.
	tokenLife = time.Hour
	// loginLife is a login token's life when the description names none (tokenTtl): a day of calls on one sign-in.
	loginLife = 24 * time.Hour
	// loginGrace is how far past Skalet's own use of a login token the provider is asked to keep it (tokenUntil): the
	// date is a day in the provider's time zone, which two days cover wherever either computer is.
	loginGrace = 48 * time.Hour
)

// apiToken is what an api connector's grant got: its access token, the refresh token if one came, and when Skalet
// stops using the access token.
type apiToken struct {
	Access  string    `json:"access"`
	Refresh string    `json:"refresh,omitempty"`
	Until   time.Time `json:"until"`
}

var tokenHTTP = &http.Client{Transport: reach{}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

// wellFormed is a credential a header can carry: within tokenMax, with no control character.
func wellFormed(token string) bool {
	return token != "" && len(token) <= tokenMax && !strings.ContainsFunc(token, func(r rune) bool { return r < 32 || r == 127 })
}

// bucket counts an api connector's calls a minute (perMinute): a minute's calls at once at most, then one each
// 60/perMinute seconds.
type bucket struct {
	left float64
	at   time.Time
}

func (s *Store) allow(id string, perMinute int, now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	b := s.buckets[id]
	if b == nil {
		b = &bucket{left: float64(perMinute), at: now}
		s.buckets[id] = b
	}
	b.left = min(float64(perMinute), b.left+now.Sub(b.at).Minutes()*float64(perMinute))
	b.at = now
	if b.left < 1 {
		return false
	}
	b.left--
	return true
}

// prepare readies a call of r, an api connector as the call was approved for: within its calls a minute, with its
// description, its credential and the values its paths may name. When it fails, nothing has left; a connector changed
// since stops the call (its life ends with the change) before it leaves.
func (s *Store) prepare(ctx context.Context, r saved, req *Request) error {
	spec, err := parseSpec(r.API)
	if err != nil {
		return notSent(ErrUnavailable)
	}
	if spec.API.PerMinute > 0 && !s.allow(r.ID, spec.API.PerMinute, time.Now()) {
		return notSent(fmt.Errorf("this API takes at most %d calls a minute from Skalet; try again in a moment", spec.API.PerMinute))
	}
	token, err := s.credential(ctx, r.ID, spec)
	if err != nil {
		return notSent(err)
	}
	headers, err := spec.headers(r.Inputs)
	if err != nil {
		return notSent(err)
	}
	if ctx.Err() != nil {
		return notSent(ErrChanged)
	}
	req.API, req.Bearer, req.Values, req.Headers = r.API, token, spec.plain(r.Inputs), headers
	return nil
}

func (s *Store) signer(id string) *sync.Mutex {
	s.mu.Lock()
	defer s.mu.Unlock()
	m := s.signers[id]
	if m == nil {
		m = &sync.Mutex{}
		s.signers[id] = m
	}
	return m
}

// credential is what an api connector's calls carry: its static value, or its grant's token, got or refreshed first
// when it lapses within tokenEarly, and kept sealed. One token request at a time for each connector.
func (s *Store) credential(ctx context.Context, id string, spec *apiSpec) (string, error) {
	a := spec.Auth
	if a == nil {
		return "", nil
	}
	lock := s.signer(id)
	lock.Lock()
	defer lock.Unlock()
	s.mu.Lock()
	r, ok := s.records[id]
	s.mu.Unlock()
	if !ok {
		return "", ErrUnavailable
	}
	if a.Value != "" {
		value, err := spec.expand(a.Value, r.Inputs)
		if err == nil && !wellFormed(value) {
			err = errors.New("this connection's credential is not one a header carries")
		}
		return value, err
	}
	now := time.Now()
	if r.Token != nil && now.Add(tokenEarly).Before(r.Token.Until) {
		return r.Token.Access, nil
	}
	ctx, cancel := context.WithTimeout(ctx, tokenTime)
	defer cancel()
	token, err := spec.obtain(ctx, r.Inputs, r.Token, now)
	if err != nil {
		return "", err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	current, ok := s.records[id]
	if !ok || current.Token != r.Token || !maps.Equal(current.Inputs, r.Inputs) || !bytes.Equal(current.API, r.API) {
		return "", ErrChanged
	}
	current.Token, current.HasSignIn = token, true
	if err := s.write(id, &current); err != nil {
		return "", err
	}
	return token.Access, nil
}

// obtain asks the provider for a token, as the grant says: client credentials, a refresh token (the one held, or the
// owner's), or a login with the description's body.
func (s *apiSpec) obtain(ctx context.Context, inputs map[string]string, held *apiToken, now time.Time) (*apiToken, error) {
	a := s.Auth
	if a.Grant == "login" {
		return s.login(ctx, inputs, now)
	}
	form := url.Values{"grant_type": {"client_credentials"}}
	if a.Grant != "client" {
		refresh := ""
		if held != nil {
			refresh = held.Refresh
		}
		if refresh == "" && a.Grant == "refresh" {
			refresh = inputs[a.RefreshToken]
		}
		if refresh == "" {
			return nil, errors.New("sign in to this connection in Skalet's Settings first")
		}
		form = url.Values{"grant_type": {"refresh_token"}, "refresh_token": {refresh}}
	} else if len(a.Scopes) > 0 {
		form.Set("scope", strings.Join(a.Scopes, " "))
	}
	token, err := s.grant(ctx, inputs, form, now)
	if err == nil && token.Refresh == "" && form.Get("refresh_token") != "" {
		token.Refresh = form.Get("refresh_token")
	}
	return token, err
}

// grant posts a token request (RFC 6749) and reads its answer, held to schemas/connector-api-token.schema.json.
func (s *apiSpec) grant(ctx context.Context, inputs map[string]string, form url.Values, now time.Time) (*apiToken, error) {
	body, err := s.tokenCall(ctx, s.Auth.TokenURL, inputs, form)
	if err != nil {
		return nil, err
	}
	return readToken(body, now)
}

// readToken is a token endpoint's answer (RFC 6749 section 5.1), held to schemas/connector-api-token.schema.json: a
// token Skalet uses until it lapses, or for tokenLife when the provider says nothing of when.
func readToken(body []byte, now time.Time) (*apiToken, error) {
	var answer struct {
		Access  string          `json:"access_token"`
		Refresh string          `json:"refresh_token"`
		Expires json.RawMessage `json:"expires_in"`
	}
	if _, err := schemas.Parse("connector-api-token", body); err != nil || json.Unmarshal(body, &answer) != nil {
		return nil, errors.New("the provider's token endpoint sent no token Skalet reads")
	}
	life := tokenLife
	if seconds, err := strconv.Atoi(strings.Trim(string(answer.Expires), `"`)); err == nil {
		life = time.Duration(seconds) * time.Second
	}
	return &apiToken{Access: answer.Access, Refresh: answer.Refresh, Until: now.Add(life)}, nil
}

// login posts the description's tokenBody as JSON, with tokenUntil's date, and takes the token at tokenField.
func (s *apiSpec) login(ctx context.Context, inputs map[string]string, now time.Time) (*apiToken, error) {
	a := s.Auth
	payload := map[string]any{}
	for key, template := range a.TokenBody {
		value, err := s.expand(template, inputs)
		if err != nil {
			return nil, err
		}
		payload[key] = value
	}
	life := loginLife
	if a.TokenTTL > 0 {
		life = time.Duration(a.TokenTTL) * time.Second
	}
	if a.TokenUntil != "" {
		payload[a.TokenUntil] = now.Add(life + loginGrace).UTC().Format(time.DateOnly)
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	call, err := s.tokenRequest(ctx, a.TokenURL, inputs, bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	call.Header.Set("Content-Type", "application/json")
	body, err := tokenPost(call)
	if err != nil {
		return nil, err
	}
	value, err := jsonschema.Decode(body)
	for field := range strings.SplitSeq(a.TokenField, ".") {
		object, _ := value.(map[string]any)
		value = object[field]
	}
	token, _ := value.(string)
	if err != nil || !wellFormed(token) {
		return nil, errors.New("the API's sign-in sent no token Skalet reads")
	}
	return &apiToken{Access: token, Until: now.Add(life)}, nil
}

// tokenCall posts a form to the provider's token or revocation endpoint, with the client's credentials as tokenAuth
// says (HTTP Basic by default when there is a secret, as RFC 6749 asks every provider to take).
func (s *apiSpec) tokenCall(ctx context.Context, address string, inputs map[string]string, form url.Values) ([]byte, error) {
	a := s.Auth
	params := url.Values{}
	for key, template := range a.TokenParams {
		value, err := s.expand(template, inputs)
		if err != nil {
			return nil, err
		}
		params.Set(key, value)
	}
	maps.Copy(params, form)
	client, secret := "", ""
	if a.ClientID != "" {
		var err error
		if client, err = s.expand(a.ClientID, inputs); err != nil {
			return nil, err
		}
	}
	if a.ClientSecret != "" {
		if secret = inputs[a.ClientSecret]; secret == "" {
			return nil, s.missing(a.ClientSecret)
		}
	}
	method := a.TokenAuth
	if method == "" && secret != "" {
		method = "basic"
	}
	if client != "" && method != "basic" {
		params.Set("client_id", client)
	}
	if method == "post" && secret != "" {
		params.Set("client_secret", secret)
	}
	call, err := s.tokenRequest(ctx, address, inputs, strings.NewReader(params.Encode()))
	if err != nil {
		return nil, err
	}
	call.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if method == "basic" {
		pair := url.QueryEscape(client) + ":" + url.QueryEscape(secret)
		call.Header.Set("Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte(pair)))
	}
	return tokenPost(call)
}

func (s *apiSpec) tokenRequest(ctx context.Context, address string, inputs map[string]string, body io.Reader) (*http.Request, error) {
	if fixed(address) == nil {
		return nil, errors.New("the API's token endpoint is not one Skalet reaches")
	}
	call, err := http.NewRequestWithContext(ctx, http.MethodPost, address, body)
	if err != nil {
		return nil, err
	}
	call.Header.Set("Accept", "application/json")
	for name, template := range s.Auth.TokenHeaders {
		value, err := s.expand(template, inputs)
		if err != nil {
			return nil, err
		}
		call.Header.Set(name, value)
	}
	return call, nil
}

func tokenPost(call *http.Request) ([]byte, error) {
	reply, err := tokenHTTP.Do(call) // #nosec G704 -- the description's fixed token endpoint, redirects refused
	if err != nil {
		return nil, errors.New("the provider's token endpoint could not be reached")
	}
	defer func() { _ = reply.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(reply.Body, tokenAnswerMax+1))
	if err != nil || len(body) > tokenAnswerMax {
		return nil, errors.New("the provider's token endpoint sent no answer Skalet reads")
	}
	if reply.StatusCode < 200 || reply.StatusCode >= 300 {
		return nil, refusal{reply.StatusCode}
	}
	return body, nil
}

// refusal is a token endpoint's answer that isn't a token: a 400 or 401 says the code, refresh token or client sent
// is no good (RFC 6749 section 5.2).
type refusal struct{ status int }

func (e refusal) Error() string {
	return fmt.Sprintf("the provider's token endpoint answered %d %s", e.status, http.StatusText(e.status))
}

// revoke tells the provider that a token Skalet held is no longer wanted (RFC 7009), where the description says; one
// that doesn't answer leaves the token to lapse.
func (r *saved) revoke(ctx context.Context) {
	ctx = forApp(ctx, r.App)
	if r.Kind != "api" {
		r.revokeMCP(ctx)
		return
	}
	spec, err := parseSpec(r.API)
	if err != nil || r.Token == nil || spec.Auth == nil || spec.Auth.RevocationURL == "" {
		return
	}
	token, hint := r.Token.Refresh, "refresh_token"
	if token == "" {
		token, hint = r.Token.Access, "access_token"
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), tokenTime)
	defer cancel()
	_, _ = spec.tokenCall(ctx, spec.Auth.RevocationURL, r.Inputs, url.Values{"token": {token}, "token_type_hint": {hint}})
}
