//go:build !first

package inference

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
)

// heldEndpoint is a stand-in for an inference server that keeps the key of every request it gets, lists models, and
// speaks both formats; while held (hold), its model list waits, so a check of it stays there while a test does
// something else.
type heldEndpoint struct {
	*httptest.Server
	mu      sync.Mutex
	keys    []string
	gate    chan struct{} // while not nil, a model list waits for it to close
	arrived int           // the checks waiting there
	wanted  int           // how many to wait for before entered closes
	entered chan struct{}
}

func newHeldEndpoint(t *testing.T, models string) *heldEndpoint {
	t.Helper()
	h := &heldEndpoint{}
	h.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.mu.Lock()
		h.keys = append(h.keys, r.Header.Get("x-api-key"))
		gate := h.gate
		listing := r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/v1/models") // under its path, if any
		if listing && gate != nil {
			if h.arrived++; h.arrived == h.wanted {
				close(h.entered)
			}
		}
		h.mu.Unlock()
		if listing {
			if gate != nil {
				<-gate
			}
			_, _ = w.Write([]byte(models))
			return
		}
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":{"message":"model is required"}}`))
	}))
	t.Cleanup(h.Close)
	return h
}

// hold makes checks wait at the model list from now on: entered closes once n of them are there, and open lets every
// one go on (the test's cleanup opens it too, before the server closes).
func (h *heldEndpoint) hold(t *testing.T, n int) (entered <-chan struct{}, open func()) {
	h.mu.Lock()
	defer h.mu.Unlock()
	gate := make(chan struct{})
	h.gate, h.arrived, h.wanted, h.entered = gate, 0, n, make(chan struct{})
	var once sync.Once
	open = func() {
		once.Do(func() {
			h.mu.Lock()
			h.gate = nil
			h.mu.Unlock()
			close(gate)
		})
	}
	t.Cleanup(open)
	return h.entered, open
}

// sawKeys are the keys the endpoint was sent, each once.
func (h *heldEndpoint) sawKeys() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	keys := slices.Clone(h.keys)
	slices.Sort(keys)
	return slices.Compact(keys)
}

const (
	oldModels = `{"data":[{"id":"old-model"}]}`
	newModels = `{"data":[{"id":"new-model"}]}`
)

// result is what a store's call gave, from a goroutine.
type result struct {
	e   Endpoint
	err error
}

// An address and its key are one configuration: a check while a change of both is being checked asks the old address
// with the old key, never the new key, and the change is kept whole once its own check is done.
func TestAnAddressAndItsKeyChangeTogether(t *testing.T) {
	before, after := newHeldEndpoint(t, oldModels), newHeldEndpoint(t, newModels)
	s, _, _ := newStore(t)
	e := add(t, s, "Box", before.URL, "sk-old")
	entered, open := after.hold(t, 1)
	changed := make(chan result, 1)
	go func() {
		body, _ := json.Marshal(map[string]string{"url": after.URL, "key": "sk-new"})
		e, err := s.Change(t.Context(), e.ID, body)
		changed <- result{e, err}
	}()
	<-entered // the change's check is at the new address, with the new key, and kept nowhere yet
	rechecked, err := s.Recheck(t.Context(), e.ID)
	if err != nil || rechecked.URL != before.URL || rechecked.Models[0].ID != "old-model" {
		t.Fatalf("%+v %v", rechecked, err)
	}
	open()
	got := <-changed
	if got.err != nil || got.e.URL != after.URL || got.e.Models[0].ID != "new-model" || !got.e.Key {
		t.Fatalf("%+v %v", got.e, got.err)
	}
	if keys := before.sawKeys(); !slices.Equal(keys, []string{"sk-old"}) {
		t.Fatalf("the old address was sent %v", keys)
	}
	if keys := after.sawKeys(); !slices.Equal(keys, []string{"sk-new"}) {
		t.Fatalf("the new address was sent %v", keys)
	}
	if key := s.key(e.ID); key != "sk-new" {
		t.Fatalf("the key kept: %q", key)
	}
	reopens(t, s)
}

// A check of a configuration another change replaced while it ran is set aside, and so is a change made from it: the
// endpoint is as the later change left it, checked with its own address and key.
func TestACheckOrChangeOfAReplacedConfigurationIsSetAside(t *testing.T) {
	slow, fast := newHeldEndpoint(t, oldModels), newHeldEndpoint(t, newModels)
	s, _, _ := newStore(t)
	e := add(t, s, "Box", slow.URL, "sk-old")
	entered, open := slow.hold(t, 2)
	rechecked, renamed := make(chan result, 1), make(chan result, 1)
	go func() {
		e, err := s.Recheck(t.Context(), e.ID)
		rechecked <- result{e, err}
	}()
	go func() {
		e, err := s.Change(t.Context(), e.ID, []byte(`{"name":"Slow box"}`))
		renamed <- result{e, err}
	}()
	<-entered // both checks are at the slow address, with the old key
	body, _ := json.Marshal(map[string]string{"url": fast.URL, "key": "sk-new"})
	moved, err := s.Change(t.Context(), e.ID, body)
	if err != nil || moved.Models[0].ID != "new-model" {
		t.Fatalf("%+v %v", moved, err)
	}
	open()
	if got := <-rechecked; got.err != nil || got.e.URL != fast.URL || got.e.Models[0].ID != "new-model" {
		t.Fatalf("a check of the replaced address was kept: %+v %v", got.e, got.err)
	}
	if got := <-renamed; status(got.err) != http.StatusConflict {
		t.Fatalf("a change made from the replaced configuration: %+v %v", got.e, got.err)
	}
	if now := s.Endpoints()[0]; now.URL != fast.URL || now.Name != "Box" || now.Models[0].ID != "new-model" {
		t.Fatalf("%+v", now)
	}
	if keys := slow.sawKeys(); !slices.Equal(keys, []string{"sk-old"}) {
		t.Fatalf("the replaced address was sent %v", keys)
	}
	reopens(t, s)
}

// reopens holds s to what Open reads again: a store opened on its file has its endpoints and choices.
func reopens(t *testing.T, s *Store) {
	t.Helper()
	again, err := Open(s.path, s.account, NewChecker())
	if err != nil {
		t.Fatal("a write Skalet wouldn't read when it starts:", err)
	}
	s.mu.Lock()
	want, _ := json.Marshal(s.state)
	s.mu.Unlock()
	if got, _ := json.Marshal(again.state); string(got) != string(want) {
		t.Fatalf("reopened as\n%s\nnot\n%s", got, want)
	}
}
