//go:build !first

package inference

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"testing"
)

// Every write the store takes is one Open reads again, whatever the owner typed and whatever an endpoint answered:
// a name of spaces is refused, a context no model has is kept as unknown, an address keeps its escapes, a default
// stays itself when another allowed model's endpoint goes, and a state Open would refuse is never written.
func TestEveryWriteIsOneSkaletReadsWhenItStarts(t *testing.T) {
	odd := newHeldEndpoint(t, `{"data":[{"id":"negative","max_model_len":-5},{"id":"huge","context_length":1000000000000},`+
		`{"id":"fine","max_model_len":4096},{"id":"widest","context_length":100000000}]}`)
	plain := newHeldEndpoint(t, oldModels)
	s, _, _ := newStore(t)
	for _, bad := range []string{`{"name":"   ","url":"` + odd.URL + `"}`, `{"name":"\t","url":"` + odd.URL + `"}`} {
		if _, err := s.Add(t.Context(), []byte(bad)); status(err) != http.StatusBadRequest {
			t.Fatalf("%s: %v", bad, err)
		}
	}
	e := add(t, s, "  Box  ", odd.URL+"/a%20b/v1", "")
	reopens(t, s)
	want := []Model{{"negative", 0}, {"huge", 0}, {"fine", 4096}, {"widest", 100000000}}
	if e.Name != "Box" || e.URL != odd.URL+"/a%20b" || len(e.Models) != 4 || e.Models[0] != want[0] ||
		e.Models[1] != want[1] || e.Models[2] != want[2] || e.Models[3] != want[3] {
		t.Fatalf("%+v", e)
	}
	if _, err := s.Change(t.Context(), e.ID, []byte(`{"name":"  "}`)); status(err) != http.StatusBadRequest {
		t.Fatal(err)
	}
	if renamed, err := s.Change(t.Context(), e.ID, []byte(`{"name":" Odd box "}`)); err != nil || renamed.Name != "Odd box" {
		t.Fatal(renamed, err)
	}
	reopens(t, s)
	p := add(t, s, "Plain", plain.URL, "")
	reopens(t, s)
	// the default is the second allowed model: the first one's endpoint removed, it stays itself
	if _, err := s.SetApp("notes", []string{"codex"}, choicesBody(t, map[string]any{"codex": map[string]any{
		"allowed": []any{map[string]string{"endpoint": e.ID, "model": "fine"},
			map[string]string{"endpoint": p.ID, "model": "old-model"}},
		"default": map[string]string{"endpoint": p.ID, "model": "old-model"},
	}})); err != nil {
		t.Fatal(err)
	}
	reopens(t, s)
	if err := s.Remove(e.ID); err != nil {
		t.Fatal(err)
	}
	reopens(t, s)
	if d := choicesOf(s, "notes")["codex"].Default; d == nil || *d != (Choice{Endpoint: p.ID, Model: "old-model"}) {
		t.Fatalf("the default became %+v", d)
	}
	// a state Open would refuse isn't written, and the change that made it is refused
	s.mu.Lock()
	s.state.Endpoints[0].Name = ""
	err := s.save()
	s.state.Endpoints[0].Name = "Plain"
	s.mu.Unlock()
	if status(err) != http.StatusBadRequest || !strings.Contains(err.Error(), "couldn't read that back") {
		t.Fatal(err)
	}
	reopens(t, s)
}

// The most endpoints holds as they are kept: two adds checked at once, with room for one, keep one.
func TestTheMostEndpointsHoldsAsTheyAreKept(t *testing.T) {
	free, held := newHeldEndpoint(t, oldModels), newHeldEndpoint(t, newModels)
	s, _, _ := newStore(t)
	for range endpointsMax - 1 {
		add(t, s, "Box", free.URL, "")
	}
	entered, open := held.hold(t, 2)
	results := make(chan error, 2)
	for range 2 {
		go func() {
			_, err := s.Add(context.Background(), []byte(`{"name":"Late","url":"`+held.URL+`"}`))
			results <- err
		}()
	}
	<-entered // both are past the first look at the count, and checking
	open()
	errs := []error{<-results, <-results}
	kept := 0
	for _, err := range errs {
		if err == nil {
			kept++
		} else if status(err) != http.StatusBadRequest || !strings.Contains(err.Error(), "at most 32") {
			t.Fatal(err)
		}
	}
	if kept != 1 || len(s.Endpoints()) != endpointsMax {
		t.Fatalf("kept %d of two, %d in all", kept, len(s.Endpoints()))
	}
	reopens(t, s)
}

// A plain http endpoint is given to a runtime at the address its name leads to as it starts, when every address it
// has is on this computer or a private network; else it is left out, its key with it. https stays by name. The name
// server is asked with no lock held, once a name.
func TestARuntimeIsGivenAPlainEndpointAtTheAddressSkaletAllowed(t *testing.T) {
	s, _, _ := newStore(t)
	endpoint := func(id, url string) Endpoint {
		return Endpoint{ID: id, Name: id, URL: url, Formats: Formats{OpenAIResponses: true}, Models: []Model{},
			CheckedAt: "2026-11-30T00:00:00Z"}
	}
	s.state.Endpoints = []Endpoint{endpoint("aaaaaaaaaa", "http://gpu.lan:11434"),
		endpoint("bbbbbbbbbb", "http://mixed.lan:8000"), endpoint("cccccccccc", "http://v6.lan:8080/api"),
		endpoint("dddddddddd", "https://gateway.example.com/openai"), endpoint("eeeeeeeeee", "http://gone.lan"),
		endpoint("ffffffffff", "http://[fd00::7]")}
	choice := func(id string) Choice { return Choice{Endpoint: id, Model: "m"} }
	mixed := choice("bbbbbbbbbb")
	runtimes := map[string]RuntimeChoice{"codex": {Allowed: []Choice{choice("aaaaaaaaaa"),
		mixed, choice("cccccccccc"), choice("dddddddddd"), choice("eeeeeeeeee"), choice("ffffffffff")},
		Default: &mixed}}
	s.state.Apps = map[string]map[string]RuntimeChoice{"notes": runtimes}
	for _, id := range []string{"aaaaaaaaaa", "bbbbbbbbbb", "dddddddddd"} {
		if err := s.setKey(id, "sk-"+id); err != nil {
			t.Fatal(err)
		}
	}
	addresses := map[string][]string{"gpu.lan": {"192.168.1.20", "10.0.0.9"}, "mixed.lan": {"10.0.0.2", "8.8.8.8"},
		"v6.lan": {"fe80::1%en0"}, "fd00::7": {"fd00::7"}}
	var mu sync.Mutex
	asked := map[string]int{}
	s.resolve = func(_ context.Context, host string) ([]netip.Addr, error) {
		if !s.mu.TryLock() {
			t.Error("the name server asked with the store locked")
		} else {
			s.mu.Unlock()
		}
		mu.Lock()
		asked[host]++
		mu.Unlock()
		if addresses[host] == nil {
			return nil, errors.New("no such host")
		}
		ips := []netip.Addr{}
		for _, a := range addresses[host] {
			ips = append(ips, mustAddr(t, a))
		}
		return ips, nil
	}
	env := s.RuntimeEnv(t.Context(), "notes", []string{"codex"})
	var given map[string]GivenRuntime
	if err := json.Unmarshal([]byte(env["SKALET_INFERENCE"]), &given); err != nil {
		t.Fatal(err)
	}
	urls := []string{}
	for _, g := range given["codex"].Allowed {
		urls = append(urls, g.URL)
	}
	want := []string{"http://192.168.1.20:11434", "http://[fe80::1%25en0]:8080/api", "https://gateway.example.com/openai",
		"http://[fd00::7]"}
	if strings.Join(urls, " ") != strings.Join(want, " ") || given["codex"].Given != nil {
		t.Fatalf("%v, default %+v", urls, given["codex"].Given)
	}
	if env[KeyVariable("aaaaaaaaaa")] != "sk-aaaaaaaaaa" || env[KeyVariable("dddddddddd")] != "sk-dddddddddd" {
		t.Fatalf("%v", keysOf(env))
	}
	if _, left := env[KeyVariable("bbbbbbbbbb")]; left || len(env) != 3 {
		t.Fatalf("the key of an endpoint left out: %v", keysOf(env))
	}
	if asked["gateway.example.com"] != 0 || asked["gpu.lan"] != 1 || asked["mixed.lan"] != 1 {
		t.Fatalf("asked %v", asked)
	}
	// with every allowed endpoint left out, the runtime keeps its own default
	runtimes["codex"] = RuntimeChoice{Allowed: []Choice{mixed, choice("eeeeeeeeee")}}
	if env := s.RuntimeEnv(t.Context(), "notes", []string{"codex"}); env != nil {
		t.Fatalf("%v", keysOf(env))
	}
}
