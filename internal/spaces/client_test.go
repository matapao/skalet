package spaces

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"skalet.app/skalet/internal/jsonrpc"
	"skalet.app/skalet/internal/manifest"
	"skalet.app/skalet/internal/ws"
)

// testApp is an app with an owner and a guests' listener, shared-state-v1 and the binary lane.
func testApp(limits manifest.Limits) App {
	return App{ID: "test", Spaces: &manifest.Spaces{Builtin: []string{"shared-state-v1"}, Binary: true, Limits: limits},
		Listeners: map[string]manifest.Listener{"main": {Audience: "owner"}, "guests": {Audience: "lan"}}}
}

type rig struct {
	k       *Kernel
	address string // ws:// of the front
	origin  string
}

func newRig(t *testing.T, app App) *rig {
	t.Helper()
	k := New()
	t.Cleanup(k.Dispose)
	front := &Front{K: k, App: func() App { return app }, Audience: "owner", Listener: "main",
		Link: func(string, string) string { return "http://127.0.0.1:1/" }}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { front.ServeHTTP(w, r) }))
	t.Cleanup(server.Close)
	return &rig{k: k, address: "ws" + strings.TrimPrefix(server.URL, "http") + "/.skalet/spaces", origin: server.URL}
}

func (r *rig) open(t *testing.T, o Open) *Space {
	t.Helper()
	space, err := r.k.Open(r.app(), o, "owner")
	if err != nil {
		t.Fatal(err)
	}
	return space
}

func (r *rig) app() App { return testApp(manifest.Limits{}) }

// client is a test member: it records what it hears.
type client struct {
	t      *testing.T
	conn   *ws.Conn
	mu     sync.Mutex
	heard  []map[string]any
	binary [][]byte
	kinds  []string // what came, in order: a method, "answer" or "binary"
	wake   chan struct{}
	closed chan struct{}
	id     int64
}

func dial(t *testing.T, r *rig, protocols ...string) *client {
	t.Helper()
	if len(protocols) == 0 {
		protocols = []string{ProtocolJSON}
	}
	conn, err := ws.Dial(context.Background(), r.address, r.origin, protocols, 2<<20, nil)
	if err != nil {
		t.Fatal(err)
	}
	c := &client{t: t, conn: conn, wake: make(chan struct{}, 1), closed: make(chan struct{})}
	go func() {
		defer close(c.closed)
		for {
			kind, data, err := conn.Read(context.Background())
			if err != nil {
				return
			}
			c.mu.Lock()
			if kind == ws.Binary {
				c.binary = append(c.binary, data)
				c.kinds = append(c.kinds, "binary")
			} else {
				var message map[string]any
				_ = json.Unmarshal(data, &message)
				c.heard = append(c.heard, message)
				name, _ := message["method"].(string)
				if name == "" {
					name = "answer"
				}
				c.kinds = append(c.kinds, name)
			}
			c.mu.Unlock()
			select {
			case c.wake <- struct{}{}:
			default:
			}
		}
	}()
	t.Cleanup(conn.CloseNow)
	return c
}

// rpcRequest is a request's bytes, as a member or an app's own server sends one.
func rpcRequest(id int64, method string, params any) []byte {
	data, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params})
	if err != nil {
		panic(err) // every value a test sends encodes
	}
	return data
}

func (c *client) request(method string, params any) {
	c.id++
	if err := c.conn.Write(rpcRequest(c.id, method, params), time.Now().Add(time.Second)); err != nil {
		c.t.Fatal(err)
	}
}

func (c *client) notify(method string, params any) {
	if err := c.conn.Write(jsonrpc.Notification(method, params), time.Now().Add(time.Second)); err != nil {
		c.t.Fatal(err)
	}
}

// expect waits for the first message it hasn't taken that check accepts, and takes it.
func (c *client) expect(check func(map[string]any) bool) map[string]any {
	c.t.Helper()
	deadline := time.After(3 * time.Second)
	for {
		c.mu.Lock()
		for i, message := range c.heard {
			if check(message) {
				c.heard = append(c.heard[:i], c.heard[i+1:]...)
				c.mu.Unlock()
				return message
			}
		}
		c.mu.Unlock()
		select {
		case <-c.wake:
		case <-c.closed:
			c.mu.Lock()
			for i, message := range c.heard {
				if check(message) {
					c.heard = append(c.heard[:i], c.heard[i+1:]...)
					c.mu.Unlock()
					return message
				}
			}
			c.mu.Unlock()
			c.t.Fatalf("closed (%d) before the message came", c.conn.PeerCloseCode())
		case <-deadline:
			c.t.Fatalf("the message never came; heard %v", c.heard)
		}
	}
}

func method(name string) func(map[string]any) bool {
	return func(m map[string]any) bool { return m["method"] == name }
}

func answer(m map[string]any) bool {
	return m["method"] == nil && (m["result"] != nil || m["error"] != nil || m["id"] != nil)
}

func params(m map[string]any) map[string]any {
	p, _ := m["params"].(map[string]any)
	return p
}

// hello joins with an invite and returns the hello's result.
func (c *client) hello(space *Space, name, role string, features ...string) map[string]any {
	c.t.Helper()
	if space == nil {
		c.t.Fatal("no space")
		return nil
	}
	if features == nil {
		features = []string{}
	}
	c.request("space.hello", map[string]any{"protocol": 1, "space": space.ID,
		"credential": map[string]any{"invite": space.invite, "name": name, "role": role}, "features": features})
	reply := c.expect(answer)
	result, ok := reply["result"].(map[string]any)
	if !ok {
		c.t.Fatalf("hello failed: %v", reply)
	}
	c.expect(method("space.state"))
	return result
}
