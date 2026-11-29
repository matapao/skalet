package spaces

// A scenario's members as the Go runner holds them: a WebSocket member on either subprotocol, or an agent through the
// MCP door, each keeping what it heard (its latest state, members and leader; the messages, binary messages and
// rejections it hasn't been asked about yet; how its connection closed), so a scenario's expectations can poll it.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"skalet.app/skalet/internal/jsonrpc"
	"skalet.app/skalet/internal/ws"
)

type actor struct {
	t        *testing.T
	key      string
	lane     string // json, bin or mcp
	protocol string // the subprotocol of a WebSocket member
	features []string

	mu        sync.Mutex
	welcome   map[string]json.RawMessage // the hello's result, or the agent's space_join
	id        string
	resume    string
	seq       int64
	state     json.RawMessage
	hasState  bool
	ack       int64
	members   json.RawMessage
	leader    int // 0: none
	messages  []json.RawMessage
	binaries  []laneMessage
	rejected  []json.RawMessage
	conn      *ws.Conn
	done      chan struct{} // closed when this connection's reads end
	closeCode int
	reason    string // space.closed's reason
	answers   map[int64]chan json.RawMessage
	nextID    int64
	proof     string // the last its connection gave

	door  *httptest.Server // the MCP door, for an agent
	grant string
}

// describe is what the member heard, for a failed expectation.
func (a *actor) describe() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return fmt.Sprintf("%s heard: state %s, ack %d, members %s, leader %d, messages %s, %d binary, rejected %s, closed %d",
		a.key, a.state, a.ack, a.members, a.leader, compactJSON(a.messages), len(a.binaries), compactJSON(a.rejected),
		a.closeCode)
}

// limit is the space's binaryBytes, from the hello's result.
func (a *actor) limit() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	var limits struct {
		BinaryBytes int `json:"binaryBytes"`
	}
	_ = json.Unmarshal(a.welcome["limits"], &limits)
	return limits.BinaryBytes
}

// connect dials the member's front and says hello: "" once it holds a place, else the word Skalet refused it with.
func (a *actor) connect(address, origin string, params map[string]any) string {
	a.t.Helper()
	conn, err := ws.Dial(context.Background(), address, origin, []string{a.protocol}, 2<<20)
	if err != nil {
		a.t.Fatalf("%s: dial: %v", a.key, err)
	}
	a.t.Cleanup(conn.CloseNow)
	done := make(chan struct{})
	a.mu.Lock()
	a.conn, a.done, a.closeCode, a.answers = conn, done, 0, map[int64]chan json.RawMessage{}
	a.mu.Unlock()
	go a.read(conn, done)
	reply := a.call("space.hello", params)
	var answer struct {
		Result map[string]json.RawMessage `json:"result"`
		Error  *jsonrpc.Error             `json:"error"`
	}
	_ = json.Unmarshal(reply, &answer)
	if answer.Error != nil {
		word := "protocol"
		if answer.Error.Data != nil {
			word = answer.Error.Data.Code
		}
		return word
	}
	if answer.Result == nil {
		a.t.Fatalf("%s: no hello result: %s", a.key, reply)
	}
	var member Self
	_ = json.Unmarshal(answer.Result["member"], &member)
	var resume string
	_ = json.Unmarshal(answer.Result["resume"], &resume)
	var leader int
	_ = json.Unmarshal(answer.Result["leader"], &leader)
	var ack int64
	_ = json.Unmarshal(answer.Result["ack"], &ack)
	a.mu.Lock()
	a.welcome, a.id, a.resume, a.leader, a.seq = answer.Result, member.ID, resume, leader, max(a.seq, ack)
	a.mu.Unlock()
	return ""
}

// read keeps what one connection hears until it ends.
func (a *actor) read(conn *ws.Conn, done chan struct{}) {
	defer func() {
		a.mu.Lock()
		a.closeCode = conn.PeerCloseCode()
		a.mu.Unlock()
		close(done)
	}()
	for {
		kind, data, err := conn.Read(context.Background())
		if err != nil {
			return
		}
		if kind == ws.Binary {
			messages, err := readFrame(data, 2<<20)
			if err != nil {
				a.t.Errorf("%s: a frame that isn't the binary lane's: %v", a.key, err)
				return
			}
			a.mu.Lock()
			a.binaries = append(a.binaries, messages...)
			a.mu.Unlock()
			continue
		}
		var m struct {
			ID     *int64          `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		if json.Unmarshal(data, &m) != nil {
			continue
		}
		if m.Method == "" && m.ID != nil {
			a.mu.Lock()
			answer := a.answers[*m.ID]
			a.mu.Unlock()
			if answer != nil {
				answer <- data
			}
			continue
		}
		a.hear(m.Method, m.Params)
	}
}

// hear keeps one notification.
func (a *actor) hear(method string, params json.RawMessage) {
	a.mu.Lock()
	defer a.mu.Unlock()
	switch method {
	case "space.state":
		a.takeState(params)
	case "space.members":
		var p struct {
			Members json.RawMessage `json:"members"`
		}
		_ = json.Unmarshal(params, &p)
		a.members = p.Members
	case "space.leader":
		var p struct {
			Leader int `json:"leader"`
		}
		_ = json.Unmarshal(params, &p)
		a.leader = p.Leader
	case "space.message":
		a.messages = append(a.messages, params)
	case "space.rejected":
		a.rejected = append(a.rejected, params)
	case "space.closed":
		var p struct {
			Reason string `json:"reason"`
		}
		_ = json.Unmarshal(params, &p)
		a.reason = p.Reason
	}
}

// takeState keeps a full state: {tick, ack, members, state}; a.mu is held.
func (a *actor) takeState(params json.RawMessage) {
	var p struct {
		Ack     int64           `json:"ack"`
		Members json.RawMessage `json:"members"`
		State   json.RawMessage `json:"state"`
	}
	if json.Unmarshal(params, &p) != nil || p.State == nil {
		return
	}
	a.state, a.hasState, a.ack = p.State, true, p.Ack
	if p.Members != nil {
		a.members = p.Members
	}
}

// call sends a request and waits for its answer, the whole message.
func (a *actor) call(method string, params any) json.RawMessage {
	a.t.Helper()
	a.mu.Lock()
	a.nextID++
	id, conn := a.nextID, a.conn
	answer := make(chan json.RawMessage, 1)
	a.answers[id] = answer
	a.mu.Unlock()
	if err := conn.Write(jsonrpc.Request(id, method, params), time.Now().Add(time.Second)); err != nil {
		a.t.Fatalf("%s: %s: %v", a.key, method, err)
	}
	select {
	case reply := <-answer:
		return reply
	case <-time.After(3 * time.Second):
		a.t.Fatalf("%s: no answer to %s", a.key, method)
	}
	return nil
}

func (a *actor) write(message []byte) {
	a.mu.Lock()
	conn := a.conn
	a.mu.Unlock()
	_ = conn.Write(message, time.Now().Add(time.Second))
}

func (a *actor) writeBinary(frame []byte) {
	a.mu.Lock()
	conn := a.conn
	a.mu.Unlock()
	_ = conn.WriteBinary(frame, time.Now().Add(time.Second))
}

// drop ends the connection as a network does: no close frame, no leave.
func (a *actor) drop() {
	a.mu.Lock()
	conn, done := a.conn, a.done
	a.mu.Unlock()
	conn.CloseNow()
	<-done
}

// tool calls one of the MCP door's tools as the agent: its structured result, its JSON as the door wrote it (a Go
// map would sort the state's keys), and whether it is an error.
func (a *actor) tool(name string, arguments any) (map[string]json.RawMessage, bool) {
	a.t.Helper()
	a.nextID++
	request, err := http.NewRequestWithContext(context.Background(), http.MethodPost, a.door.URL,
		bytes.NewReader(jsonrpc.Request(a.nextID, "tools/call", map[string]any{"name": name, "arguments": arguments})))
	if err != nil {
		a.t.Fatal(err)
	}
	request.Header.Set("authorization", "Bearer "+a.grant)
	request.Header.Set("content-type", "application/json")
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		a.t.Fatalf("%s: %s: %v", a.key, name, err)
	}
	defer func() { _ = response.Body.Close() }()
	var reply struct {
		Result struct {
			Structured map[string]json.RawMessage `json:"structuredContent"`
			IsError    bool                       `json:"isError"`
		} `json:"result"`
	}
	if json.NewDecoder(response.Body).Decode(&reply) != nil {
		a.t.Fatalf("%s: %s: no result (%d)", a.key, name, response.StatusCode)
	}
	return reply.Result.Structured, reply.Result.IsError
}

// refresh reads an agent's view of its space: what an expectation polls.
func (a *actor) refresh() {
	if a.lane != "mcp" {
		return
	}
	view, _ := a.tool("space_state", map[string]any{})
	a.takeView(view)
}

func (a *actor) takeView(view map[string]json.RawMessage) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if raw := view["state"]; raw != nil && string(raw) != "null" {
		a.state, a.hasState = raw, true
	}
	if raw := view["members"]; raw != nil && string(raw) != "null" {
		a.members = raw
	}
	_ = json.Unmarshal(view["leader"], &a.leader)
	_ = json.Unmarshal(view["ack"], &a.ack)
	var messages []json.RawMessage
	_ = json.Unmarshal(view["messages"], &messages)
	a.messages = append(a.messages, messages...)
}
