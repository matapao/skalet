package spaces

import (
	"skalet.app/skalet/internal/jsonrpc"
)

// Conn is one member's connection, whatever carries it: a WebSocket, an agent's MCP session. The kernel calls it with
// a space's lock held, so it never blocks and never calls back into the space.
type Conn interface {
	// Text sends one JSON-RPC message.
	Text(message []byte)
	// Binary sends one binary lane frame.
	Binary(frame []byte)
	// Buffered is what waits to be sent, in bytes: a connection far behind misses unreliable messages.
	Buffered() int
	// Close ends the connection with a WebSocket close code.
	Close(code int, reason string)
}

// Close codes Spaces sends.
const (
	CloseLeft     = 1000
	CloseStopping = 1001
	ClosePolicy   = 1008
	CloseReplaced = 4001 // the member connected again elsewhere
	CloseClosed   = 4002 // the space closed
	CloseExpired  = 4003 // the credential expired
)

// Roles and kinds of member.
const (
	Participant = "participant"
	Observer    = "observer"
	Person      = "person"
	Agent       = "agent"
)

// Credential is how a hello asks for a place: an existing member's resume token, a one-time ticket, or a link's
// invite with a name and a role.
type Credential struct {
	Resume string `json:"resume,omitempty"`
	Ticket string `json:"ticket,omitempty"`
	Invite string `json:"invite,omitempty"`
	Name   string `json:"name,omitempty"`
	Role   string `json:"role,omitempty"`
}

// MemberInfo is a member as the others see it.
type MemberInfo struct {
	ID        string `json:"id"`
	N         int    `json:"n"`
	Name      string `json:"name"`
	Role      string `json:"role"`
	Kind      string `json:"kind"`
	Connected bool   `json:"connected"`
	Away      bool   `json:"away"`
}

// Self is the member a hello's result names: itself, without its connection's state.
type Self struct {
	ID   string `json:"id"`
	N    int    `json:"n"`
	Name string `json:"name"`
	Role string `json:"role"`
	Kind string `json:"kind"`
}

// Welcome is a hello's result.
type Welcome struct {
	Protocol int        `json:"protocol"`
	Features []string   `json:"features"`
	Member   Self       `json:"member"`
	Resume   string     `json:"resume"`
	Ack      int64      `json:"ack"`
	Leader   *int       `json:"leader,omitempty"`
	Rules    RulesInfo  `json:"rules"`
	Limits   LimitsInfo `json:"limits"`
	Time     int64      `json:"time"`
}

// RulesInfo names a space's rules; ID is null for a space without.
type RulesInfo struct {
	ID *string `json:"id"`
}

// LimitsInfo are the limits a client keeps to.
type LimitsInfo struct {
	JSONBytes         int `json:"jsonBytes"`
	BinaryBytes       int `json:"binaryBytes"`
	MessagesPerSecond int `json:"messagesPerSecond"`
}

// Protocol is Spaces' major version.
const Protocol = 1

// The features a hello may ask for; members.v1 and state.v1 are always on.
var features = []string{"members.v1", "state.v1", "leader.v1", "time.v1", "bin.v1", "handover.v1", "proof.v1"}

func fail(word, message string) *jsonrpc.Error { return jsonrpc.Fail(word, message) }
