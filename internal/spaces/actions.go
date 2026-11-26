package spaces

import (
	"bytes"
	"encoding/json"
	"strconv"
	"time"

	"skalet.app/skalet/internal/jsonrpc"
	"skalet.app/skalet/internal/spaces/rules"
)

// Act passes a participant's action to the space's rules, in order: an action at or below the member's ack is stale.
func (s *Space) Act(m *Member, seq int64, action json.RawMessage) {
	if m == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.members[m.ID] != m {
		return
	}
	reject := func(code, message string) {
		s.send(m, jsonrpc.Notification("space.rejected", map[string]any{"seq": seq, "code": code, "message": message}))
	}
	switch {
	case m.Role != Participant:
		reject("forbidden", "An observer doesn't act.")
		return
	case s.rules == nil:
		reject("forbidden", "This space has no rules to act on.")
		return
	case seq <= m.ack:
		reject("stale-action", "This action was already received.")
		return
	}
	m.ack = seq
	s.activity = time.Now()
	if s.remote != nil && !s.remote.alive() {
		reject("unavailable", "The app's rules aren't running.")
		return
	}
	var outcome rules.Outcome
	if sequenced, ok := s.rules.(rules.Sequenced); ok {
		outcome = sequenced.ActSeq(m.ID, seq, action)
	} else if s.rules != nil {
		outcome = s.rules.Act(m.ID, action)
	}
	if outcome.Reject != nil {
		reject(outcome.Reject.Code, outcome.Reject.Message)
		s.sendState(m, s.membersJSON(), s.snapshot())
		return
	}
	if outcome.PublishNow {
		s.broadcast()
	}
}

// Send passes a message to other members, tagged with its sender: to "all", the "leader", or a member's number.
func (s *Space) Send(m *Member, to json.RawMessage, channel int, data json.RawMessage) {
	if m == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.members[m.ID] != m {
		return
	}
	message := jsonrpc.Notification("space.message", map[string]any{"from": m.N, "channel": channel, "data": data})
	for _, target := range s.targets(m, to) {
		s.send(target, message)
	}
}

// targets are the members a message to "all", "leader" or n reaches, never its sender.
func (s *Space) targets(from *Member, to json.RawMessage) []*Member {
	var word string
	var n int
	switch {
	case json.Unmarshal(to, &word) == nil && word == "all":
		list := []*Member{}
		for _, member := range s.ordered() {
			if member != from {
				list = append(list, member)
			}
		}
		return list
	case json.Unmarshal(to, &word) == nil && word == "leader":
		n = s.leader
	case json.Unmarshal(to, &n) != nil:
		return nil
	}
	if target := s.byN[n]; target != nil && target != from {
		return []*Member{target}
	}
	return nil
}

// Resync is a member's whole state again.
func (s *Space) Resync(m *Member) map[string]any {
	if m == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return map[string]any{"tick": s.tick, "ack": m.ack, "members": json.RawMessage(s.membersJSON()), "state": s.snapshot()}
}

// Publish is a new state from the rules in the app's service.
func (s *Space) Publish(state json.RawMessage) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return
	}
	s.state = state
	s.broadcast()
}

// Reject is a refusal from the rules in the app's service, for one member's action.
func (s *Space) Reject(memberID string, seq int64, r rules.Rejection) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if m := s.members[memberID]; m != nil {
		s.send(m, jsonrpc.Notification("space.rejected", map[string]any{"seq": seq, "code": r.Code, "message": r.Message}))
		s.sendState(m, s.membersJSON(), s.snapshot())
	}
}

// snapshot is the state now; s.mu is held.
func (s *Space) snapshot() json.RawMessage {
	switch {
	case s.remote != nil && s.state != nil:
		return s.state
	case s.rules != nil && s.remote == nil:
		return s.rules.Snapshot()
	}
	return json.RawMessage("null")
}

func (s *Space) membersJSON() []byte {
	list := make([]MemberInfo, 0, len(s.order))
	for _, m := range s.ordered() {
		list = append(list, m.info())
	}
	data, _ := json.Marshal(list)
	return data
}

// broadcast sends every connected member the state, encoded once with each member's own ack; s.mu is held.
func (s *Space) broadcast() {
	s.tick++
	members, state := s.membersJSON(), s.snapshot()
	for _, m := range s.ordered() {
		s.sendState(m, members, state)
	}
}

func (s *Space) sendState(m *Member, members, state []byte) {
	if m == nil || m.conn == nil {
		return
	}
	var out bytes.Buffer
	out.WriteString(`{"jsonrpc":"2.0","method":"space.state","params":{"tick":`)
	out.WriteString(strconv.FormatInt(s.tick, 10))
	out.WriteString(`,"ack":`)
	out.WriteString(strconv.FormatInt(m.ack, 10))
	out.WriteString(`,"members":`)
	out.Write(members)
	out.WriteString(`,"state":`)
	out.Write(state)
	out.WriteString(`}}`)
	m.conn.Text(out.Bytes())
}

// SendState is the full state a member gets after its hello.
func (s *Space) SendState(m *Member) {
	if m == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sendState(m, s.membersJSON(), s.snapshot())
}

func (s *Space) send(m *Member, message []byte) {
	if m != nil && m.conn != nil {
		m.conn.Text(message)
	}
}

// notify sends every connected member a notification, but except; s.mu is held.
func (s *Space) notify(method string, params any, except *Member) {
	message := jsonrpc.Notification(method, params)
	for _, m := range s.ordered() {
		if m != except {
			s.send(m, message)
		}
	}
}

func (s *Space) announceMembers() {
	s.notify("space.members", map[string]any{"members": json.RawMessage(s.membersJSON())}, nil)
}
