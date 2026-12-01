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
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"skalet.app/skalet/internal/jsonrpc"
	"skalet.app/skalet/internal/spaces/rules"
	"skalet.app/skalet/schemas"
)

// LocalApps is what the local socket reads of the installed apps.
type LocalApps interface {
	App(id string) (App, bool)
	// Link is a listener's address for other devices, with its join path.
	Link(app, listener string) string
	// Status records what an app says of itself (app.status): its work in progress, which the desktop shell asks about
	// before it quits, and what waits for the person; the launcher shows both as the app's dot.
	Status(app string, busy, needs int)
}

// Local is the local socket app services reach Spaces by: a Unix socket in the account folder's run/, or loopback
// TCP on Windows. Newline-delimited JSON-RPC 2.0. The first line is app.hello with the app's own token
// (SKALET_SPACES_TOKEN), and the connection then reaches its app's spaces alone.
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

// Address is what SKALET_SPACES says: unix:<path>, or tcp:127.0.0.1:<port>.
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

// localConn is one app service's connection: its writer drains a queue, so a space never waits on it.
type localConn struct {
	conn net.Conn
	out  chan []byte
	quit chan struct{}
	gone atomic.Bool
	app  string
	p    atomic.Pointer[provider]
	// reported is whether the app said how it is (app.status) on this connection, which it then takes back as it ends.
	reported atomic.Bool
}

// send queues a line for the app; false once the connection is gone. An app that doesn't read its socket loses it.
func (c *localConn) send(message []byte) bool {
	if c.gone.Load() {
		return false
	}
	select {
	case c.out <- message:
		return true
	case <-c.quit:
		return false
	default:
		c.drop()
		return false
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
	var requests sync.WaitGroup
	defer func() {
		requests.Wait()
		p := c.p.Load()
		if p != nil {
			l.k.lost(p)
		}
		// What the app said of itself ends with the connection that said it: nothing is left working, or waiting for
		// the person, after the service that reported it is gone.
		if p != nil || c.reported.Load() {
			l.apps.Status(c.app, 0, 0)
		}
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
		if message.Method == "" { // an answer to one of Skalet's requests
			if p := c.p.Load(); p != nil {
				p.answered(message)
			}
			continue
		}
		if c.app == "" {
			if !l.hello(c, message) {
				return
			}
			_ = conn.SetReadDeadline(time.Time{})
			continue
		}
		if !message.IsRequest() {
			_, _ = l.handle(ctx, c, message) // notifications in the order they came
			continue
		}
		// A request may wait on the app itself (opening a space asks its rules first), whose answer this loop reads:
		// each runs on its own.
		requests.Add(1)
		go func(message *jsonrpc.Message) {
			defer requests.Done()
			result, failure := l.handle(ctx, c, message)
			if failure != nil {
				c.send(jsonrpc.Failure(message.ID, failure))
			} else {
				c.send(jsonrpc.Result(message.ID, result))
			}
		}(message)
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
	case "rules.provide":
		var p struct {
			IDs    []string `json:"ids"`
			TickMs int      `json:"tickMs"`
		}
		if json.Unmarshal(m.Params, &p) != nil || len(p.IDs) == 0 || p.TickMs < 0 || p.TickMs > 60_000 {
			return nil, jsonrpc.Invalid(jsonrpc.InvalidParams, "rules.provide takes {ids, tickMs?}.")
		}
		for _, id := range p.IDs {
			if app.Spaces == nil || !slices.Contains(app.Spaces.Rules, id) {
				return nil, fail("forbidden", "The app's manifest doesn't name the rules "+id+".")
			}
		}
		c.p.Store(l.k.provide(c.app, p.IDs, time.Duration(p.TickMs)*time.Millisecond, c.send))
		return map[string]any{}, nil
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
	case "app.status":
		if _, err := schemas.Parse("app-status", m.Params); err != nil {
			return nil, jsonrpc.Invalid(jsonrpc.InvalidParams, err.Error())
		}
		var p struct {
			Busy  int `json:"busy"`
			Needs int `json:"needs"`
		}
		_ = json.Unmarshal(m.Params, &p)
		c.reported.Store(true)
		l.apps.Status(c.app, min(p.Busy, StatusMost), min(p.Needs, StatusMost))
		return map[string]any{}, nil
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
			// A member's own place, handed over to another page or device: a member the service knows, as a proof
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
	case "space.publish":
		var p struct {
			State json.RawMessage `json:"state"`
		}
		if json.Unmarshal(m.Params, &p) != nil || p.State == nil || len(p.State) > Caps.JSONBytes*4 {
			return nil, jsonrpc.Invalid(jsonrpc.InvalidParams, "space.publish takes {space, state}.")
		}
		space.Publish(p.State)
		return map[string]any{}, nil
	case "space.reject":
		var p struct {
			Member  string `json:"member"`
			Seq     int64  `json:"seq"`
			Code    string `json:"code"`
			Message string `json:"message"`
		}
		if json.Unmarshal(m.Params, &p) != nil || !slices.Contains([]string{"invalid-action", "forbidden", "unavailable"}, p.Code) {
			return nil, jsonrpc.Invalid(jsonrpc.InvalidParams, "space.reject takes {space, member, seq, code, message}.")
		}
		space.Reject(p.Member, p.Seq, rules.Rejection{Code: p.Code, Message: p.Message})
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

// FromRules passes a message from the space's rules to members: to "all", "leader" or a member's number.
func (s *Space) FromRules(to json.RawMessage, channel int, data json.RawMessage) {
	s.mu.Lock()
	defer s.mu.Unlock()
	message := jsonrpc.Notification("space.message", map[string]any{"from": "rules", "channel": channel, "data": data})
	for _, target := range s.targets(nil, to) {
		s.send(target, message)
	}
}

// LocalEnv is what an app's service gets to reach the local socket.
func (l *Local) LocalEnv(app string) map[string]string {
	return map[string]string{"SKALET_SPACES": l.address, "SKALET_SPACES_TOKEN": l.Token(app)}
}
