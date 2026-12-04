//go:build !first

package server

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"

	"skalet.app/skalet/internal/manifest"
	"skalet.app/skalet/schemas"
)

// withNetwork runs a Skalet with the network part only, and gives the part, for its tests to look into.
func withNetwork(t *testing.T) (*running, *network) {
	t.Helper()
	n := &network{}
	return startWith(t, []*Part{n.part()}), n
}

func (n *network) doorOpen() bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.server != nil
}

func TestTheNetworkSwitchOpensAndClosesTheDoor(t *testing.T) {
	r, n := withNetwork(t)
	line := strings.TrimSpace(r.out.String())
	if _, err := schemas.Parse("start", []byte(line)); err != nil || !strings.Contains(line, `"door":null`) {
		t.Fatalf("the start-up line, with the part's door: %s %v", line, err)
	}
	response, body := send(t, "POST", r.url("/api/settings"), `{"lan":true}`, nil)
	if response.StatusCode != 200 || n.DoorPort() == 0 || !strings.Contains(body, `"door":"http://`) ||
		!strings.Contains(body, `"lan":true`) {
		t.Fatal(response.StatusCode, body)
	}
	door := "http://127.0.0.1:" + strconv.Itoa(n.DoorPort())
	if response, body := send(t, "GET", door+"/api/door", "", nil); response.StatusCode != 200 || !strings.Contains(body, `"apps":[]`) {
		t.Fatal(response.StatusCode, body)
	}
	if response, _ := send(t, "POST", r.url("/api/settings"), `{"lan":false}`, nil); response.StatusCode != 200 {
		t.Fatal(response.StatusCode)
	}
	if n.DoorPort() != 0 {
		t.Fatal("the door stayed open")
	}
	saved, err := os.ReadFile(filepath.Join(r.data, "state", "settings.json")) // #nosec G304 -- the test's folder
	if err != nil || !strings.Contains(string(saved), `"network": {`) || !strings.Contains(string(saved), `"lan": false`) {
		t.Fatal(string(saved), err)
	}
}

func TestTheDoorAnswersItsOwnNetworkOnly(t *testing.T) {
	_, n := withNetwork(t)
	request := httptest.NewRequestWithContext(context.Background(), "GET", "/api/door", nil)
	request.Host = "127.0.0.1:" + strconv.Itoa(n.DoorPort())
	request.RemoteAddr = "8.8.8.8:5000"
	recorder := httptest.NewRecorder()
	n.door.ServeHTTP(recorder, request)
	if recorder.Code != 403 {
		t.Fatal("a public address reached the door:", recorder.Code)
	}
	request.RemoteAddr = "192.168.1.20:5000"
	request.Host = "evil.example"
	recorder = httptest.NewRecorder()
	n.door.ServeHTTP(recorder, request)
	if recorder.Code != 403 {
		t.Fatal("another host name reached the door:", recorder.Code)
	}
}

// An app's listener for guests opens with the network, answers on its port, and the door lists the app.
func TestAGuestsListenerOpensWithTheNetwork(t *testing.T) {
	r, n := withNetwork(t)
	installApp(t, r, examples(t, "static-hello"))
	if status, _ := send(t, "POST", r.url("/api/settings"), `{"lan":true}`, nil); status.StatusCode != 200 {
		t.Fatal(status.StatusCode)
	}
	var listed struct{ Apps []appView }
	_, text := send(t, "GET", r.url("/api/apps"), "", nil)
	if err := json.Unmarshal([]byte(text), &listed); err != nil || len(listed.Apps) != 1 {
		t.Fatal(text, err)
	}
	guests := ""
	for _, listener := range listed.Apps[0].Listeners {
		if listener.Audience == manifest.LAN && listener.URL != nil {
			guests = *listener.URL
		}
	}
	if guests == "" {
		t.Fatal("the guests' listener didn't open with the network")
	}
	port := guests[strings.LastIndex(guests, ":")+1:]
	if status, _ := send(t, "GET", "http://127.0.0.1:"+port+"/", "", nil); status.StatusCode != 200 {
		t.Fatal("the guests' front didn't answer on loopback:", status.StatusCode)
	}
	door := "http://127.0.0.1:" + strconv.Itoa(n.DoorPort())
	if _, body := send(t, "GET", door+"/api/door", "", nil); !strings.Contains(body, `"id":"static-hello"`) {
		t.Fatal("the door doesn't list the app:", body)
	}
}

// Switches at once apply one after the other: whichever came last, the door and the apps' fronts for guests agree.
func TestNetworkSwitchesAtOnceEndAsTheLastAsked(t *testing.T) {
	r, n := withNetwork(t)
	installApp(t, r, examples(t, "static-hello"))
	for round := range 5 {
		var wait sync.WaitGroup
		for i := range 16 {
			wait.Go(func() { _ = n.set(context.Background(), (i+round)%2 == 0) })
		}
		wait.Wait()
		_, body := send(t, "GET", r.url("/api/apps"), "", nil)
		guests := strings.Contains(body, `"audience":"lan","url":"http`)
		if n.doorOpen() != guests {
			t.Fatalf("round %d: the door is open=%v, and the guests' front open=%v", round, n.doorOpen(), guests)
		}
	}
	if err := n.set(context.Background(), false); err != nil {
		t.Fatal(err)
	}
}

// The door's port is free once the network is off: turned on again at once, it opens on the same port.
func TestTheDoorOpensAgainAtOnceOnItsOwnPort(t *testing.T) {
	_, n := withNetwork(t)
	if err := n.set(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	n.port = n.DoorPort() // the same port each time, as the door's default is
	for round := range 100 {
		if err := n.set(context.Background(), false); err != nil {
			t.Fatal(err)
		}
		if err := n.set(context.Background(), true); err != nil {
			t.Fatalf("round %d: the door's port isn't free again: %v", round, err)
		}
	}
	if err := n.set(context.Background(), false); err != nil {
		t.Fatal(err)
	}
}

// While the network is off, Skalet's own suggestions offer to let in the guests an app is for; taken, it goes.
func TestTheNetworkSuggestsLettingGuestsIn(t *testing.T) {
	r, _ := withNetwork(t)
	installApp(t, r, examples(t, "static-hello"))
	if got := suggestions(t, r, ""); strings.Join(got, ",") != "lan" {
		t.Fatal("the network's suggestion for an app with a guests' listener:", got)
	}
	if status, _ := send(t, "POST", r.url("/api/settings"), `{"lan":true}`, nil); status.StatusCode != 200 {
		t.Fatal(status.StatusCode)
	}
	if got := suggestions(t, r, ""); len(got) != 0 {
		t.Fatal("the suggestion stayed with the network on:", got)
	}
	_, body := send(t, "GET", r.url("/api/sessions"), "", nil)
	if !strings.Contains(body, `"kind":"network"`) {
		t.Fatal("the network's switch isn't in Skalet's session:", body)
	}
}

// The sidebar's words and the owner's tool turn the network on and off, as the settings' switch does.
func TestTheNetworkAnswersInTheSidebarAndAsATool(t *testing.T) {
	r, n := withNetwork(t)
	ask := func(text string) Answer {
		t.Helper()
		body, _ := json.Marshal(map[string]string{"text": text})
		_, reply := send(t, "POST", r.url("/api/ask"), string(body), nil)
		var answer Answer
		if err := json.Unmarshal([]byte(reply), &answer); err != nil {
			t.Fatal(reply, err)
		}
		return answer
	}
	if a := ask("let guests in."); !strings.Contains(a.Reply, "Guests on this network can now open") || !n.setting() {
		t.Fatalf("%+v", a)
	}
	if a := ask("guests off"); !strings.HasPrefix(a.Reply, "Guests are kept out") || n.setting() {
		t.Fatalf("%+v", a)
	}
	if a := ask("help"); !strings.Contains(a.Reply, "let guests in") {
		t.Fatalf("the part's help: %+v", a)
	}
	listed := r.server.owner.list()
	if listed[len(listed)-1]["name"] != "set_network" {
		t.Fatal("the part's tool isn't listed:", listed)
	}
	result := r.server.owner.tool(context.Background(), "", "set_network", json.RawMessage(`{"on":true}`))
	if result["isError"] != false || !n.setting() {
		t.Fatal(result)
	}
}

// A version 1 settings file's LAN switch becomes the part's own setting, and the network opens as it said.
func TestAVersion1SettingsNetworkIsTheParts(t *testing.T) {
	t.Setenv("SKALET_ACCOUNT_DIR", filepath.Join(t.TempDir(), "account"))
	data := filepath.Join(t.TempDir(), "data")
	if err := os.MkdirAll(filepath.Join(data, "state"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(data, "state", "settings.json"),
		[]byte(`{"version":1,"name":"skalet-box","lan":true}`), 0o600); err != nil {
		t.Fatal(err)
	}
	n := &network{}
	out := &syncBuffer{}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ready := make(chan *Server, 1)
	done := make(chan error, 1)
	go func() {
		done <- Run(ctx, Options{Data: data, PortSet: true, Out: out, Parts: []*Part{n.part()}, Owner: ownersGate(t)},
			func(s *Server) { ready <- s })
	}()
	select {
	case s := <-ready:
		if !n.setting() || !n.doorOpen() || s.Settings.Get().Kept != nil {
			t.Fatal("the version 1 switch wasn't the part's:", n.setting(), n.doorOpen(), s.Settings.Get().Kept)
		}
	case err := <-done:
		t.Fatal(err)
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
