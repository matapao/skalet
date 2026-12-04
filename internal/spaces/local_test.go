package spaces

import (
	"bufio"
	"context"
	"encoding/json"
	"net"
	"strings"
	"testing"
	"time"

	"skalet.app/skalet/internal/jsonrpc"
	"skalet.app/skalet/internal/manifest"
)

type fakeApps struct{ app App }

func (f fakeApps) App(id string) (App, bool)  { return f.app, id == f.app.ID }
func (f fakeApps) Link(string, string) string { return "http://127.0.0.1:1/join" }

// appServer is a test app's own server on the local socket: it reads Skalet's lines.
type appServer struct {
	t     *testing.T
	conn  net.Conn
	lines chan *jsonrpc.Message
	id    int64
}

func connect(t *testing.T, local *Local) *appServer {
	t.Helper()
	address := strings.TrimPrefix(local.Address(), "unix:")
	network := "unix"
	if rest, ok := strings.CutPrefix(local.Address(), "tcp:"); ok {
		network, address = "tcp", rest
	}
	conn, err := (&net.Dialer{}).DialContext(context.Background(), network, address)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	s := &appServer{t: t, conn: conn, lines: make(chan *jsonrpc.Message, 64)}
	go func() {
		scanner := bufio.NewScanner(conn)
		scanner.Buffer(make([]byte, 64<<10), 1<<20)
		for scanner.Scan() {
			if m, err := jsonrpc.Parse(scanner.Bytes()); err == nil {
				s.lines <- m
			}
		}
		close(s.lines)
	}()
	if reply := s.call("app.hello", map[string]any{"token": local.Token("test"), "protocol": 1}); reply.Error != nil {
		t.Fatal(reply.Error)
	}
	return s
}

func (s *appServer) write(line []byte) {
	if _, err := s.conn.Write(append(line, '\n')); err != nil {
		s.t.Fatal(err)
	}
}

// call sends a request and returns its answer.
func (s *appServer) call(method string, params any) *jsonrpc.Message {
	s.t.Helper()
	s.id++
	s.write(rpcRequest(s.id, method, params))
	return s.next(func(m *jsonrpc.Message) bool { return m.Method == "" })
}

func (s *appServer) next(want func(*jsonrpc.Message) bool) *jsonrpc.Message {
	s.t.Helper()
	timeout := time.After(3 * time.Second)
	for {
		select {
		case m, ok := <-s.lines:
			if !ok {
				s.t.Fatal("the socket closed")
			}
			if want(m) {
				return m
			}
		case <-timeout:
			s.t.Fatal("no such line came")
		}
	}
}

// The local socket reaches its app's own spaces alone, opens them with the rules its manifest names, and drops an
// answer, as Skalet asks the app nothing.
func TestTheLocalSocketReachesItsAppsSpacesAlone(t *testing.T) {
	app := testApp(manifest.Limits{})
	r := newRig(t, app)
	local, err := r.k.Listen(context.Background(), t.TempDir(), fakeApps{app}, func() string { return "http://127.0.0.1:1/.skalet/mcp" })
	if err != nil {
		t.Fatal(err)
	}
	defer local.Close()
	svc := connect(t, local)
	reply := svc.call("space.open", map[string]any{"rules": "shared-state-v1", "listener": "main"})
	var opened Opened
	if reply.Error != nil || json.Unmarshal(reply.Result, &opened) != nil || !strings.Contains(opened.Link, "#skalet.space=") {
		t.Fatal(reply.Error, string(reply.Result))
	}
	if reply := svc.call("space.open", map[string]any{"rules": "counter-v1", "listener": "main"}); reply.Error == nil {
		t.Fatal("an app opened a space with rules its manifest doesn't name")
	}
	svc.write(jsonrpc.Result(json.RawMessage("7"), map[string]any{})) // an answer to nothing
	if reply := svc.call("space.info", map[string]any{"space": opened.Space}); reply.Error != nil {
		t.Fatal(reply.Error)
	}
	for _, gone := range []string{"rules.provide", "app.status", "space.publish", "space.reject"} {
		if reply := svc.call(gone, map[string]any{"space": opened.Space}); reply.Error == nil {
			t.Fatalf("%s answered", gone)
		}
	}
	if reply := svc.call("space.list", nil); reply.Error != nil || !strings.Contains(string(reply.Result), opened.Space) {
		t.Fatal(reply.Error, string(reply.Result))
	}
	// Another app's space is out of reach.
	other, failure := r.k.Open(App{ID: "other", Listeners: app.Listeners}, Open{Listener: "main"}, "app")
	if failure != nil {
		t.Fatal(failure)
	}
	if reply := svc.call("space.info", map[string]any{"space": other.ID}); reply.Error == nil {
		t.Fatal("an app read a space that isn't its own")
	}
}

// The first line is app.hello with the app's own token: anything else ends the connection.
func TestTheLocalSocketAsksForTheAppsToken(t *testing.T) {
	app := testApp(manifest.Limits{})
	r := newRig(t, app)
	local, err := r.k.Listen(context.Background(), t.TempDir(), fakeApps{app}, func() string { return "" })
	if err != nil {
		t.Fatal(err)
	}
	defer local.Close()
	for _, hello := range []map[string]any{{"token": "nobody's", "protocol": 1}, {"token": local.Token("test"), "protocol": 2}} {
		address := strings.TrimPrefix(local.Address(), "unix:")
		network := "unix"
		if rest, ok := strings.CutPrefix(local.Address(), "tcp:"); ok {
			network, address = "tcp", rest
		}
		conn, err := (&net.Dialer{}).DialContext(context.Background(), network, address)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := conn.Write(append(rpcRequest(1, "app.hello", hello), '\n')); err != nil {
			t.Fatal(err)
		}
		_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
		lines := bufio.NewScanner(conn)
		for lines.Scan() { // a refusal, if it comes before the connection ends
			if !strings.Contains(lines.Text(), `"error"`) {
				t.Fatalf("%v: %s", hello, lines.Text())
			}
		}
		if err := lines.Err(); err != nil {
			t.Fatalf("%v: the connection didn't end: %v", hello, err)
		}
		_ = conn.Close()
	}
}
