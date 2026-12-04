package main

import (
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"skalet.app/skalet/internal/manifest"
	"skalet.app/skalet/internal/spaces"
	"skalet.app/skalet/internal/web"
	"skalet.app/skalet/schemas"
)

// The browser tests' Spaces: the Go kernel, served to the test page as an app's front serves it to the app's pages,
// on the page's own origin and behind the Host check every front makes, so the Spaces client reaches it as it reaches
// Skalet. Beside it, under the page's own path, two paths for the tests alone: the contract scenarios
// (test/scenarios/*.json), and a space opened on the kernel for each, as internal/spaces' own runner opens one.

// scenarioApp is the app the test page is a page of, as internal/spaces' tests have theirs: shared-state-v1 and the
// binary lane, within Skalet's default limits.
var scenarioApp = spaces.App{ID: "test",
	Spaces:    &manifest.Spaces{Builtin: []string{"shared-state-v1"}, Binary: true},
	Listeners: map[string]manifest.Listener{"main": {Audience: manifest.Owner}}}

// openBytes bounds an opening's body: a few fields and a rules' config, as an app's front takes it.
const openBytes = 64 << 10

type browserSpaces struct {
	k         *spaces.Kernel
	front     *spaces.Front
	origin    string // the test page's: http://127.0.0.1:<port>
	port      int
	scenarios []byte // [{name, scenario}], in the files' order
}

// newBrowserSpaces starts a kernel for the page served at addr, with the scenarios in folder.
func newBrowserSpaces(addr *net.TCPAddr, folder string) (*browserSpaces, error) {
	files, err := filepath.Glob(filepath.Join(folder, "*.json"))
	if err != nil || len(files) == 0 {
		return nil, errors.Join(errors.New("no scenarios in "+folder), err)
	}
	type named struct {
		Name     string          `json:"name"`
		Scenario json.RawMessage `json:"scenario"`
	}
	list := make([]named, 0, len(files))
	for _, file := range files {
		data, err := os.ReadFile(file) // #nosec G304 -- the repository's own scenarios
		if err != nil {
			return nil, err
		}
		if !json.Valid(data) {
			return nil, errors.New(file + " is not JSON")
		}
		list = append(list, named{strings.TrimSuffix(filepath.Base(file), ".json"), data})
	}
	scenarios, err := json.Marshal(list)
	if err != nil {
		return nil, err
	}
	b := &browserSpaces{k: spaces.New(), origin: "http://" + addr.String(), port: addr.Port, scenarios: scenarios}
	b.front = &spaces.Front{K: b.k, App: func() spaces.App { return scenarioApp }, Audience: manifest.Owner,
		Listener: "main", Link: func(string, string) string { return b.origin + "/" }}
	return b, nil
}

// close closes every space, and the connections in them.
func (b *browserSpaces) close() { b.k.Dispose() }

// routes serves Spaces at /.skalet/spaces, and the tests' own paths under page.
func (b *browserSpaces) routes(mux *http.ServeMux, page string) {
	front := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := web.CheckHost(r, b.port, []string{"127.0.0.1"}); err != nil {
			web.ReplyError(w, err)
			return
		}
		b.front.ServeHTTP(w, r)
	})
	mux.Handle("/.skalet/spaces", front)
	mux.Handle("/.skalet/spaces/", front)
	mux.HandleFunc("GET "+page+"scenarios", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(b.scenarios)
	})
	mux.HandleFunc("POST "+page+"spaces", b.open)
}

// open opens a space for the page that asks, as the owner, with what spaces-open allows. The tests run one at a time,
// so the scenario before is over: once the new space is open, the one before closes.
func (b *browserSpaces) open(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Origin") != b.origin {
		web.ReplyError(w, web.Fail(http.StatusForbidden, "Only the test page opens spaces."))
		return
	}
	data, err := web.ReadJSON(r, openBytes)
	if err != nil {
		web.ReplyError(w, err)
		return
	}
	var o spaces.Open
	if _, err := schemas.Parse("spaces-open", data); err != nil || json.Unmarshal(data, &o) != nil {
		web.ReplyError(w, web.Fail(http.StatusBadRequest, "Send an opening as spaces-open has it."))
		return
	}
	space, failure := b.k.Open(scenarioApp, o, manifest.Owner)
	if failure != nil {
		web.ReplyError(w, web.Fail(http.StatusBadRequest, failure.Message))
		return
	}
	for _, before := range b.k.Spaces(scenarioApp.ID) {
		if before != space {
			b.k.Close(before.ID, "closed", "The next scenario began.")
		}
	}
	web.Reply(w, http.StatusCreated, space.Opened(b.origin+"/"))
}
