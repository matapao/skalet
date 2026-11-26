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
func (f fakeApps) Busy(string, int)           {}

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
	if strings.HasPrefix(local.Address(), "tcp:") {
		network, address = "tcp", strings.TrimPrefix(local.Address(), "tcp:")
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
