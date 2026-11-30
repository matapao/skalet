package spaces

import (
	"sync"
	"time"
)

// Grant is an agent's place in one space, which the app that runs the agent asked for: the agent reaches the space
// through Skalet's MCP door with it, and gets a member of kind agent. The grant holds the agent's session, so the
// session goes with it.
type Grant struct {
	space   string
	role    string
	name    string
	expires time.Time
	session *agentSession
}

// agentSession is an agent's side of its grant: what it heard, and its member once it joins. mu keeps one tool call at
// a time; place guards the member, which the grant's end takes without waiting for a call (a wait lasts 25 s).
type agentSession struct {
	mu   sync.Mutex
	conn *agentConn
	seq  int64

	place  sync.Mutex
	member *Member
	ended  bool
}

// joined is the session's member, nil before it joins; ended once its grant has.
func (a *agentSession) joined() (*Member, bool) {
	a.place.Lock()
	defer a.place.Unlock()
	return a.member, a.ended
}

// take keeps the member a join made, unless the grant ended meanwhile: then the caller lets it go.
func (a *agentSession) take(m *Member) bool {
	a.place.Lock()
	defer a.place.Unlock()
	if a.ended {
		return false
	}
	a.member = m
	return true
}

// NewGrant makes a grant for one space, a role and a name, for ttl.
func (k *Kernel) NewGrant(space *Space, role, name string, ttl time.Duration) string {
	token := secret()
	k.mu.Lock()
	defer k.mu.Unlock()
	k.grants[token] = &Grant{space: space.ID, role: role, name: name, expires: time.Now().Add(ttl),
		session: &agentSession{conn: newAgentConn()}}
	return token
}

// UseGrant finds a grant and its space, while both hold. A grant past its time ends here, if the tick hasn't ended it.
func (k *Kernel) UseGrant(token string) (*Grant, *Space) {
	k.mu.Lock()
	for key, g := range k.grants {
		if same(key, token) {
			s := k.spaces[g.space]
			if time.Now().After(g.expires) {
				delete(k.grants, key)
				k.mu.Unlock()
				g.end(s)
				return nil, nil
			}
			k.mu.Unlock()
			return g, s
		}
	}
	k.mu.Unlock()
	return nil, nil
}

// Revoke ends a grant: its app takes it back, or its agent leaves.
func (k *Kernel) Revoke(token string) {
	k.mu.Lock()
	g := k.grants[token]
	delete(k.grants, token)
	var s *Space
	if g != nil {
		s = k.spaces[g.space]
	}
	k.mu.Unlock()
	if g != nil {
		g.end(s)
	}
}

// expireGrants ends every grant past its time, on the kernel's tick, whether or not its agent calls again.
func (k *Kernel) expireGrants(now time.Time) {
	k.mu.Lock()
	ended := map[*Grant]*Space{}
	for token, g := range k.grants {
		if now.After(g.expires) {
			delete(k.grants, token)
			ended[g] = k.spaces[g.space]
		}
	}
	k.mu.Unlock()
	for g, s := range ended {
		g.end(s)
	}
}

// end is a grant's one way out, taken out of the kernel's grants first, whatever ended it: its time, a revoke, its
// agent's leave, or its space's closing. Its agent leaves its place in s (nil when the space is gone), and its session
// takes no other.
func (g *Grant) end(s *Space) {
	g.session.place.Lock()
	member := g.session.member
	g.session.member, g.session.ended = nil, true
	g.session.place.Unlock()
	if s != nil {
		s.Leave(member)
	}
}
