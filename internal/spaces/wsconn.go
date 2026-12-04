package spaces

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"sync"
	"sync/atomic"
	"time"

	"skalet.app/skalet/internal/jsonrpc"
	"skalet.app/skalet/internal/ws"
	"skalet.app/skalet/schemas"
)

// The WebSocket subprotocols: JSON-RPC 2.0 alone, or with the binary lane.
const (
	ProtocolJSON = "skalet.spaces.v1.json"
	ProtocolBin  = "skalet.spaces.v1.bin"
)

// Queues: what waits for a slow reader before it is dropped, a few seconds of a busy space's traffic.
const (
	textBacklog   = 256_000
	binaryBacklog = 8 << 20
	// helloTime is how long a connection may be open before its hello: a page sends it at once, and a connection that
	// says nothing holds no place.
	helloTime = 5 * time.Second
	// pingEvery is how often a quiet connection is asked whether it is still there: one that went away without a close
	// frame is found within a minute, and the pings cost nothing to speak of.
	pingEvery = 30 * time.Second
)

// wsConn is a member's WebSocket: a queue its writer drains, so a space never waits on a slow reader.
type wsConn struct {
	conn   *ws.Conn
	out    chan outgoing
	queued atomic.Int64
	closed atomic.Bool
	cancel context.CancelFunc
}

type outgoing struct {
	data   []byte
	binary bool
	close  int
	reason string
}

func (c *wsConn) enqueue(item outgoing, limit int64) {
	if c.closed.Load() {
		return
	}
	if c.queued.Add(int64(len(item.data))) > limit {
		c.Close(ClosePolicy, "Too slow to keep up.")
		return
	}
	select {
	case c.out <- item:
	default:
		c.Close(ClosePolicy, "Too slow to keep up.")
	}
}

func (c *wsConn) Text(message []byte) { c.enqueue(outgoing{data: message}, textBacklog) }
func (c *wsConn) Binary(frame []byte) { c.enqueue(outgoing{data: frame, binary: true}, binaryBacklog) }
func (c *wsConn) Buffered() int       { return int(c.queued.Load()) }
func (c *wsConn) Close(code int, reason string) {
	if c.closed.Swap(true) {
		return
	}
	select {
	case c.out <- outgoing{close: code, reason: reason}:
	default:
		c.cancel()
	}
}

// rate counts what a connection sent in the current second: JSON-RPC messages and binary frames each have their own.
type rate struct {
	window time.Time
	n      int
}

// take counts one more, and reports whether it is within limit.
func (r *rate) take(limit int) bool {
	if now := time.Now(); now.Sub(r.window) > time.Second {
		r.window, r.n = now, 0
	}
	r.n++
	return r.n <= limit
}

// serve runs one WebSocket until it ends: the hello, then the member's messages. host is the one the page came by.
func (f *Front) serve(parent context.Context, conn *ws.Conn, host string) {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	context.AfterFunc(ctx, conn.CloseNow)
	defer func() {
		if failure := recover(); failure != nil {
			log.Printf("spaces: a connection failed: %v", failure)
		}
	}()
	c := &wsConn{conn: conn, out: make(chan outgoing, 1024), cancel: cancel}
	written := make(chan struct{})
	go c.write(ctx, written)
	go c.heartbeat(ctx)
	hello := time.AfterFunc(helloTime, func() { c.Close(ClosePolicy, "No hello in time.") })
	defer hello.Stop()
	var member *Member
	var space *Space
	var texts, frames rate
	for {
		kind, data, err := conn.Read(ctx)
		if err != nil {
			break
		}
		limits := Caps
		if space != nil {
			limits = space.limits
		}
		if kind == ws.Binary {
			if !frames.take(binaryFramesPerSecond) {
				c.Close(ClosePolicy, "Too many binary frames.")
				break
			}
			if member == nil || space == nil || conn.Protocol != ProtocolBin {
				c.Close(map[bool]int{true: ws.CloseUnsupported, false: ClosePolicy}[conn.Protocol == ProtocolJSON], "No binary lane here.")
				break
			}
			if err := space.Binary(member, data); err != nil {
				c.Close(map[bool]int{true: ws.CloseTooBig, false: ClosePolicy}[errors.Is(err, ErrTooBig)], err.Error())
				break
			}
			continue
		}
		if !texts.take(limits.MessagesPerSecond) {
			c.Close(ClosePolicy, "Too many messages.")
			break
		}
		if len(data) > limits.JSONBytes {
			c.Close(ws.CloseTooBig, "A message over the limit.")
			break
		}
		message, err := jsonrpc.Parse(data)
		if err != nil {
			c.Text(jsonrpc.Failure(nil, err))
			c.Close(ws.CloseInvalidData, "Invalid JSON-RPC.")
			break
		}
		if member == nil {
			if member, space = f.hello(c, conn, message); member == nil {
				break
			}
			hello.Stop()
			continue
		}
		if space == nil || !handle(c, space, member, message, func() string { return f.Link(space.Listener, host) }) {
			break
		}
	}
	if member != nil && space != nil {
		space.Disconnected(member, c)
	}
	if c.closed.Load() {
		// Skalet closed it: the writer sends what is queued, then the close frame, and waits for the peer's reply,
		// which only a reader receives. Read, and drop, until it comes, at most two seconds.
		drain, stop := context.WithTimeout(ctx, 2*time.Second)
		go func() {
			for {
				if _, _, err := conn.Read(drain); err != nil {
					return
				}
			}
		}()
		select {
		case <-written:
		case <-drain.Done():
		}
		stop()
	}
	c.closed.Store(true)
	cancel()
	<-written
}

// hello takes the first message: a valid space.hello for a space this front may join.
func (f *Front) hello(c *wsConn, conn *ws.Conn, m *jsonrpc.Message) (*Member, *Space) {
	refuse := func(err *jsonrpc.Error, code int) (*Member, *Space) {
		c.Text(jsonrpc.Failure(m.ID, err))
		c.Close(code, err.Message)
		return nil, nil
	}
	if m.Method != "space.hello" || !m.IsRequest() {
		return refuse(fail("protocol", "The first message is space.hello."), ClosePolicy)
	}
	if _, err := schemas.Parse("spaces-hello", m.Params); err != nil {
		return refuse(fail("protocol", err.Error()), ClosePolicy)
	}
	var params struct {
		Space      string     `json:"space"`
		Credential Credential `json:"credential"`
		Features   []string   `json:"features"`
		Expect     *struct {
			Rules string `json:"rules"`
		} `json:"expect"`
	}
	if err := json.Unmarshal(m.Params, &params); err != nil {
		return refuse(fail("protocol", "Invalid hello."), ClosePolicy)
	}
	space := f.K.Get(params.Space)
	if space == nil || !f.reaches(space) {
		return refuse(fail("expired", "This space doesn't exist here, or has closed."), CloseExpired)
	}
	if params.Expect != nil && params.Expect.Rules != space.RulesID {
		return refuse(fail("protocol", "This space runs other rules."), ClosePolicy)
	}
	params.Credential.Name = trimName(params.Credential.Name)
	member, err := space.Join(params.Credential, params.Features, conn.Protocol == ProtocolBin, c, func(w Welcome) {
		c.Text(jsonrpc.Result(m.ID, w))
	})
	if err != nil {
		code := ClosePolicy
		if err.Data != nil && err.Data.Code == "expired" {
			code = CloseExpired
		}
		return refuse(err, code)
	}
	return member, space
}

// handle takes one message after the hello; false ends the connection. link is the space's listener's address, with
// its join path, as the page sees it.
func handle(c *wsConn, space *Space, member *Member, m *jsonrpc.Message, link func() string) bool {
	answer := func(result any) {
		if m.IsRequest() {
			c.Text(jsonrpc.Result(m.ID, result))
		}
	}
	refuse := func(err *jsonrpc.Error) {
		if m.IsRequest() {
			c.Text(jsonrpc.Failure(m.ID, err))
		}
	}
	params := func(out any) bool {
		// The params are held to their own method's shape: another method's, valid there, is refused here.
		message, err := json.Marshal(struct {
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}{m.Method, m.Params})
		if err == nil {
			_, err = schemas.Parse("spaces-message", message)
		}
		if err != nil || json.Unmarshal(m.Params, out) != nil {
			if m.IsRequest() {
				c.Text(jsonrpc.Failure(m.ID, jsonrpc.Invalid(jsonrpc.InvalidParams, "Invalid params.")))
			}
			return false
		}
		return true
	}
	switch m.Method {
	case "space.act":
		var p struct {
			Seq    int64           `json:"seq"`
			Action json.RawMessage `json:"action"`
		}
		if params(&p) {
			space.Act(member, p.Seq, p.Action)
		}
	case "space.send":
		var p struct {
			To      json.RawMessage `json:"to"`
			Channel int             `json:"channel"`
			Data    json.RawMessage `json:"data"`
		}
		if params(&p) {
			space.Send(member, p.To, p.Channel, p.Data)
		}
	case "space.resync":
		answer(space.Resync(member))
	case "space.time":
		var p struct {
			T json.Number `json:"t"`
		}
		if params(&p) {
			answer(map[string]any{"t": p.T, "time": time.Now().UnixMilli()})
		}
	case "space.handover":
		// The member's own place, for another page or device: the page that asks is the member.
		if !m.IsRequest() {
			break
		}
		if ticket, err := space.OwnHandover(member, c); err != nil {
			refuse(err)
		} else {
			answer(map[string]string{"ticket": ticket, "link": space.TicketLink(link(), ticket)})
		}
	case "space.proof":
		if !m.IsRequest() {
			break
		}
		if proof, err := space.Proof(member, c); err != nil {
			refuse(err)
		} else {
			answer(map[string]string{"proof": proof})
		}
	case "space.leave":
		answer(nil)
		space.Leave(member)
		return false
	default:
		refuse(jsonrpc.Invalid(jsonrpc.MethodNotFound, "No method "+m.Method+"."))
	}
	return true
}

func (c *wsConn) write(ctx context.Context, done chan struct{}) {
	defer close(done)
	for {
		select {
		case <-ctx.Done():
			return
		case item := <-c.out:
			if item.close != 0 {
				_ = c.conn.Close(item.close, item.reason)
				c.cancel()
				return
			}
			deadline := time.Now().Add(10 * time.Second)
			var err error
			if item.binary {
				err = c.conn.WriteBinary(item.data, deadline)
			} else {
				err = c.conn.Write(item.data, deadline)
			}
			c.queued.Add(-int64(len(item.data)))
			if err != nil {
				c.cancel()
				return
			}
		}
	}
}

func (c *wsConn) heartbeat(ctx context.Context) {
	ticker := time.NewTicker(pingEvery)
	defer ticker.Stop()
	var once sync.Once
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			pingCtx, done := context.WithTimeout(ctx, pingEvery)
			err := c.conn.Ping(pingCtx)
			done()
			if err != nil {
				once.Do(c.cancel)
				return
			}
		}
	}
}
