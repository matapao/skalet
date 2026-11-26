package spaces

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"sync"
	"time"

	"skalet.app/skalet/internal/jsonrpc"
	"skalet.app/skalet/internal/spaces/rules"
)

// Space is one space: its members, its credentials, its rules and their state.
type Space struct {
	k        *Kernel
	ID       string
	App      string
	Listener string // whose fronts may join it, beside the app's owner fronts
	Code     string // "" unless joined by a code
	RulesID  string // "" for a space without rules
	OpenedBy string // "owner", "app", or a guest's address
	binary   bool
	limits   Limits
	invite   string
	expires  time.Time // the invite's

	mu       sync.Mutex
	rules    rules.Rules
	remote   *provider // rules in the app's own service; their state is what they published
	state    json.RawMessage
	members  map[string]*Member
	order    []string // members by id, in join order
	byN      map[int]*Member
	tickets  map[string]ticket
	leader   int
	tick     int64
	activity time.Time
	closed   bool
}

// Member is one member of a space.
type Member struct {
	ID       string
	N        int
	Name     string
	Role     string
	Kind     string
	resume   string
	ack      int64
	conn     Conn
	away     bool
	features map[string]bool
	timers   []*time.Timer
	queue    [][]byte // reliable binary messages kept while away
	queued   int
}

type ticket struct {
	name, role, kind string
	expires          time.Time
	member           string // a member's id: the ticket hands that member's place over, rather than holding a new one
}

func secret() string {
	b := make([]byte, 24)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

func newID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

func spaceID() string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// same compares secrets in constant time.
func same(a, b string) bool { return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1 }

// ordered are the members in join order.
func (s *Space) ordered() []*Member {
	list := make([]*Member, 0, len(s.order))
	for _, id := range s.order {
		if m := s.members[id]; m != nil {
			list = append(list, m)
		}
	}
	return list
}

func (m *Member) info() MemberInfo {
	return MemberInfo{m.ID, m.N, m.Name, m.Role, m.Kind, m.conn != nil, m.away}
}

func (m *Member) self() Self { return Self{m.ID, m.N, m.Name, m.Role, m.Kind} }

func (m *Member) stopTimers() {
	for _, timer := range m.timers {
		timer.Stop()
	}
	m.timers = nil
}

// Ticket holds a place for someone, as the door does for a code or an app for its own lobby: a one-time credential.
func (s *Space) Ticket(name, role, kind string, lifetime time.Duration) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return "", fail("closed", "This space has closed.")
	}
	if err := s.room(role, 1); err != nil {
		return "", err
	}
	key := secret()
	s.tickets[key] = ticket{name, role, kind, time.Now().Add(lifetime), ""}
	return key, nil
}

// Handover is a one-time credential for a member's own place, which its holder takes over: the same member, its
// number, role and state, on another page or device. The member's connection is replaced (4001), and its resume token
// is a new one, so the page that held the place doesn't take it back.
func (s *Space) Handover(member string, lifetime time.Duration) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return "", fail("closed", "This space has closed.")
	}
	if s.members[member] == nil {
		return "", fail("expired", "No such member is in the space.")
	}
	key := secret()
	s.tickets[key] = ticket{expires: time.Now().Add(lifetime), member: member}
	return key, nil
}

// room is whether the role has n places free, counting places held for tickets.
func (s *Space) room(role string, n int) *jsonrpc.Error {
	used := 0
	for _, m := range s.members {
		if m.Role == role {
			used++
		}
	}
	for _, t := range s.tickets {
		if t.member == "" && t.role == role {
			used++
		}
	}
	capacity := s.limits.Participants
	if role == Observer {
		capacity = s.limits.Observers
	}
	if used+n > capacity || len(s.members)+n > maxMembers {
		return fail("full", "This space has no free place for a "+role+".")
	}
	return nil
}

// Join seats a connection by its credential: the member it resumes, or a new one. binaryLane says whether the
// connection carries the binary lane; asked are the features its hello asked for. greet, when given, sends the
// hello's result. It is called with the space's lock held, and the member's full state and what waited for it while
// it was away come right after it: nothing reaches a member before its welcome, which a client needs first. An
// agent's place, which answers in a tool's result, passes none.
func (s *Space) Join(c Credential, asked []string, binaryLane bool, conn Conn, greet func(Welcome)) (*Member, *jsonrpc.Error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil, fail("closed", "This space has closed.")
	}
	s.prune(time.Now())
	m, err := s.place(c)
	if err != nil {
		return nil, err
	}
	previous := m.conn
	m.conn, m.features = conn, s.negotiate(asked, binaryLane)
	if previous != nil {
		previous.Close(CloseReplaced, "Connected again elsewhere.")
	}
	if m.away {
		m.away = false
		m.stopTimers()
		if s.rules != nil && m.Role == Participant {
			s.rules.Back(m.ID)
		}
	}
	s.activity = time.Now()
	leads := s.leader == 0 && m.Role == Participant
	if leads {
		s.leader = m.N
	}
	if greet != nil {
		greet(s.welcome(m))
	}
	s.sendState(m, s.membersJSON(), s.snapshot())
	s.flushQueue(m)
	if leads {
		s.notify("space.leader", map[string]int{"leader": s.leader}, m)
	}
	s.announceMembers()
	return m, nil
}

// place finds the member a credential resumes, or makes a new one.
func (s *Space) place(c Credential) (*Member, *jsonrpc.Error) {
	if c.Resume != "" {
		for _, m := range s.members {
			if same(m.resume, c.Resume) {
				return m, nil
			}
		}
		return nil, fail("expired", "This place has expired. Join again from your link.")
	}
	name, role, kind := c.Name, c.Role, Person
	switch {
	case c.Ticket != "":
		t, ok := s.tickets[c.Ticket]
		if !ok {
			return nil, fail("expired", "This ticket has expired or was used. Join again.")
		}
		delete(s.tickets, c.Ticket)
		if t.member != "" {
			m := s.members[t.member]
			if m == nil {
				return nil, fail("expired", "That place has gone. Join again.")
			}
			m.resume = secret()
			return m, nil
		}
		name, role, kind = t.name, t.role, t.kind
		if err := s.room(role, 1); err != nil {
			return nil, err
		}
	case c.Invite != "":
		if !same(c.Invite, s.invite) || !time.Now().Before(s.expires) {
			return nil, fail("expired", "This link is invalid or has expired.")
		}
		if err := s.room(role, 1); err != nil {
			return nil, err
		}
	default:
		return nil, fail("protocol", "A hello needs a credential.")
	}
	n := 1
	for s.byN[n] != nil {
		n++
	}
	m := &Member{ID: newID(), N: n, Name: name, Role: role, Kind: kind, resume: secret()}
	s.members[m.ID], s.byN[n] = m, m
	s.order = append(s.order, m.ID)
	if s.rules != nil && role == Participant {
		s.rules.Join(rules.Member{ID: m.ID, N: m.N, Name: m.Name, Kind: m.Kind})
	}
	return m, nil
}

func (s *Space) negotiate(asked []string, binaryLane bool) map[string]bool {
	on := map[string]bool{"members.v1": true, "state.v1": true}
	for _, name := range asked {
		if slices.Contains(features, name) && (name != "bin.v1" || (binaryLane && s.binary)) {
			on[name] = true
		}
	}
	return on
}

func (s *Space) welcome(m *Member) Welcome {
	w := Welcome{Protocol: Protocol, Member: m.self(), Resume: m.resume, Ack: m.ack,
		Limits: LimitsInfo{s.limits.JSONBytes, s.limits.BinaryBytes, s.limits.MessagesPerSecond}, Time: time.Now().UnixMilli()}
	for _, name := range features {
		if m.features[name] {
			w.Features = append(w.Features, name)
		}
	}
	if m.features["leader.v1"] && s.leader != 0 {
		leader := s.leader
		w.Leader = &leader
	}
	if s.RulesID != "" {
		id := s.RulesID
		w.Rules.ID = &id
	}
	return w
}

// Disconnected follows a member's connection that ended: its place is held for the grace, and a leader that stays
// away hands the role on.
func (s *Space) Disconnected(m *Member, conn Conn) {
	if m == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if m.conn != conn || s.closed {
		return
	}
	m.conn, m.away = nil, true
	if s.rules != nil && m.Role == Participant {
		s.rules.Away(m.ID)
	}
	member := m
	m.timers = append(m.timers, time.AfterFunc(s.limits.Grace, func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if member.away && s.members[member.ID] == member {
			s.remove(member)
		}
	}))
	if s.leader == m.N {
		m.timers = append(m.timers, time.AfterFunc(leaderGrace, func() {
			s.mu.Lock()
			defer s.mu.Unlock()
			if member.away && s.leader == member.N {
				s.elect(member)
			}
		}))
	}
	s.announceMembers()
}

// Leave removes a member for good, at its own asking.
func (s *Space) Leave(m *Member) {
	if m == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.members[m.ID] == m {
		s.remove(m)
	}
}

// remove takes a member out; s.mu is held.
func (s *Space) remove(m *Member) {
	m.stopTimers()
	delete(s.members, m.ID)
	delete(s.byN, m.N)
	s.order = slices.DeleteFunc(s.order, func(id string) bool { return id == m.ID })
	if s.rules != nil && m.Role == Participant {
		s.rules.Leave(m.ID)
	}
	if m.conn != nil {
		m.conn.Close(CloseLeft, "Left the space.")
		m.conn = nil
	}
	if s.leader == m.N {
		s.elect(m)
	}
	s.announceMembers()
	s.activity = time.Now()
}

// elect gives the leader role to the lowest connected participant but going, or the lowest participant when none is
// connected (zirbel-net's host election); s.mu is held.
func (s *Space) elect(going *Member) {
	best := 0
	connected := false
	for _, m := range s.members {
		if m == going || m.Role != Participant {
			continue
		}
		here := m.conn != nil
		if best == 0 || (here && !connected) || (here == connected && m.N < best) {
			best, connected = m.N, here
		}
	}
	if best != s.leader {
		s.leader = best
		s.notify("space.leader", map[string]int{"leader": best}, nil)
	}
}

// prune drops expired tickets; s.mu is held.
func (s *Space) prune(now time.Time) {
	for key, t := range s.tickets {
		if now.After(t.expires) {
			delete(s.tickets, key)
		}
	}
}

func (s *Space) connected() bool {
	for _, m := range s.members {
		if m.conn != nil {
			return true
		}
	}
	return false
}
