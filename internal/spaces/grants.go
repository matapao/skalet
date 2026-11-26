package spaces

import (
	"time"
)

// Grant is an agent's place in one space, which the app that runs the agent asked for: the agent reaches the space
// through Skalet's MCP door with it, and gets a member of kind agent.
type Grant struct {
	space   string
	role    string
	name    string
	expires time.Time
	member  *Member
}

// NewGrant makes a grant for one space, a role and a name, for ttl.
func (k *Kernel) NewGrant(space *Space, role, name string, ttl time.Duration) string {
	token := secret()
	k.mu.Lock()
	defer k.mu.Unlock()
	k.grants[token] = &Grant{space: space.ID, role: role, name: name, expires: time.Now().Add(ttl)}
	return token
}

// UseGrant finds a grant and its space, while both hold.
func (k *Kernel) UseGrant(token string) (*Grant, *Space) {
	k.mu.Lock()
	defer k.mu.Unlock()
	for key, g := range k.grants {
		if same(key, token) {
			if time.Now().After(g.expires) {
				delete(k.grants, key)
				return nil, nil
			}
			return g, k.spaces[g.space]
		}
	}
	return nil, nil
}

// Revoke ends a grant, and its agent's place.
func (k *Kernel) Revoke(token string) {
	k.mu.Lock()
	g := k.grants[token]
	delete(k.grants, token)
	var s *Space
	if g != nil {
		s = k.spaces[g.space]
	}
	k.mu.Unlock()
	if g != nil && g.member != nil && s != nil {
		s.Leave(g.member)
	}
}
