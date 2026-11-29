package spaces

import (
	"errors"
	"time"
)

// The binary lane (feature bin.v1), a frame of messages with none of its own for the system:
//
//	frame    = kind:u8 (0)  message+
//	message  = channel:u8  peer:u8  lenflags:varint  payload[len]
//	lenflags = len * 2 + (unreliable ? 1 : 0)             varint: unsigned LEB128
//	peer     to Skalet:   0 everyone else · 255 the leader · 254 the rules · 1–253 a member
//	         from Skalet: the sender's number · 254 the rules · 0 Skalet
const (
	peerAll    = 0
	peerRules  = 254
	peerLeader = 255
)

var errFrame = errors.New("a binary frame that isn't the binary lane's")

// ErrTooBig is a binary message over the space's limit.
var ErrTooBig = errors.New("a binary message over the space's limit")

type laneMessage struct {
	channel, peer byte
	unreliable    bool
	payload       []byte
}

// readFrame splits a frame into its messages, refusing one that is cut short or malformed.
func readFrame(frame []byte, limit int) ([]laneMessage, error) {
	if len(frame) < 1 || frame[0] != 0 {
		return nil, errFrame
	}
	messages := []laneMessage{}
	for at := 1; at < len(frame); {
		if at+3 > len(frame) {
			return nil, errFrame
		}
		channel, peer := frame[at], frame[at+1]
		at += 2
		lenflags, shift := uint64(0), uint(0)
		for i := 0; ; i++ {
			if at >= len(frame) || i == 6 { // six varint bytes reach 2^42, far past any limit
				return nil, errFrame
			}
			b := frame[at]
			at++
			lenflags |= uint64(b&0x7f) << shift
			if b < 0x80 {
				break
			}
			shift += 7
		}
		size := lenflags / 2
		if limit < 0 || size > uint64(limit) { // #nosec G115 -- limit is not negative here
			return nil, ErrTooBig
		}
		n := int(size) // #nosec G115 -- at most limit, an int
		if n > len(frame)-at {
			return nil, errFrame
		}
		messages = append(messages, laneMessage{channel, peer, lenflags%2 == 1, frame[at : at+n]})
		at += n
	}
	return messages, nil
}

func appendMessage(out []byte, channel, peer byte, payload []byte, unreliable bool) []byte {
	lenflags := uint64(len(payload)) * 2
	if unreliable {
		lenflags++
	}
	out = append(out, channel, peer)
	for lenflags >= 0x80 {
		out = append(out, byte(lenflags)|0x80)
		lenflags >>= 7
	}
	out = append(out, byte(lenflags))
	return append(out, payload...)
}

// Binary routes a member's binary frame: every message to its peer, tagged with the sender, and each recipient's
// messages from this frame sent as one frame, reliable ones first. A member away keeps reliable messages up to
// awayQueue bytes, and leaves past that.
func (s *Space) Binary(m *Member, frame []byte) error {
	if m == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.members[m.ID] != m || !m.features["bin.v1"] {
		return nil
	}
	messages, err := readFrame(frame, s.limits.BinaryBytes)
	if err != nil {
		return err
	}
	s.activity = time.Now()
	touched := map[*Member][2][]byte{} // reliable, unreliable
	for _, message := range messages {
		for _, target := range s.binaryTargets(m, message.peer) {
			lanes := touched[target]
			if message.unreliable {
				if target.away || (target.conn != nil && target.conn.Buffered() > unreliableLag) {
					continue
				}
				lanes[1] = appendMessage(lanes[1], message.channel, byte(m.N), message.payload, true) // #nosec G115 -- N is 1 to 253
			} else {
				lanes[0] = appendMessage(lanes[0], message.channel, byte(m.N), message.payload, false) // #nosec G115 -- N is 1 to 253
			}
			touched[target] = lanes
		}
	}
	for target, lanes := range touched {
		if target.away {
			if lanes[0] != nil {
				target.queue = append(target.queue, lanes[0])
				target.queued += len(lanes[0])
				if target.queued > awayQueue {
					s.remove(target)
				}
			}
			continue
		}
		if target.conn != nil && (lanes[0] != nil || lanes[1] != nil) {
			out := append([]byte{0}, lanes[0]...)
			target.conn.Binary(append(out, lanes[1]...))
		}
	}
	return nil
}

// binaryTargets are who a message's peer byte names, of the members with the binary lane: everyone but the sender,
// the leader, or one member, the sender too when the leader or the number is its own.
func (s *Space) binaryTargets(from *Member, peer byte) []*Member {
	switch peer {
	case peerAll:
		list := []*Member{}
		for _, member := range s.ordered() {
			if member != from && member.features["bin.v1"] {
				list = append(list, member)
			}
		}
		return list
	case peerRules:
		return nil // rules take JSON actions; binary to the rules waits for a rules plug-in that speaks it
	case peerLeader:
		if leader := s.byN[s.leader]; leader != nil && leader.features["bin.v1"] {
			return []*Member{leader}
		}
		return nil
	}
	if target := s.byN[int(peer)]; target != nil && target.features["bin.v1"] {
		return []*Member{target}
	}
	return nil
}

// flushQueue sends what an away member missed of the reliable messages, now that it is back; s.mu is held.
func (s *Space) flushQueue(m *Member) {
	if m.conn == nil || len(m.queue) == 0 || !m.features["bin.v1"] {
		m.queue, m.queued = nil, 0
		return
	}
	out := []byte{0}
	for _, part := range m.queue {
		out = append(out, part...)
	}
	m.queue, m.queued = nil, 0
	m.conn.Binary(out)
}
