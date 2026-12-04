package spaces

import (
	"bufio"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"time"

	"skalet.app/skalet/internal/jsonrpc"
	"skalet.app/skalet/schemas"
)

// LocalApps is what the local socket reads of the apps it serves.
type LocalApps interface {
	App(id string) (App, bool)
	// Link is a listener's address for other devices, with its join path.
	Link(app, listener string) string
}

// Local is the local socket an app that hosts itself reaches Spaces by (skalet spaces, internal/standalone): a Unix
// socket in a folder of its own, or loopback TCP on Windows. Newline-delimited JSON-RPC 2.0. The first line is
// app.hello with the app's own token, and the connection then reaches its app's spaces alone.
type Local struct {
	k        *Kernel
	apps     LocalApps
	mcpURL   func() string
	listener net.Listener
	address  string
	mu       sync.Mutex
	tokens   map[string]string // app id → its token
}

// Listen opens the local socket in dir.
func (k *Kernel) Listen(ctx context.Context, dir string, apps LocalApps, mcpURL func() string) (*Local, error) {
	l := &Local{k: k, apps: apps, mcpURL: mcpURL, tokens: map[string]string{}}
	var err error
	if runtime.GOOS == "windows" {
		l.listener, err = (&net.ListenConfig{}).Listen(ctx, "tcp4", "127.0.0.1:0")
		if err == nil {
			l.address = "tcp:" + l.listener.Addr().String()
		}
	} else {
		path := filepath.Join(dir, "spaces.sock")
		if len(path) > 100 { // a Unix socket's path is short: 104 bytes on macOS
			if dir, err = os.MkdirTemp("/tmp", "skalet-"); err != nil {
				return nil, err
			}
			path = filepath.Join(dir, "spaces.sock")
		}
		if made := os.MkdirAll(filepath.Dir(path), 0o700); made != nil {
			return nil, made
		}
		_ = os.Remove(path) // a socket a Skalet that crashed left behind
		l.listener, err = (&net.ListenConfig{}).Listen(ctx, "unix", path)
		if err == nil {
			l.address = "unix:" + path
			err = os.Chmod(path, 0o600)
		}
	}
	if err != nil {
		return nil, err
	}
	go l.accept(ctx)
	return l, nil
}

// Address is where the socket is: unix:<path>, or tcp:127.0.0.1:<port>.
func (l *Local) Address() string { return l.address }

// Token is an app's token, made once per run of Skalet.
func (l *Local) Token(app string) string {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.tokens[app] == "" {
		l.tokens[app] = secret()
	}
	return l.tokens[app]
}

// Close stops taking connections.
func (l *Local) Close() { _ = l.listener.Close() }

func (l *Local) accept(ctx context.Context) {
	for {
		conn, err := l.listener.Accept()
		if err != nil {
			return
		}
		go l.serve(ctx, conn)
	}
}

// localConn is one connection of the app's: its writer drains a queue, so a space never waits on it.
type localConn struct {
	conn net.Conn
	out  chan []byte
	quit chan struct{}
	gone atomic.Bool
	app  string
}

// send queues a line for the app, unless the connection is gone. An app that doesn't read its socket loses it.
func (c *localConn) send(message []byte) {
	if c.gone.Load() {
		return
	}
	select {
	case c.out <- message:
	case <-c.quit:
	default:
		c.drop()
	}
}

func (c *localConn) drop() {
	if !c.gone.Swap(true) {
		close(c.quit)
		_ = c.conn.Close()
	}
}

func (l *Local) serve(ctx context.Context, conn net.Conn) {
	c := &localConn{conn: conn, out: make(chan []byte, 4096), quit: make(chan struct{})}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			select {
			case <-c.quit:
				return
			case message := <-c.out:
				_ = conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
				if _, err := conn.Write(append(message, '\n')); err != nil {
					c.drop()
					return
				}
			}
		}
	}()
	defer func() {
		c.drop()
		<-done
	}()
	lines := bufio.NewScanner(conn)
	lines.Buffer(make([]byte, 64<<10), 1<<20)
	_ = conn.SetReadDeadline(time.Now().Add(helloTime))
	for lines.Scan() {
		message, err := jsonrpc.Parse(lines.Bytes())
		if err != nil {
			c.send(jsonrpc.Failure(nil, err))
			continue
		}
		if message.Method == "" { // an answer, though Skalet asks the app nothing
			continue
		}
		if c.app == "" {
			if !l.hello(c, message) {
				return
			}
			_ = conn.SetReadDeadline(time.Time{})
			continue
		}
		result, failure := l.handle(ctx, c, message) // in the order they came
		switch {
		case !message.IsRequest():
		case failure != nil:
			c.send(jsonrpc.Failure(message.ID, failure))
		default:
			c.send(jsonrpc.Result(message.ID, result))
		}
	}
}

func (l *Local) hello(c *localConn, m *jsonrpc.Message) bool {
	var params struct {
		Token    string `json:"token"`
		Protocol int    `json:"protocol"`
	}
	if m.Method != "app.hello" || json.Unmarshal(m.Params, &params) != nil || params.Protocol != Protocol {
		c.send(jsonrpc.Failure(m.ID, fail("protocol", "The first line is app.hello with protocol 1.")))
		return false
	}
	l.mu.Lock()
	for app, token := range l.tokens {
		if subtle.ConstantTimeCompare([]byte(token), []byte(params.Token)) == 1 {
			c.app = app
		}
	}
	l.mu.Unlock()
	if c.app == "" {
		c.send(jsonrpc.Failure(m.ID, fail("forbidden", "That is no app's token.")))
		return false
	}
	c.send(jsonrpc.Result(m.ID, map[string]any{"protocol": Protocol, "app": c.app}))
	return true
}

// spaceOf is one of the app's own spaces, by the params' "space".
func (l *Local) spaceOf(c *localConn, params json.RawMessage) (*Space, *jsonrpc.Error) {
	var p struct {
		Space string `json:"space"`
	}
	_ = json.Unmarshal(params, &p)
	if s := l.k.Get(p.Space); s != nil && s.App == c.app {
		return s, nil
	}
	return nil, fail("expired", "The app has no such space open.")
}

func (l *Local) handle(ctx context.Context, c *localConn, m *jsonrpc.Message) (any, *jsonrpc.Error) {
	app, ok := l.apps.App(c.app)
	if !ok {
		return nil, fail("closed", "The app isn't installed any more.")
	}
	switch m.Method {
	case "space.open":
		if _, err := schemas.Parse("spaces-open", m.Params); err != nil {
			return nil, jsonrpc.Invalid(jsonrpc.InvalidParams, err.Error())
		}
		var o Open
		_ = json.Unmarshal(m.Params, &o)
		space, failure := l.k.Open(app, o, "app")
		if failure != nil {
			return nil, failure
		}
		return space.Opened(l.apps.Link(c.app, space.Listener)), nil
	case "space.list":
		list := []map[string]any{}
		for _, s := range l.k.Spaces(c.app) {
			list = append(list, s.Summary())
		}
		return list, nil
	}
	space, failure := l.spaceOf(c, m.Params)
	if failure != nil {
		return nil, failure
	}
	return l.handleSpace(ctx, space, m)
}

func (l *Local) handleSpace(_ context.Context, space *Space, m *jsonrpc.Message) (any, *jsonrpc.Error) {
	switch m.Method {
	case "space.info":
		return space.Summary(), nil
	case "space.close":
		l.k.Close(space.ID, "closed", "The app closed this space.")
		return map[string]any{}, nil
	case "space.ticket", "space.grant":
		var p struct {
			Name   string `json:"name"`
			Role   string `json:"role"`
			TTL    int    `json:"ttl"`
			Member string `json:"member"`
		}
		decoded := json.Unmarshal(m.Params, &p) == nil
		if decoded && m.Method == "space.ticket" && p.Member != "" {
			// A member's own place, handed over to another page or device: a member the app knows, as a proof
			// tells it, for a page can't be trusted to say whom it is.
			ticket, err := space.Handover(p.Member, handoverTicket)
			if err != nil {
				return nil, asError(err)
			}
			return map[string]any{"ticket": ticket, "link": space.TicketLink(l.apps.Link(space.App, space.Listener), ticket)}, nil
		}
		if !decoded || p.Name == "" || len(p.Name) > 24 || (p.Role != Participant && p.Role != Observer) {
			return nil, jsonrpc.Invalid(jsonrpc.InvalidParams, m.Method+" takes {space, name, role, ttl?}, or for a ticket {space, member}.")
		}
		if m.Method == "space.ticket" {
			ticket, err := space.Ticket(p.Name, p.Role, Person, codeTicket)
			if err != nil {
				return nil, asError(err)
			}
			return map[string]any{"ticket": ticket, "link": space.TicketLink(l.apps.Link(space.App, space.Listener), ticket)}, nil
		}
		ttl := time.Duration(min(max(p.TTL, 60), 86_400)) * time.Second
		if p.TTL == 0 {
			ttl = time.Hour
		}
		grant := l.k.NewGrant(space, p.Role, p.Name, ttl)
		return map[string]any{"grant": grant, "mcp": map[string]any{"name": "skalet-spaces", "transport": "http",
			"url": l.mcpURL(), "headers": map[string]string{"authorization": "Bearer " + grant}}}, nil
	case "space.member":
		// Which member a page is: the proof it got on its own connection (proof.v1), which this uses up.
		var p struct {
			Proof string `json:"proof"`
		}
		if json.Unmarshal(m.Params, &p) != nil || p.Proof == "" || len(p.Proof) > 100 {
			return nil, jsonrpc.Invalid(jsonrpc.InvalidParams, "space.member takes {space, proof}.")
		}
		member, ok := space.Proven(p.Proof)
		if !ok {
			return nil, fail("expired", "No member holds that proof: it expired, or was used.")
		}
		return map[string]any{"member": member}, nil
	case "space.revoke":
		var p struct {
			Grant string `json:"grant"`
		}
		_ = json.Unmarshal(m.Params, &p)
		l.k.Revoke(p.Grant)
		return map[string]any{}, nil
	case "space.send":
		var p struct {
			To      json.RawMessage `json:"to"`
			Channel int             `json:"channel"`
			Data    json.RawMessage `json:"data"`
		}
		if json.Unmarshal(m.Params, &p) != nil || p.Channel < 0 || p.Channel > 255 {
			return nil, jsonrpc.Invalid(jsonrpc.InvalidParams, "space.send takes {space, to, channel, data}.")
		}
		space.FromRules(p.To, p.Channel, p.Data)
		return map[string]any{}, nil
	}
	return nil, jsonrpc.Invalid(jsonrpc.MethodNotFound, "No method "+m.Method+".")
}

func asError(err error) *jsonrpc.Error {
	if failure, ok := errors.AsType[*jsonrpc.Error](err); ok {
		return failure
	}
	return fail("protocol", err.Error())
}

// FromRules passes a message from the app's own server to members, which they get as the rules' (from "rules"): to
// "all", "leader" or a member's number.
func (s *Space) FromRules(to json.RawMessage, channel int, data json.RawMessage) {
	s.mu.Lock()
	defer s.mu.Unlock()
	message := jsonrpc.Notification("space.message", map[string]any{"from": "rules", "channel": channel, "data": data})
	for _, target := range s.targets(nil, to) {
		s.send(target, message)
	}
}
