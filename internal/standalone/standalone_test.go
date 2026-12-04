package standalone

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"skalet.app/skalet/internal/manifest"
	"skalet.app/skalet/internal/ws"
)

const game = `{"manifest":"app.v0","id":"game","name":"Game","version":"0.1.0","description":"A game that hosts itself.",
"requires":{"skalet":">=0.1.0"},"run":{"static":{"root":"web"}},
"listeners":{"editor":{"audience":"owner"},"player":{"audience":"lan"}},
"spaces":{"builtin":["shared-state-v1"],"open":["owner","lan"],"join":{"player":"/join"}}}`

// proxied are the headers the app's proxy adds to what it passes on.
func proxied(started Started, listener string) map[string]string {
	return map[string]string{"x-skalet-proxy": started.Token, "x-skalet-listener": listener,
		"x-forwarded-host": "192.168.1.10:4174", "x-forwarded-for": "192.168.1.20"}
}

func start(t *testing.T) Started {
	t.Helper()
	started, err := launch(t, game)
	if err != nil {
		t.Fatal(err)
	}
	return started
}

// launch runs Spaces for an app, and returns its start line, or at once why it never came: a Run that ends first (a
// listener refused, a manifest without spaces) closes the pipe the line comes by.
func launch(t *testing.T, source string) (Started, error) {
	t.Helper()
	m, err := manifest.Parse([]byte(source))
	if err != nil {
		return Started{}, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	reader, writer := io.Pipe()
	done := make(chan error, 1)
	go func() {
		err := Run(ctx, Options{Manifest: m, Out: writer})
		_ = writer.CloseWithError(err)
		done <- err
	}()
	line, err := bufio.NewReader(reader).ReadString('\n')
	if err != nil {
		cancel()
		if ran := <-done; ran != nil {
			err = ran // Run's own, as the pipe brought it
		}
		return Started{}, err
	}
	t.Cleanup(func() {
		cancel()
		if err := <-done; err != nil {
			t.Error(err)
		}
	})
	go func() { _, _ = io.Copy(io.Discard, reader) }()
	var started Started
	if err := json.Unmarshal([]byte(line), &started); err != nil || started.Token == "" || !strings.HasPrefix(started.Spaces, "http://127.0.0.1:") {
		return Started{}, fmt.Errorf("the start line %q: %w", line, err)
	}
	return started, nil
}

// A start that fails says why at once, rather than leave the test waiting for a line until its time runs out.
func TestAStartThatFailsSaysSoAtOnce(t *testing.T) {
	without := strings.Replace(game, `,
"spaces":{"builtin":["shared-state-v1"],"open":["owner","lan"],"join":{"player":"/join"}}`, "", 1)
	if without == game {
		t.Fatal("the test's manifest kept its spaces")
	}
	if _, err := launch(t, without); err == nil || !strings.Contains(err.Error(), "no spaces block") {
		t.Fatal("the start that failed said:", err)
	}
}

func call(t *testing.T, method, address, body string, header map[string]string) (int, string) {
	t.Helper()
	request, err := http.NewRequestWithContext(context.Background(), method, address, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	for name, value := range header {
		request.Header.Set(name, value)
	}
	if body != "" {
		request.Header.Set("content-type", "application/json")
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = response.Body.Close() }()
	data, _ := io.ReadAll(response.Body)
	return response.StatusCode, string(data)
}

// appServer is the app's own server on the kernel's local socket.
func appServer(t *testing.T, started Started) func(method string, params any) map[string]any {
	t.Helper()
	network, address, _ := strings.Cut(started.Socket, ":") // unix:<path>, or tcp:127.0.0.1:<port> on Windows
	conn, err := (&net.Dialer{}).DialContext(context.Background(), network, address)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	lines := bufio.NewScanner(conn)
	id := 0
	return func(method string, params any) map[string]any {
		id++
		line, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params})
		if _, err := conn.Write(append(line, '\n')); err != nil {
			t.Fatal(err)
		}
		_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
		for lines.Scan() {
			var reply map[string]any
			if json.Unmarshal(lines.Bytes(), &reply) == nil && reply["id"] == float64(id) {
				return reply
			}
		}
		t.Fatal("no answer to", method)
		return nil
	}
}

func TestAnAppHostsItsOwnSpaces(t *testing.T) {
	started := start(t)
	if status, _ := call(t, "GET", started.Spaces+"/health", "", nil); status != 200 {
		t.Fatal("health:", status)
	}
	// Only through the app's proxy, by one of its listeners.
	if status, _ := call(t, "GET", started.Spaces+"/.skalet/spaces.js", "", nil); status != 403 {
		t.Fatal("the Spaces client without the app's token:", status)
	}
	if status, _ := call(t, "GET", started.Spaces+"/.skalet/spaces.js", "", proxied(started, "nowhere")); status != 403 {
		t.Fatal("a listener the app hasn't:", status)
	}
	if status, body := call(t, "GET", started.Spaces+"/.skalet/net.js", "", proxied(started, "player")); status != 200 || !strings.Contains(body, "sync") {
		t.Fatal("net.js through the proxy:", status, len(body))
	}
	// The app's server opens a session; its link is the player listener's, as the proxy forwarded its host.
	ask := appServer(t, started)
	if reply := ask("app.hello", map[string]any{"token": started.Token, "protocol": 1}); reply["error"] != nil {
		t.Fatal(reply)
	}
	reply := ask("space.open", map[string]any{"rules": "shared-state-v1", "listener": "player", "code": true})
	opened, _ := reply["result"].(map[string]any)
	link, _ := opened["link"].(string)
	code, _ := opened["code"].(string)
	if !strings.HasPrefix(link, "http://192.168.1.10:4174/join#skalet.space=") || len(code) != 4 {
		t.Fatal(reply)
	}
	// A guest's page joins through the proxy, and acts.
	fragment, _ := url.ParseQuery(link[strings.Index(link, "#")+1:])
	header := http.Header{}
	for name, value := range proxied(started, "player") {
		header.Set(name, value)
	}
	conn, err := ws.Dial(context.Background(), strings.Replace(started.Spaces, "http:", "ws:", 1)+"/.skalet/spaces",
		"http://192.168.1.10:4174", []string{"skalet.spaces.v1.json"}, 1<<20, header)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(conn.CloseNow)
	hello, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "space.hello", "params": map[string]any{
		"protocol": 1, "space": fragment.Get("skalet.space"), "features": []string{},
		"credential": map[string]any{"invite": fragment.Get("skalet.invite"), "name": "Kari", "role": "participant"}}})
	act, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "method": "space.act", "params": map[string]any{"seq": 1, "action": "hi"}})
	deadline := time.Now().Add(3 * time.Second)
	if err := conn.Write(hello, deadline); err != nil {
		t.Fatal(err)
	}
	acted, seen := false, ""
	for !strings.Contains(seen, `"hi"`) {
		_, data, err := conn.Read(context.Background())
		if err != nil {
			t.Fatal("the socket ended:", err, seen)
		}
		seen = string(data)
		if strings.Contains(seen, `"result"`) && !acted {
			acted = true
			if err := conn.Write(act, deadline); err != nil {
				t.Fatal(err)
			}
		}
	}
	// The app's own code box gives a place by the code, on the player listener only.
	body := `{"code":"` + code + `","name":"Ola"}`
	if status, answer := call(t, "POST", started.Spaces+"/.skalet/spaces/join", body, proxied(started, "player")); status != 200 ||
		!strings.Contains(answer, `"url":"http://192.168.1.10:4174/join#skalet.space=`) || !strings.Contains(answer, "skalet.ticket=") {
		t.Fatal(status, answer)
	}
	if status, _ := call(t, "POST", started.Spaces+"/.skalet/spaces/join", body, proxied(started, "editor")); status != 404 {
		t.Fatal("a code joined by another listener:", status)
	}
}
