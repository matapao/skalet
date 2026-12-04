package spaces

import (
	"encoding/json"
	"sync"
	"time"
)

// agentConn is an agent's member connection: it keeps what the agent reads through the MCP door, as no socket
// carries it. An agent hears of a new state at most once per its space's AgentInterval: it never gets every tick.
type agentConn struct {
	mu       sync.Mutex
	changed  chan struct{} // closed and replaced when something the agent reads changes
	state    json.RawMessage
	members  json.RawMessage
	tick     int64
	ack      int64
	leader   int
	messages []json.RawMessage // the last messages to the agent, oldest first
	rejected map[int64]json.RawMessage
	closed   string // why the space closed, once it has
	served   time.Time
}

// agentMessages are the last messages an agent's place keeps for it to read, the oldest dropped first: what it needs
// to follow a conversation between its turns, never a space's whole history.
const agentMessages = 50

func newAgentConn() *agentConn {
	return &agentConn{changed: make(chan struct{}), rejected: map[int64]json.RawMessage{}}
}

func (c *agentConn) wake() {
	close(c.changed)
	c.changed = make(chan struct{})
}

// Text takes what the space sends: it keeps the latest of each kind.
func (c *agentConn) Text(message []byte) {
	var note struct {
		Method string          `json:"method"`
		Params json.RawMessage `json:"params"`
	}
	if json.Unmarshal(message, &note) != nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	switch note.Method {
	case "space.state":
		var p struct {
			Tick    int64           `json:"tick"`
			Ack     int64           `json:"ack"`
			Members json.RawMessage `json:"members"`
			State   json.RawMessage `json:"state"`
		}
		if json.Unmarshal(note.Params, &p) == nil {
			c.tick, c.ack, c.members, c.state = p.Tick, p.Ack, p.Members, p.State
		}
	case "space.members":
		var p struct {
			Members json.RawMessage `json:"members"`
		}
		if json.Unmarshal(note.Params, &p) == nil {
			c.members = p.Members
		}
	case "space.leader":
		var p struct {
			Leader int `json:"leader"`
		}
		if json.Unmarshal(note.Params, &p) == nil {
			c.leader = p.Leader
		}
	case "space.message":
		c.messages = append(c.messages, note.Params)
		if len(c.messages) > agentMessages {
			c.messages = c.messages[len(c.messages)-agentMessages:]
		}
	case "space.rejected":
		var p struct {
			Seq int64 `json:"seq"`
		}
		if json.Unmarshal(note.Params, &p) == nil {
			c.rejected[p.Seq] = note.Params
		}
	case "space.closed":
		var p struct {
			Message string `json:"message"`
		}
		_ = json.Unmarshal(note.Params, &p)
		c.closed = p.Message
	}
	c.wake()
}

func (c *agentConn) Binary([]byte) {}
func (c *agentConn) Buffered() int { return 0 }
func (c *agentConn) Close(int, string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed == "" {
		c.closed = "The agent's place ended."
	}
	c.wake()
}

// positions are the state's tick and the agent's ack now.
func (c *agentConn) positions() (int64, int64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.tick, c.ack
}

// view is what the agent reads of its space now; the messages to it are read once.
func (c *agentConn) view() map[string]any {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.viewLocked()
}

func (c *agentConn) viewLocked() map[string]any {
	view := map[string]any{"tick": c.tick, "ack": c.ack, "leader": c.leader, "members": c.members, "state": c.state,
		"messages": append([]json.RawMessage{}, c.messages...)}
	if c.closed != "" {
		view["closed"] = c.closed
	}
	c.messages = nil
	return view
}

// wait returns once the state is newer than since and the agent's interval has passed, or at the deadline.
func (c *agentConn) wait(since int64, interval time.Duration, deadline time.Time) map[string]any {
	for {
		c.mu.Lock()
		newer, waited := c.tick > since, time.Since(c.served)
		ready := c.closed != "" || (newer && waited >= interval)
		changed := c.changed
		if ready || !time.Now().Before(deadline) {
			c.served = time.Now()
			view := c.viewLocked()
			c.mu.Unlock()
			return view
		}
		c.mu.Unlock()
		wake := time.Until(deadline) // from what was read under the lock: the space may change both meanwhile
		if newer {
			wake = min(wake, interval-waited)
		}
		select {
		case <-changed:
		case <-time.After(max(wake, time.Millisecond)):
		}
	}
}

// outcome waits briefly for what an action came to: refused, or taken, with the state after it.
func (c *agentConn) outcome(seq int64, tick int64) (json.RawMessage, map[string]any) {
	deadline := time.Now().Add(2 * time.Second)
	for {
		c.mu.Lock()
		if rejection, ok := c.rejected[seq]; ok {
			delete(c.rejected, seq)
			c.mu.Unlock()
			return rejection, nil
		}
		if c.tick > tick || c.ack >= seq || !time.Now().Before(deadline) || c.closed != "" {
			view := c.viewLocked()
			c.mu.Unlock()
			return nil, view
		}
		changed := c.changed
		c.mu.Unlock()
		select {
		case <-changed:
		case <-time.After(time.Until(deadline)):
		}
	}
}
