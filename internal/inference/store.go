//go:build !first

package inference

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"skalet.app/skalet/internal/files"
	"skalet.app/skalet/internal/paths"
	"skalet.app/skalet/internal/web"
	"skalet.app/skalet/schemas"
)

// Limits of what the owner keeps, each with its reason.
const (
	// endpointsMax is the most endpoints: a few servers on this computer and the network, and a gateway or two.
	endpointsMax = 32
	// allowedMax is the most models one app's runtime may be allowed, as schemas/inference*.schema.json bound it: a list
	// a person picks from.
	allowedMax = 64
	// keyChars bounds a key: providers' keys and gateways' tokens are well under 1 KB.
	keyChars = 4096
)

// The runtimes Skalet maps an endpoint to, and the format each one's own client speaks: Claude Code Anthropic's
// Messages, Codex OpenAI's Responses.
var runtimeFormats = map[string]func(Formats) bool{
	"claude-code": func(f Formats) bool { return f.AnthropicMessages },
	"codex":       func(f Formats) bool { return f.OpenAIResponses },
}

// formatNames say which format a runtime needs, in a refusal's words.
var formatNames = map[string]string{"claude-code": "Anthropic's Messages API, which Claude Code needs",
	"codex": "OpenAI's Responses API, which Codex needs"}

// Supported is whether a runtime's maker supports it on a model: Anthropic supports Claude Code on Claude models only,
// through any gateway, so a model whose id starts with "claude" is one; on any other, the launcher says "Not supported by
// Anthropic" and never blocks it. Codex has other providers' models as a feature of its own.
func Supported(runtime, model string) bool {
	if runtime == "claude-code" {
		return strings.HasPrefix(strings.ToLower(model), "claude")
	}
	return true
}

// Endpoint is an endpoint the owner added, as its last check found it. Its key is never here: Key says whether it has
// one, kept in the account folder.
type Endpoint struct {
	ID        string  `json:"id"`
	Name      string  `json:"name"`
	URL       string  `json:"url"`
	Key       bool    `json:"key"`
	Formats   Formats `json:"formats"`
	Models    []Model `json:"models"`
	CheckedAt string  `json:"checkedAt"`
	Problem   string  `json:"problem,omitempty"`
}

// Choice is one model of one endpoint, as an app's runtime is allowed it.
type Choice struct {
	Endpoint string `json:"endpoint"`
	Model    string `json:"model"`
}

// RuntimeChoice is what one app's runtime may use: the models allowed, of which a node of the app's graph picks one,
// and the default, or none: then the runtime runs on its own default (Claude through Claude Code's own sign-in, OpenAI
// through Codex's).
type RuntimeChoice struct {
	Allowed []Choice `json:"allowed"`
	Default *Choice  `json:"default,omitempty"`
}

// state is what state/inference.json holds (schemas/inference.schema.json): never a key.
type state struct {
	Version   int                                 `json:"version"`
	Endpoints []Endpoint                          `json:"endpoints"`
	Apps      map[string]map[string]RuntimeChoice `json:"apps"`
}

// Store keeps the endpoints, their keys apart in the account folder, and the owner's choices. An endpoint's address,
// name and key are one configuration, changed together under mu and counted in revs; a check runs on a copy of one
// revision (snapshot), and what it found is kept only while that revision still holds.
type Store struct {
	path    string
	account paths.Account
	checker *Checker
	resolve resolver // how Env finds where a plain http endpoint's name leads now
	mu      sync.Mutex
	state   state
	revs    map[string]uint64 // each endpoint's configuration's revision, by id: one more with each change
}

// Open reads state/inference.json at path, or starts with nothing where there is none yet; keys are read from account.
func Open(path string, account paths.Account, checker *Checker) (*Store, error) {
	s := &Store{path: path, account: account, checker: checker, resolve: lookupIP, revs: map[string]uint64{},
		state: state{Version: 1, Endpoints: []Endpoint{}, Apps: map[string]map[string]RuntimeChoice{}}}
	data, err := os.ReadFile(path) // #nosec G304 -- state/inference.json in the data folder
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	if _, err := schemas.Parse("inference", data); err != nil {
		return nil, errors.New("state/inference.json is damaged: " + err.Error())
	}
	if err := json.Unmarshal(data, &s.state); err != nil {
		return nil, err
	}
	return s, nil
}

// save writes the state, once it is one Open reads again (schemas/inference.schema.json): a state it would refuse is
// never written, and the change that made it is refused. s.mu is held.
func (s *Store) save() error {
	data, err := json.Marshal(s.state)
	if err != nil {
		return err
	}
	if _, err := schemas.Parse("inference", data); err != nil {
		return web.Fail(http.StatusBadRequest, "Skalet couldn't read that back when it starts: "+err.Error())
	}
	return files.WriteJSON(s.path, s.state)
}

// keyFile is the key of an endpoint the owner added, one private file each: a credential, so in the account folder,
// never the data folder.
func keyFile(account paths.Account, id string) string {
	return filepath.Join(string(account), "inference", id+".key")
}

// key is an endpoint's key, or "" when it has none.
func (s *Store) key(id string) string {
	// #nosec G304 G703 -- the account folder's own file, named by an id Skalet made (ten hex digits, its schema's)
	data, err := os.ReadFile(keyFile(s.account, id))
	if err != nil {
		return ""
	}
	return string(data)
}

// setKey keeps an endpoint's key in a private file of the account folder (0600, in a 0700 folder), or removes it
// when key is "".
func (s *Store) setKey(id, key string) error {
	file := keyFile(s.account, id)
	if key == "" {
		// #nosec G703 -- the account folder's own file, named by an id Skalet made (ten hex digits, its schema's)
		if err := os.Remove(file); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	if err := paths.Private(filepath.Dir(file)); err != nil {
		return err
	}
	return files.WriteAtomic(file, []byte(key))
}

// Endpoints are the endpoints as last checked, each saying whether it has a key.
func (s *Store) Endpoints() []Endpoint {
	s.mu.Lock()
	defer s.mu.Unlock()
	list := slices.Clone(s.state.Endpoints)
	for i := range list {
		list[i].Key = s.key(list[i].ID) != ""
	}
	return list
}

func newID() string {
	b := make([]byte, 5)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// EndpointInput is what the owner gives of an endpoint (schemas/inference-endpoint.schema.json): a key nil keeps the
// one it has, "" removes it.
type EndpointInput struct {
	Name *string `json:"name"`
	URL  *string `json:"url"`
	Key  *string `json:"key"`
}

// Add adds an endpoint and checks it.
func (s *Store) Add(ctx context.Context, data []byte) (Endpoint, error) {
	in, err := readInput(data, true)
	if err != nil {
		return Endpoint{}, err
	}
	base, err := endpointURL(*in.URL)
	if err != nil {
		return Endpoint{}, err
	}
	if err := checkScheme(ctx, base); err != nil {
		return Endpoint{}, err
	}
	full := func() error {
		if len(s.state.Endpoints) >= endpointsMax {
			return web.Fail(http.StatusBadRequest, "Skalet keeps at most 32 endpoints.")
		}
		return nil
	}
	s.mu.Lock()
	err = full() // before a check, which would be for nothing
	s.mu.Unlock()
	if err != nil {
		return Endpoint{}, err
	}
	e := Endpoint{ID: newID(), Name: *in.Name, URL: base}
	key := ""
	if in.Key != nil {
		key = *in.Key
	}
	e = s.checked(ctx, e, key)
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := full(); err != nil { // and as it is kept, after any other add that came first
		return Endpoint{}, err
	}
	if err := s.setKey(e.ID, key); err != nil {
		return Endpoint{}, err
	}
	s.state.Endpoints = append(s.state.Endpoints, e)
	if err := s.save(); err != nil {
		s.state.Endpoints = s.state.Endpoints[:len(s.state.Endpoints)-1]
		_ = s.setKey(e.ID, "")
		return Endpoint{}, err
	}
	e.Key = key != ""
	return e, nil
}

// checked is e as a check finds it now.
func (s *Store) checked(ctx context.Context, e Endpoint, key string) Endpoint {
	found := s.checker.Check(ctx, e.URL, key)
	e.Formats, e.Models, e.Problem = found.Formats, found.Models, found.Problem
	e.CheckedAt = time.Now().UTC().Format(time.RFC3339)
	return e
}

func readInput(data []byte, adding bool) (EndpointInput, error) {
	schema := "inference-endpoint-update"
	if adding {
		schema = "inference-endpoint"
	}
	var in EndpointInput
	if _, err := schemas.Parse(schema, data); err != nil {
		return in, web.Fail(http.StatusBadRequest, err.Error())
	}
	if err := json.Unmarshal(data, &in); err != nil {
		return in, web.Fail(http.StatusBadRequest, "Invalid endpoint.")
	}
	if in.Key != nil && len(*in.Key) > keyChars {
		return in, web.Fail(http.StatusBadRequest, "A key is at most 4096 characters.")
	}
	if in.Name != nil {
		name := strings.TrimSpace(*in.Name)
		if name == "" {
			return in, web.Fail(http.StatusBadRequest, "An endpoint's name is a word or a few, not only spaces.")
		}
		in.Name = &name
	}
	return in, nil
}

// at is the index of endpoint id; s.mu is held.
func (s *Store) at(id string) (int, error) {
	i := slices.IndexFunc(s.state.Endpoints, func(e Endpoint) bool { return e.ID == id })
	if i < 0 {
		return -1, web.Fail(http.StatusNotFound, "No endpoint "+id+".")
	}
	return i, nil
}

// Remove removes an endpoint, its key, and every app's choice of its models.
func (s *Store) Remove(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	i, err := s.at(id)
	if err != nil {
		return err
	}
	before := s.state
	before.Endpoints, before.Apps = slices.Clone(s.state.Endpoints), maps.Clone(s.state.Apps)
	for app, runtimes := range before.Apps {
		before.Apps[app] = maps.Clone(runtimes)
	}
	s.state.Endpoints = slices.Delete(s.state.Endpoints, i, i+1)
	for app, runtimes := range s.state.Apps {
		for runtime, choice := range runtimes {
			choice.Allowed = slices.DeleteFunc(slices.Clone(choice.Allowed), func(c Choice) bool { return c.Endpoint == id })
			if choice.Default != nil && choice.Default.Endpoint == id {
				choice.Default = nil
			}
			if len(choice.Allowed) == 0 {
				delete(runtimes, runtime)
			} else {
				runtimes[runtime] = choice
			}
		}
		if len(runtimes) == 0 {
			delete(s.state.Apps, app)
		}
	}
	if err := s.save(); err != nil {
		s.state = before
		return err
	}
	delete(s.revs, id) // a check of it still running finds it gone
	return s.setKey(id, "")
}

// App is what an app's runtimes may use, by runtime id.
func (s *Store) App(id string) map[string]RuntimeChoice {
	s.mu.Lock()
	defer s.mu.Unlock()
	choices := map[string]RuntimeChoice{}
	maps.Copy(choices, s.state.Apps[id])
	return choices
}

// appUpdate is the body that sets an app's choices (schemas/inference-app.schema.json).
type appUpdate struct {
	Runtimes map[string]struct {
		Allowed []Choice `json:"allowed"`
		Default *Choice  `json:"default"`
	} `json:"runtimes"`
}

// SetApp sets what the app's runtimes may use, from data (schemas/inference-app.schema.json), for the runtimes its
// manifest asks for (asks). Each model must be of an endpoint that speaks its runtime's format, and one it lists when
// it lists any.
func (s *Store) SetApp(id string, asks []string, data []byte) (map[string]RuntimeChoice, error) {
	if _, err := schemas.Parse("inference-app", data); err != nil {
		return nil, web.Fail(http.StatusBadRequest, err.Error())
	}
	var update appUpdate
	if err := json.Unmarshal(data, &update); err != nil {
		return nil, web.Fail(http.StatusBadRequest, "Invalid choices.")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	next := map[string]RuntimeChoice{}
	for runtime, wanted := range update.Runtimes {
		if !slices.Contains(asks, runtime) {
			return nil, web.Fail(http.StatusBadRequest, id+" doesn't ask for "+runtime+
				": its skalet.json names the runtimes it uses.")
		}
		allowed := []Choice{}
		for _, c := range wanted.Allowed {
			if err := s.checkChoice(runtime, c); err != nil {
				return nil, err
			}
			if !slices.Contains(allowed, c) {
				allowed = append(allowed, c)
			}
		}
		if len(allowed) > allowedMax {
			return nil, web.Fail(http.StatusBadRequest, "At most 64 models for one runtime of an app.")
		}
		var chosen *Choice
		if wanted.Default != nil {
			at := slices.Index(allowed, *wanted.Default)
			if at < 0 {
				return nil, web.Fail(http.StatusBadRequest, "The default must be one of the allowed models.")
			}
			kept := allowed[at] // its own: never an item of the list, which a removal moves
			chosen = &kept
		}
		if len(allowed) > 0 {
			next[runtime] = RuntimeChoice{Allowed: allowed, Default: chosen}
		}
	}
	before, had := s.state.Apps[id]
	if len(next) == 0 {
		delete(s.state.Apps, id)
	} else {
		s.state.Apps[id] = next
	}
	if err := s.save(); err != nil {
		if had {
			s.state.Apps[id] = before
		} else {
			delete(s.state.Apps, id)
		}
		return nil, err
	}
	return next, nil
}

// checkChoice says why c can't be the runtime's, or nil; s.mu is held.
func (s *Store) checkChoice(runtime string, c Choice) error {
	i, err := s.at(c.Endpoint)
	if err != nil {
		return web.Fail(http.StatusBadRequest, "No endpoint "+c.Endpoint+".")
	}
	e := s.state.Endpoints[i]
	if !runtimeFormats[runtime](e.Formats) {
		return web.Fail(http.StatusBadRequest, e.Name+" doesn't speak "+formatNames[runtime]+
			" (as its last check found).")
	}
	if len(e.Models) > 0 && !slices.ContainsFunc(e.Models, func(m Model) bool { return m.ID == c.Model }) {
		return web.Fail(http.StatusBadRequest, e.Name+" has no model "+c.Model+".")
	}
	return nil
}

// Forget forgets what a removed app's runtimes could use.
func (s *Store) Forget(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.state.Apps[id]; !ok {
		return
	}
	delete(s.state.Apps, id)
	_ = s.save()
}
