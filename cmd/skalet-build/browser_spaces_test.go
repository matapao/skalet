package main

import (
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// The browser tests' page reaches Spaces as an app's page reaches its front: the kernel's own handler on the page's
// origin, behind the Host and Origin checks; beside it, the scenarios and a space opened for each, for the page alone.
func TestTheBrowserTestsReachSpacesAsAnAppsPage(t *testing.T) {
	mux := http.NewServeMux()
	server := httptest.NewUnstartedServer(mux)
	tcp, _ := server.Listener.Addr().(*net.TCPAddr)
	b, err := newBrowserSpaces(tcp, filepath.Join("..", "..", "test", "scenarios"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(b.close)
	b.routes(mux, "/page/")
	server.Start()
	t.Cleanup(server.Close)
	call := func(method, path, host, origin, body string, header map[string]string) (int, string) {
		t.Helper()
		r, err := http.NewRequestWithContext(t.Context(), method, server.URL+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		r.Host, r.Header = host, http.Header{}
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		if body != "" {
			r.Header.Set("Content-Type", "application/json")
		}
		for name, value := range header {
			r.Header.Set(name, value)
		}
		response, err := server.Client().Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = response.Body.Close() }()
		data, _ := io.ReadAll(response.Body)
		return response.StatusCode, string(data)
	}
	host := tcp.String()

	files, _ := filepath.Glob(filepath.Join("..", "..", "test", "scenarios", "*.json"))
	status, body := call("GET", "/page/scenarios", host, "", "", nil)
	var served []struct {
		Name     string `json:"name"`
		Scenario struct {
			Runners []string `json:"runners"`
		} `json:"scenario"`
	}
	if status != http.StatusOK || json.Unmarshal([]byte(body), &served) != nil || len(served) != len(files) {
		t.Fatalf("the scenarios: %d %s", status, body)
	}
	if served[0].Name != strings.TrimSuffix(filepath.Base(files[0]), ".json") || len(served[0].Scenario.Runners) == 0 {
		t.Errorf("the first scenario: %+v", served[0])
	}

	page := server.URL
	opening := `{"rules":"shared-state-v1","listener":"main","binary":true,"members":{"participants":2}}`
	type space struct{ Space, Link string }
	open := func() (opened space) {
		t.Helper()
		status, body := call("POST", "/page/spaces", host, page, opening, nil)
		if status != http.StatusCreated || json.Unmarshal([]byte(body), &opened) != nil ||
			!strings.HasPrefix(opened.Link, page+"/#skalet.space="+opened.Space+"&skalet.invite=") {
			t.Fatalf("opening a space: %d %s", status, body)
		}
		return opened
	}
	// One scenario at a time: the next one's space closes the one before.
	before, opened := open(), open()
	if b.k.Get(before.Space) != nil || b.k.Get(opened.Space) == nil {
		t.Error("the space before is still open, or the new one isn't")
	}
	invite := map[string]string{"Authorization": "Bearer " + opened.Link[strings.LastIndex(opened.Link, "=")+1:]}
	summary, elsewhere := "/.skalet/spaces/"+opened.Space, "http://127.0.0.1:1"
	upgrade := map[string]string{"Connection": "Upgrade", "Upgrade": "websocket", "Sec-WebSocket-Version": "13",
		"Sec-WebSocket-Key": "dGhlIHNhbXBsZSBub25jZQ==", "Sec-WebSocket-Protocol": "skalet.spaces.v1.json"}
	for _, c := range []struct {
		what, method, path, host, origin, body string
		header                                 map[string]string
		want                                   int
	}{
		{"an opening from another origin", "POST", "/page/spaces", host, elsewhere, opening, nil, 403},
		{"an opening spaces-open refuses", "POST", "/page/spaces", host, page, `{"listener":"main"}`, nil, 400},
		{"an opening for a listener the app lacks", "POST", "/page/spaces", host, page,
			`{"rules":null,"listener":"guests"}`, nil, 400},
		{"the space's summary, for its invite", "GET", summary, host, "", "", invite, 200},
		{"the summary by another Host", "GET", summary, "localhost:" + strconv.Itoa(tcp.Port), "", "", invite, 403},
		{"a socket from another origin", "GET", "/.skalet/spaces", host, elsewhere, "", upgrade, 403},
	} {
		if status, body := call(c.method, c.path, c.host, c.origin, c.body, c.header); status != c.want {
			t.Errorf("%s: %d %s, want %d", c.what, status, body, c.want)
		}
	}
}

// Without scenarios, the browser tests don't start.
func TestTheBrowserTestsNeedTheScenarios(t *testing.T) {
	empty := t.TempDir()
	if _, err := newBrowserSpaces(&net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 1}, empty); err == nil {
		t.Error("an empty folder of scenarios was taken")
	}
	if err := os.WriteFile(filepath.Join(empty, "broken.json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := newBrowserSpaces(&net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 1}, empty); err == nil {
		t.Error("a scenario that isn't JSON was taken")
	}
}
