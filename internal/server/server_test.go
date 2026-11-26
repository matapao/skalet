package server

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"skalet.app/skalet/schemas"
)

// syncBuffer collects what a running Skalet prints, read while it runs.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

type running struct {
	server *Server
	out    *syncBuffer
	stop   func()
	data   string
}

func start(t *testing.T) *running {
	t.Helper()
	t.Setenv("SKALET_ACCOUNT_DIR", filepath.Join(t.TempDir(), "account"))
	data := filepath.Join(t.TempDir(), "data")
	out := &syncBuffer{}
	ctx, cancel := context.WithCancel(context.Background())
	ready := make(chan *Server, 1)
	done := make(chan error, 1)
	go func() { done <- Run(ctx, Options{Data: data, PortSet: true, Out: out}, func(s *Server) { ready <- s }) }()
	select {
	case s := <-ready:
		r := &running{server: s, out: out, data: data}
		r.stop = func() {
			cancel()
			if err := <-done; err != nil {
				t.Error(err)
			}
		}
		t.Cleanup(func() {
			if ctx.Err() == nil {
				r.stop()
			}
		})
		return r
	case err := <-done:
		cancel()
		t.Fatal(err)
	case <-time.After(10 * time.Second):
		cancel()
		t.Fatal("Skalet did not start")
	}
	return nil
}

func (r *running) url(path string) string {
	return "http://127.0.0.1:" + strconv.Itoa(r.server.LauncherPort()) + path
}

func send(t *testing.T, method, url string, body string, header map[string]string) (reply, string) {
	t.Helper()
	request, err := http.NewRequestWithContext(context.Background(), method, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if body != "" {
		request.Header.Set("content-type", "application/json")
	}
	for name, value := range header {
		if name == "Host" {
			request.Host = value
		} else {
			request.Header.Set(name, value)
		}
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = response.Body.Close() }()
	data, _ := io.ReadAll(response.Body)
	return reply{response.StatusCode, response.Header}, string(data)
}

// reply is what a test reads of a response, its body read and closed.
type reply struct {
	StatusCode int
	Header     http.Header
}

func TestStartLineHealthAndDiscovery(t *testing.T) {
	r := start(t)
	line := strings.TrimSpace(r.out.String())
	if _, err := schemas.Parse("start", []byte(line)); err != nil {
		t.Fatalf("%s: %v", line, err)
	}
	response, body := send(t, "GET", r.url("/.well-known/skalet"), "", nil)
	if response.StatusCode != 200 {
		t.Fatal(response.StatusCode, body)
	}
	if _, err := schemas.Parse("discovery", []byte(body)); err != nil {
		t.Fatalf("%s: %v", body, err)
	}
	response, body = send(t, "GET", r.url("/"), "", nil)
	if response.StatusCode != 200 || !strings.Contains(body, "launcher/app.js") ||
		!strings.Contains(response.Header.Get("content-security-policy"), "frame-ancestors 'none'") {
		t.Fatal(response.StatusCode, response.Header, body)
	}
}

func TestTheLauncherRefusesOtherHostsAndOrigins(t *testing.T) {
	r := start(t)
	if response, _ := send(t, "GET", r.url("/api/health"), "", map[string]string{"Host": "evil.example"}); response.StatusCode != 403 {
		t.Fatal("another host name was answered:", response.StatusCode)
	}
	other := map[string]string{"Origin": "http://127.0.0.1:4111"}
	if response, _ := send(t, "POST", r.url("/api/settings"), `{"lan":true}`, other); response.StatusCode != 403 {
		t.Fatal("another origin changed the settings:", response.StatusCode)
	}
}

func TestTheLANSwitchOpensAndClosesTheDoor(t *testing.T) {
	r := start(t)
	response, body := send(t, "POST", r.url("/api/settings"), `{"lan":true}`, nil)
	if response.StatusCode != 200 || r.server.DoorPort() == 0 || !strings.Contains(body, `"door":"http://`) {
		t.Fatal(response.StatusCode, body)
	}
	door := "http://127.0.0.1:" + strconv.Itoa(r.server.DoorPort())
	if response, body := send(t, "GET", door+"/api/door", "", nil); response.StatusCode != 200 || !strings.Contains(body, `"apps":[]`) {
		t.Fatal(response.StatusCode, body)
	}
	if response, _ := send(t, "POST", r.url("/api/settings"), `{"lan":false}`, nil); response.StatusCode != 200 {
		t.Fatal(response.StatusCode)
	}
	if r.server.DoorPort() != 0 {
		t.Fatal("the door stayed open")
	}
	saved, err := os.ReadFile(filepath.Join(r.data, "state", "settings.json")) // #nosec G304 -- the test's folder
	if err != nil || !strings.Contains(string(saved), `"lan": false`) {
		t.Fatal(string(saved), err)
	}
}

func TestASecondStartPointsAtTheFirst(t *testing.T) {
	r := start(t)
	// A second Skalet is another process: the claim says so, with the parent's PID, which is alive. (A claim with
	// this process's own PID and another boot is stale, as after a reboot.)
	claim := filepath.Join(r.data, "service.json")
	owner := map[string]any{}
	data, err := os.ReadFile(claim) // #nosec G304 -- the test's folder
	if err != nil || json.Unmarshal(data, &owner) != nil {
		t.Fatal(string(data), err)
	}
	owner["pid"] = os.Getppid()
	data, _ = json.Marshal(owner)
	if err := os.WriteFile(claim, data, 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var out bytes.Buffer
	if err := Run(ctx, Options{Data: r.data, PortSet: true, Out: &out}, nil); err != nil {
		t.Fatal(err)
	}
	if ctx.Err() != nil {
		t.Fatal("the second start ran instead of pointing at the first")
	}
	var line Existing
	if err := json.Unmarshal(out.Bytes(), &line); err != nil || !line.Existing || line.Launcher != r.url("") {
		t.Fatalf("%s %v", out.String(), err)
	}
	if _, err := schemas.Parse("start", bytes.TrimSpace(out.Bytes())); err != nil {
		t.Fatal(err)
	}
}

func TestStoppingReleasesTheFolder(t *testing.T) {
	r := start(t)
	r.stop()
	if _, err := os.Stat(filepath.Join(r.data, "service.json")); !os.IsNotExist(err) {
		t.Fatal("the claim stayed after Skalet stopped")
	}
}

func TestTheDoorAnswersItsOwnNetworkOnly(t *testing.T) {
	r := start(t)
	request := httptest.NewRequestWithContext(context.Background(), "GET", "/api/door", nil)
	request.Host = "127.0.0.1:" + strconv.Itoa(r.server.DoorPort())
	request.RemoteAddr = "8.8.8.8:5000"
	recorder := httptest.NewRecorder()
	r.server.Door.ServeHTTP(recorder, request)
	if recorder.Code != 403 {
		t.Fatal("a public address reached the door:", recorder.Code)
	}
	request.RemoteAddr = "192.168.1.20:5000"
	request.Host = "evil.example"
	recorder = httptest.NewRecorder()
	r.server.Door.ServeHTTP(recorder, request)
	if recorder.Code != 403 {
		t.Fatal("another host name reached the door:", recorder.Code)
	}
}
