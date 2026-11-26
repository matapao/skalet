// Package rules is the interface a space's rules implement: they interpret what members send as actions, and own the
// space's state. Skalet's kernel calls a space's rules one call at a time, with the space's lock held; it never reads
// an action itself. Rules are built in (sharedstate) or run in an app's own service, over the local socket.
package rules

import (
	"encoding/json"
	"time"
)

// Member is a member as rules see it. Observers never reach rules: only participants act.
type Member struct {
	ID   string `json:"id"`
	N    int    `json:"n"`
	Name string `json:"name"`
	Kind string `json:"kind"` // "person" or "agent"
}

// Rejection says why an action was refused: invalid-action, forbidden or unavailable, and a message for the member.
type Rejection struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// Outcome is what an action came to: refused, or taken, and then published now or on the next tick.
type Outcome struct {
	Reject     *Rejection
	PublishNow bool
}

// Rules interpret one space's actions and own its state. Zirbel's simulations had add, remove, suspend, apply, tick
// and snapshot; these add Back, and an outcome that can publish at once.
type Rules interface {
	Join(m Member)   // a participant took its place
	Leave(id string) // it left for good
	Away(id string)  // its connection dropped; its place is held
	Back(id string)  // it came back
	Act(id string, action json.RawMessage) Outcome
	Tick(dt time.Duration) (changed bool)
	Snapshot() json.RawMessage
}

// Factory makes a space's rules from the config the space was opened with, validated by the rules themselves.
type Factory func(config json.RawMessage) (Rules, error)

// Sequenced rules hear each action's sequence number too, as rules in an app's own service must, to refuse that one
// action later.
type Sequenced interface {
	ActSeq(id string, seq int64, action json.RawMessage) Outcome
}
