// Package gateway keeps the owner's connector catalog. Each enabled tool is available through Skalet's session MCP.
package gateway

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"

	"skalet.app/skalet/internal/appdoor"
	"skalet.app/skalet/internal/files"
	"skalet.app/skalet/internal/paths"
)

var (
	ErrUnavailable = errors.New("this connector or tool is unavailable")
	ErrNoReply     = errors.New("the connector reply could not be released after dispatch")
	ErrChanged     = errors.New("the connector changed while it was being reviewed")
	validID        = regexp.MustCompile("^[a-z][a-z0-9-]{0,23}$")
	validTool      = regexp.MustCompile("^[a-zA-Z0-9_-]{1,64}$")
	fingerprint    = regexp.MustCompile("^[0-9a-f]{64}$")
)

type Tool struct {
	Title       string          `json:"title,omitempty"`
	Annotations json.RawMessage `json:"annotations,omitempty"`
	Output      json.RawMessage `json:"outputSchema,omitempty"`
	Meta        json.RawMessage `json:"_meta,omitempty"`
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Input       json.RawMessage `json:"inputSchema"`
}
type Definition struct {
	ID   string `json:"id"`
	Kind string `json:"kind"`
	URL  string `json:"url"`
	// API is an api connector's description (schemas/connector-api.schema.json), whose baseUrl is its URL.
	API json.RawMessage `json:"api,omitempty"`
}
type Entry struct {
	Definition
	Catalog
	Enabled   bool   `json:"enabled"`
	Revision  string `json:"revision"`
	HasSignIn bool   `json:"hasSignIn"`
	// Rules are the owner's for each tool that isn't simply on: RuleAsk holds every call for the owner, RuleOff offers
	// the tool to no one. AppRules are the owning app's, which only tighten them (Rule).
	Rules    map[string]string `json:"rules,omitempty"`
	AppRules map[string]string `json:"appRules,omitempty"`
	// App is the app that added the connection through its page and owns it (owners.go); "" is the owner's own, added
	// in Settings. OwnerOff says the owner turned an app's connection off, which only they turn on again.
	App      string `json:"app,omitempty"`
	OwnerOff bool   `json:"ownerOff,omitempty"`
	// AppDefault is the owning app's rule for each tool it named none for, those its server adds later too: on when
	// empty.
	AppDefault string `json:"appDefault,omitempty"`
	// HasBearer says the connection calls with a bearer token given it, not a sign-in's token.
	HasBearer bool `json:"hasBearer,omitempty"`
	// SigningIn says a sign-in in the browser waits for its provider, and SignInError why the last one ended without a
	// token. List gives them, as Skalet knows them while it runs; they are never written.
	SigningIn   bool   `json:"signingIn,omitempty"`
	SignInError string `json:"signInError,omitempty"`
	// Filled names the inputs of an api connector's description that the owner gave a value, and Values are the values
	// of those that aren't secret. No secret input's value is ever in an Entry.
	Filled []string          `json:"filled,omitempty"`
	Values map[string]string `json:"values,omitempty"`
	// SignIn is an MCP connection's whose server asks for a sign-in (mcp_signin.go); HasSignIn is then its token's.
	SignIn *MCPSignIn `json:"signIn,omitempty"`
}

// The owner's rules for a connector's tool. On is every tool's until the owner says otherwise.
const (
	RuleOn  = "on"
	RuleAsk = "ask"
	RuleOff = "off"
)

// Rule is the rule a call of tool meets: the owner's, or the owning app's where it is stricter, off before ask.
func (e Entry) Rule(tool string) string {
	owner, app := e.OwnerRule(tool), e.AppRule(tool)
	switch {
	case owner == RuleOff || app == RuleOff:
		return RuleOff
	case owner == RuleAsk || app == RuleAsk:
		return RuleAsk
	}
	return RuleOn
}

// OwnerRule is the owner's own rule for tool, which Settings shows them, whatever the owning app's.
func (e Entry) OwnerRule(tool string) string {
	return cmp.Or(e.Rules[tool], RuleOn)
}

// AppRule is the owning app's own rule for tool: the one it gave the tool, or its default.
func (e Entry) AppRule(tool string) string {
	if rule, ok := e.AppRules[tool]; ok {
		return rule
	}
	return cmp.Or(e.AppDefault, RuleOn)
}

type saved struct {
	Entry
	Bearer string `json:"bearer,omitempty"`
	// Inputs are the owner's values for an api connector's inputs, secret ones too, and Token is what its grant got:
	// both in this sealed file alone.
	Inputs map[string]string `json:"inputs,omitempty"`
	Token  *apiToken         `json:"token,omitempty"`
	// MCP is the rest of an MCP connection's sign-in: its clients, and where its token was got.
	MCP *mcpGrant `json:"mcp,omitempty"`
}

// Request is one request of a connection's transport: discover, call, read, prompt, or resources (a listing now).
type Request struct {
	Action      string          `json:"action"`
	Kind        string          `json:"kind"`
	URL         string          `json:"url"`
	Bearer      string          `json:"bearer,omitempty"`
	Fingerprint string          `json:"fingerprint,omitempty"`
	Tool        string          `json:"tool,omitempty"`
	Arguments   json.RawMessage `json:"arguments,omitempty"`
	// API is an api connector's description, and Values the owner's values of its inputs that aren't secret, which its
	// paths may name. Bearer is then its credential, as its auth sends it, and Headers its description's headers for
	// every call, filled from its inputs: credentials too.
	API     json.RawMessage   `json:"api,omitempty"`
	Values  map[string]string `json:"values,omitempty"`
	Headers map[string]string `json:"headers,omitempty"`
	// URI is the resource a read (action read) names, and Prompt the prompt a prompt action gets, with Arguments.
	URI    string `json:"uri,omitempty"`
	Prompt string `json:"prompt,omitempty"`
	// Ask answers what an MCP server asks in the middle of a call, a read or a prompt: nil, and Skalet declines.
	Ask Asker `json:"-"`
}
type Transport func(context.Context, Request) (json.RawMessage, error)
type Store struct {
	mu      sync.Mutex
	path    string
	records map[string]saved
	scopes  map[string]context.Context
	cancels map[string]context.CancelFunc
	send    Transport
	// buckets are each api connector's calls a minute (api_auth.go), signers one token request at a time for each, and
	// signIns the browser sign-ins the owner began (api_signin.go).
	buckets map[string]*bucket
	signers map[string]*sync.Mutex
	signIns []*signIn
	// finishing are the connections whose provider sent the browser back, their token on its way, and signInEnds why
	// each one's last sign-in ended without a token (signin_state.go).
	finishing  map[string]bool
	signInEnds map[string]string
}

func Open(account paths.Account, send Transport) (*Store, error) {
	dir := filepath.Join(string(account), "gateway")
	if err := paths.Private(dir); err != nil {
		return nil, err
	}
	s := &Store{path: filepath.Join(dir, "connections"), records: map[string]saved{}, scopes: map[string]context.Context{}, cancels: map[string]context.CancelFunc{}, send: send,
		buckets: map[string]*bucket{}, signers: map[string]*sync.Mutex{}, finishing: map[string]bool{}, signInEnds: map[string]string{}}
	raw, err := os.ReadFile(s.path) // #nosec G304 -- the gateway's own account-private file
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	raw, err = unseal(raw)
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(raw, &s.records); err != nil {
		return nil, err
	}
	if s.records == nil {
		s.records = map[string]saved{}
	}
	for id, r := range s.records {
		if id != r.ID || validate(r.Definition, r.Bearer) != nil || !r.intact() || !r.kept() || r.App != "" && !validApp.MatchString(r.App) {
			return nil, errors.New("invalid saved connector")
		}
		r.HasBearer = r.Bearer != "" // written since, as write keeps it
		s.records[id] = r
		s.renew(id)
	}
	return s, nil
}
func validate(d Definition, bearer string) error {
	if !validID.MatchString(d.ID) || !slices.Contains([]string{"http", "sse", "rest", "api"}, d.Kind) || fixed(d.URL) == nil {
		return errors.New("use a connector ID, supported transport and fixed HTTPS or loopback HTTP endpoint")
	}
	if len(bearer) > 4096 || strings.IndexFunc(bearer, func(r rune) bool { return r < 33 || r > 126 }) >= 0 {
		return errors.New("invalid connector sign-in")
	}
	if (d.Kind == "api") != (len(d.API) > 0) {
		return errors.New("an api connector, and only one, is added by its description")
	}
	if d.Kind == "api" {
		spec, err := parseSpec(d.API)
		if err != nil {
			return err
		}
		if bearer != "" || d.URL != spec.API.BaseURL {
			return errors.New("an api connector's address and sign-in are its description's")
		}
	}
	return nil
}

// fixed is an address a connector may reach, or nil: HTTPS, or HTTP to this computer's loopback, with a host and
// without a user, query or fragment.
func fixed(address string) *url.URL {
	u, err := url.Parse(address)
	if err != nil {
		return nil
	}
	localHTTP := u.Scheme == "http" && (u.Hostname() == "127.0.0.1" || u.Hostname() == "::1")
	if len(address) > 2048 || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || strings.Contains(address, "#") || (u.Scheme != "https" && !localHTTP) {
		return nil
	}
	return u
}

// intact is whether a record's catalog is one its discovery gave, or none yet for an MCP connection that signs in first.
func (r *saved) intact() bool {
	return r.valid() || r.SignIn != nil && r.Fingerprint == "" && len(r.Tools)+len(r.Prompts)+len(r.Templates)+len(r.Resources) == 0 &&
		r.Instructions == "" && !r.Readable
}

func (s *Store) renew(id string) {
	if stop := s.cancels[id]; stop != nil {
		stop()
	}
	if _, ok := s.records[id]; !ok {
		delete(s.scopes, id)
		delete(s.cancels, id)
		return
	}
	s.scopes[id], s.cancels[id] = context.WithCancel(context.Background())
	delete(s.buckets, id)
}
func (s *Store) keep(id string, record *saved) error {
	if err := s.write(id, record); err != nil {
		return err
	}
	s.renew(id)
	return nil
}

// write saves the records with id's as record, or without it for nil; calls in flight go on.
func (s *Store) write(id string, record *saved) error {
	next := maps.Clone(s.records)
	if record == nil {
		delete(next, id)
	} else {
		record.HasBearer, record.SigningIn, record.SignInError = record.Bearer != "", false, ""
		next[id] = *record
	}
	raw, err := json.Marshal(next)
	if err != nil {
		return err
	}
	raw, err = seal(raw)
	if err != nil {
		return err
	}
	if err := files.WriteAtomic(s.path, raw); err != nil {
		return err
	}
	s.records = next
	return nil
}

// SetRule is the owner's rule for one of a connector's tools, as they saw the connector at expected. It changes no
// revision and stops no call: every call is held to the rule it meets, and a held call to the rule when it goes.
func (s *Store) SetRule(id, expected, tool, rule string) error {
	if rule != RuleOn && rule != RuleAsk && rule != RuleOff {
		return errors.New("a tool's rule is on, ask or off")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.records[id]
	if !ok || !slices.ContainsFunc(r.Tools, func(t Tool) bool { return t.Name == tool }) {
		return ErrUnavailable
	}
	if r.Revision != expected {
		return ErrChanged
	}
	rules := maps.Clone(r.Rules)
	if rules == nil {
		rules = map[string]string{}
	}
	delete(rules, tool)
	if rule != RuleOn {
		rules[tool] = rule
	}
	if len(rules) == 0 {
		rules = nil
	}
	r.Rules = rules
	return s.write(id, &r)
}

// catalogConnections bounds the connections Skalet holds, the owner's and every app's: each is in the sealed file every
// change writes whole, and its tools in every turn's catalog. Room for an office of apps, each with its own; at their
// very largest (an api description and a catalog of 256 KiB each) the file is some 64 MiB, at their usual few KiB well
// under one.
const catalogConnections = 128

// Add discovers the catalog once, for app's connection (the owner's for ""), adding it or updating app's own of that
// id. The owner can inspect it before enabling it.
func (s *Store) Add(ctx context.Context, app string, d Definition, bearer string) (Entry, error) {
	ctx = forApp(ctx, app)
	var spec *apiSpec
	if d.Kind == "api" {
		var err error
		if spec, err = parseSpec(d.API); err != nil {
			return Entry{}, err
		}
		d.URL = spec.API.BaseURL
	}
	if err := validate(d, bearer); err != nil {
		return Entry{}, err
	}
	if app != "" && !appAddress(d.URL) {
		return Entry{}, errNotPublic
	}
	s.mu.Lock()
	prior := s.scopes[d.ID]
	refused := s.admits(app, d.ID)
	s.mu.Unlock()
	if refused != nil {
		return Entry{}, refused
	}
	raw, err := s.send(ctx, Request{Action: "discover", Kind: d.Kind, URL: d.URL, Bearer: bearer, API: d.API})
	var c Catalog
	var signIn *MCPSignIn
	var grant *mcpGrant
	switch {
	case signsIn(d, bearer, err):
		signIn, grant = s.carried(d) // no tools until the owner signs in
	case isChallenge(err):
		return Entry{}, errors.New("the MCP server refused the bearer token")
	case err != nil:
		return Entry{}, err
	default:
		if c, err = readCatalog(raw); err != nil {
			return Entry{}, err
		}
	}
	entry := Entry{Definition: d, Catalog: c, Revision: appdoor.ID(), HasSignIn: bearer != "" || spec != nil && spec.signedIn(nil, nil), SignIn: signIn, App: app}
	record := saved{Entry: entry, Bearer: bearer, MCP: grant}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.scopes[d.ID] != prior || s.admits(app, d.ID) != nil {
		return Entry{}, ErrChanged
	}
	if before, ok := s.records[d.ID]; ok && app != "" {
		record.Rules, record.OwnerOff = before.Rules, before.OwnerOff // the owner's word outlasts the app's update
	}
	if err := s.keep(d.ID, &record); err != nil {
		return Entry{}, err
	}
	return record.Entry, nil
}
func (s *Store) List(enabled bool) []Entry {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []Entry{}
	for _, id := range slices.Sorted(maps.Keys(s.records)) {
		r := s.records[id]
		if !enabled || r.Enabled {
			if r.SignIn != nil {
				view := *r.SignIn
				r.SignIn = &view // the caller's to fill in
			}
			r.SigningIn, r.SignInError = s.signingIn(id)
			out = append(out, r.Entry)
		}
	}
	return out
}
func (s *Store) Change(id, expected string, on, remove bool) error {
	_, err := s.change(id, expected, on, remove)
	return err
}

// Remove removes a connector, as the owner saw it at expected, and tells the provider the token an api connector held
// is no longer wanted, where its description says how.
func (s *Store) Remove(ctx context.Context, id, expected string) error {
	gone, err := s.change(id, expected, false, true)
	if gone != nil {
		gone.revoke(ctx)
	}
	return err
}

// change turns a connector on or off, or removes it, for the owner, and then answers the record removed.
func (s *Store) change(id, expected string, on, remove bool) (*saved, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.records[id]
	if !ok {
		return nil, ErrUnavailable
	}
	if r.Revision != expected {
		return nil, ErrChanged
	}
	if remove {
		s.endSignIns(id)
		delete(s.finishing, id)
		delete(s.signInEnds, id)
		if err := s.keep(id, nil); err != nil {
			return nil, err
		}
		return &r, nil
	}
	r.Enabled = on
	if r.App != "" {
		r.OwnerOff = !on // the owner's off holds an app's connection off, until they turn it on
	}
	r.Revision = appdoor.ID()
	return nil, s.keep(id, &r)
}
func (s *Store) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, stop := range s.cancels {
		stop()
	}
	s.endSignIns("")
}
