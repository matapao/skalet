package spaces

import (
	"slices"
	"time"

	"skalet.app/skalet/internal/jsonrpc"
)

// A member's own credentials for somewhere else: a hand-over ticket, which seats its holder as the member on another
// page or device, and a proof, which tells the app's own service which member a page is. A member asks for either on
// the connection it holds (handover.v1, proof.v1), so no member gets another's. The app's service may also hand over a
// member it knows (space.ticket with a member), and checks a proof over the local socket (space.member).
const (
	handoverTicket  = 5 * time.Minute // as long as a code's ticket: someone carries it to the other screen
	proofLifetime   = time.Minute
	proofsPerMember = 8 // waiting at once; past them the oldest goes
)

// Handover is a one-time credential for a member's own place, which its holder takes over: the same member, its
// number, role and state, on another page or device. The member's connection is replaced (4001), and its resume token
// is a new one, so the page that held the place doesn't take it back. A member has one at a time: a new one replaces
// the one before.
func (s *Space) Handover(member string, lifetime time.Duration) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return "", fail("closed", "This space has closed.")
	}
	m := s.members[member]
	if m == nil {
		return "", fail("expired", "No such member is in the space.")
	}
	return s.handover(m, lifetime), nil
}

// OwnHandover is the hand-over a member asks for on its own connection.
func (s *Space) OwnHandover(m *Member, conn Conn) (string, *jsonrpc.Error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.asking(m, conn, "handover.v1"); err != nil {
		return "", err
	}
	return s.handover(m, handoverTicket), nil
}

// handover is a member's ticket, in place of one it had; s.mu is held.
func (s *Space) handover(m *Member, lifetime time.Duration) string {
	for key, t := range s.tickets {
		if t.member == m.ID {
			delete(s.tickets, key)
		}
	}
	key := secret()
	s.tickets[key] = ticket{expires: time.Now().Add(lifetime), member: m.ID}
	return key
}

// Proof is a one-time proof of a member, for the app's own service: the page passes it on, and the service asks the
// local socket which member it names. It holds for proofLifetime.
func (s *Space) Proof(m *Member, conn Conn) (string, *jsonrpc.Error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.asking(m, conn, "proof.v1"); err != nil {
		return "", err
	}
	now := time.Now()
	m.proofs = slices.DeleteFunc(m.proofs, func(p proof) bool { return !now.Before(p.expires) })
	if len(m.proofs) >= proofsPerMember {
		m.proofs = slices.Delete(m.proofs, 0, 1) // the oldest: they are kept in the order they were made
	}
	key := secret()
	m.proofs = append(m.proofs, proof{key, now.Add(proofLifetime)})
	return key, nil
}

// proof is one of a member's proofs, and when it stops holding.
type proof struct {
	key     string
	expires time.Time
}

// Proven is the member a proof names, and uses the proof up: false when no member holds it, or it expired.
func (s *Space) Proven(proof string) (MemberInfo, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, m := range s.members {
		for i, p := range m.proofs {
			if !same(p.key, proof) {
				continue
			}
			m.proofs = slices.Delete(m.proofs, i, i+1)
			if !time.Now().Before(p.expires) {
				return MemberInfo{}, false
			}
			return m.info(), true
		}
	}
	return MemberInfo{}, false
}

// asking checks that a member asks on the connection it holds now, with the feature its hello turned on; s.mu is
// held.
func (s *Space) asking(m *Member, conn Conn, feature string) *jsonrpc.Error {
	switch {
	case s.closed:
		return fail("closed", "This space has closed.")
	case m == nil || s.members[m.ID] != m || m.conn != conn:
		return fail("expired", "This connection no longer holds the member.")
	case !m.features[feature]:
		return fail("protocol", "Ask for "+feature+" in the hello first.")
	}
	return nil
}

// TicketLink is a ticket's link on base: a listener's address with its join path.
func (s *Space) TicketLink(base, ticket string) string {
	return base + "#skalet.space=" + s.ID + "&skalet.ticket=" + ticket
}
