package spaces

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"skalet.app/skalet/internal/jsonrpc"
	"skalet.app/skalet/internal/manifest"
	"skalet.app/skalet/schemas"
)

type fakeApps struct{ app App }

func (f fakeApps) App(id string) (App, bool)  { return f.app, id == f.app.ID }
func (f fakeApps) Link(string, string) string { return "http://127.0.0.1:1/join" }
func (f fakeApps) Status(string, int, int)    {}

// service is a test app service on the local socket: it reads Skalet's lines and answers its requests.
type service struct {
	t     *testing.T
	conn  net.Conn
	lines chan *jsonrpc.Message
	id    int64
}

func connect(t *testing.T, local *Local, app string) *service {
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
	s := &service{t: t, conn: conn, lines: make(chan *jsonrpc.Message, 64)}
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
	if reply := s.call("app.hello", map[string]any{"token": local.Token(app), "protocol": 1}); reply.Error != nil {
		t.Fatal(reply.Error)
	}
	return s
}

func (s *service) write(line []byte) {
	if _, err := s.conn.Write(append(line, '\n')); err != nil {
		s.t.Fatal(err)
	}
}

// call sends a request and returns its answer, handing Skalet's own requests meanwhile to answerRules.
func (s *service) call(method string, params any) *jsonrpc.Message {
	s.t.Helper()
	s.id++
	s.write(jsonrpc.Request(s.id, method, params))
	for {
		m := s.next(func(m *jsonrpc.Message) bool { return true })
		if m.Method == "rules.create" {
			s.write(jsonrpc.Result(m.ID, map[string]any{}))
			continue
		}
		if m.Method == "" {
			return m
		}
	}
}

func (s *service) next(want func(*jsonrpc.Message) bool) *jsonrpc.Message {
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

func TestRulesInTheAppsOwnService(t *testing.T) {
	app := App{ID: "counter", Spaces: &manifest.Spaces{Rules: []string{"counter-v1"}},
		Listeners: map[string]manifest.Listener{"main": {Audience: "owner"}}}
	r := newRig(t, app)
	local, err := r.k.Listen(context.Background(), t.TempDir(), fakeApps{app}, func() string { return "http://127.0.0.1:1/.skalet/mcp" })
	if err != nil {
		t.Fatal(err)
	}
	defer local.Close()
	svc := connect(t, local, "counter")
	if reply := svc.call("rules.provide", map[string]any{"ids": []string{"counter-v1"}}); reply.Error != nil {
		t.Fatal(reply.Error)
	}
	if reply := svc.call("rules.provide", map[string]any{"ids": []string{"chess-v1"}}); reply.Error == nil {
		t.Fatal("an app provided rules its manifest doesn't name")
	}
	reply := svc.call("space.open", map[string]any{"rules": "counter-v1", "listener": "main"})
	var opened Opened
	if reply.Error != nil || json.Unmarshal(reply.Result, &opened) != nil || !strings.Contains(opened.Link, "#skalet.space=") {
		t.Fatal(reply.Error, string(reply.Result))
	}
	space := r.k.Get(opened.Space)
	if space == nil {
		t.Fatal("the opened space isn't there")
		return
	}
	a := dial(t, r)
	a.hello(space, "Kari", Participant)
	join := svc.next(func(m *jsonrpc.Message) bool { return m.Method == "rules.join" })
	var joined struct {
		Member struct{ ID string } `json:"member"`
	}
	_ = json.Unmarshal(join.Params, &joined)
	a.notify("space.act", map[string]any{"seq": 1, "action": map[string]any{"add": 2}})
	act := svc.next(func(m *jsonrpc.Message) bool { return m.Method == "rules.act" })
	if !strings.Contains(string(act.Params), `"add":2`) || !strings.Contains(string(act.Params), joined.Member.ID) {
		t.Fatal(string(act.Params))
	}
	svc.write(jsonrpc.Notification("space.publish", map[string]any{"space": space.ID, "state": map[string]int{"count": 2}}))
	a.expect(func(m map[string]any) bool {
		return m["method"] == "space.state" && strings.Contains(asJSON(m), `"count":2`)
	})
	svc.write(jsonrpc.Notification("space.reject", map[string]any{"space": space.ID, "member": joined.Member.ID, "seq": 1,
		"code": "invalid-action", "message": "Not a number."}))
	if p := params(a.expect(method("space.rejected"))); p["message"] != "Not a number." {
		t.Fatal(p)
	}
	// Another app's token reaches nothing.
	if _, err := r.k.Open(App{ID: "other", Listeners: app.Listeners}, Open{Listener: "main"}, "app"); err != nil {
		t.Fatal(err)
	}
	reply = svc.call("space.info", map[string]any{"space": "000000000000"})
	if reply.Error == nil {
		t.Fatal("an app read a space that isn't its own")
	}
}

// statuses hands on what the local socket says each app reports of itself, as the manager would keep it.
type statuses struct {
	fakeApps
	mu    sync.Mutex
	heard chan string
}

func (s *statuses) Status(app string, busy, needs int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.heard <- fmt.Sprintf("%s:%d/%d", app, busy, needs)
}

// next is the next status the manager heard, within a limit on the wait.
func (s *statuses) next(t *testing.T) string {
	t.Helper()
	select {
	case heard := <-s.heard:
		return heard
	case <-time.After(3 * time.Second):
		t.Fatal("no status came")
		return ""
	}
}

// An app with no Spaces in its manifest reaches the local socket too, to say how it is: what it reports is held to its
// schema and ends with its connection, and rules stay its manifest's to name.
func TestAnAppSaysHowItIsAndTakesItBackAsItGoes(t *testing.T) {
	app := App{ID: "plain", Listeners: map[string]manifest.Listener{"main": {Audience: "owner"}}}
	r := newRig(t, app)
	apps := &statuses{fakeApps: fakeApps{app}, heard: make(chan string, 16)}
	local, err := r.k.Listen(context.Background(), t.TempDir(), apps, func() string { return "" })
	if err != nil {
		t.Fatal(err)
	}
	defer local.Close()
	svc := connect(t, local, "plain")
	if reply := svc.call("app.status", map[string]any{"busy": 2, "needs": 1}); reply.Error != nil {
		t.Fatal(reply.Error)
	}
	if reply := svc.call("app.status", map[string]any{"busy": StatusMost}); reply.Error != nil {
		t.Fatal(reply.Error)
	}
	for _, refused := range []any{
		map[string]any{"busy": StatusMost + 1}, map[string]any{"needs": -1}, map[string]any{"busy": "2"},
		map[string]any{"busy": 1, "waiting": 3}, []int{1},
	} {
		if reply := svc.call("app.status", refused); reply.Error == nil || reply.Error.Code != jsonrpc.InvalidParams {
			t.Fatalf("app.status took %v", refused)
		}
	}
	// A space with no rules relays for any app, as ever; rules are the manifest's to name.
	if reply := svc.call("space.open", map[string]any{"rules": "counter-v1", "listener": "main"}); reply.Error == nil {
		t.Fatal("an app whose manifest has no Spaces opened a space with rules")
	}
	if reply := svc.call("rules.provide", map[string]any{"ids": []string{"counter-v1"}}); reply.Error == nil {
		t.Fatal("an app whose manifest has no Spaces provided rules")
	}
	for _, want := range []string{"plain:2/1", fmt.Sprintf("plain:%d/0", StatusMost)} {
		if got := apps.next(t); got != want {
			t.Fatalf("the manager heard %s, not %s", got, want)
		}
	}
	_ = svc.conn.Close()
	if got := apps.next(t); got != "plain:0/0" {
		t.Fatal("the app's status outlived its connection:", got)
	}
}

// The largest count an app may report is the schema's, which says why.
func TestStatusMostIsTheSchemas(t *testing.T) {
	var schema struct {
		Properties map[string]struct {
			Maximum int `json:"maximum"`
		} `json:"properties"`
	}
	source, err := schemas.Source("app-status")
	if err != nil || json.Unmarshal(source, &schema) != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"busy", "needs"} {
		if schema.Properties[field].Maximum != StatusMost {
			t.Fatalf("%s's maximum is %d, StatusMost %d", field, schema.Properties[field].Maximum, StatusMost)
		}
	}
}
