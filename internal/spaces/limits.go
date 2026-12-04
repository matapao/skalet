// Package spaces is Skalet's net layer: one service every app uses to share with the members of a space, as a device's
// network card serves every program. The kernel holds spaces, their members, credentials and codes, the leader role,
// the order of actions, snapshots and fan-out, within its caps. What members send is the app's own: the kernel reads
// only JSON-RPC envelopes and the binary lane's header, and passes payloads on tagged with their sender. Rules,
// encodings and transports plug in.
package spaces

import (
	"time"

	"skalet.app/skalet/internal/manifest"
)

// Limits bound one space.
type Limits struct {
	Participants      int
	Observers         int
	JSONBytes         int
	BinaryBytes       int
	MessagesPerSecond int
	Grace             time.Duration // how long a dropped member's place is held
	AgentInterval     time.Duration // how often an agent hears of a new state, at most
}

// Caps are Skalet's own, over every app's declarations.
var Caps = Limits{Participants: 64, Observers: 16, JSONBytes: 64 << 10, BinaryBytes: 1 << 20, MessagesPerSecond: 240,
	Grace: 10 * time.Minute, AgentInterval: time.Second}

// Defaults are what a space gets that its app declares nothing for: a room of friends, at the pace of people. A
// real-time app that sends large states declares a larger binaryBytes in its manifest.
var Defaults = Limits{Participants: 8, Observers: 4, JSONBytes: 16 << 10, BinaryBytes: 64 << 10, MessagesPerSecond: 60,
	Grace: 90 * time.Second, AgentInterval: 2 * time.Second}

// Other limits.
const (
	maxMembers      = 253 // member numbers 1 to 253 on the binary lane; 254, 255 and 0 mean other things
	maxSpaces       = 64  // open on the device
	maxSpacesPerApp = 32  // half the device's, so one app never takes every space
	// minGrace is the shortest hold a space may ask for a dropped member: a page reloading, or a phone changing
	// networks, comes back within it.
	minGrace = 5 * time.Second
	// inviteLifetime is how long a space's link lets people in: an evening's game or meeting, and no link that works
	// for good once shared.
	inviteLifetime = 4 * time.Hour
	// idleLimit is how long a space nobody is in stays open: long enough to come back from a break, and no space a guest
	// opened is left behind.
	idleLimit  = 20 * time.Minute
	codeTicket = 5 * time.Minute // someone may read out a code before they go in
	// leaderGrace is how long a leader who dropped keeps the role before another is elected: a reload comes back within
	// it, and the others wait no longer than a moment for a leader that is gone.
	leaderGrace = 2500 * time.Millisecond
	// Binary frames a second, per connection: the binary lane's own budget, apart from messagesPerSecond, which counts
	// JSON-RPC messages only. A 60 Hz sync() sends 60 frames a second, beside its clock's requests: four times that
	// leaves room for bursts.
	binaryFramesPerSecond = 240
	// tickInterval is how often a space's rules hear the time pass: 20 times a second, a game's pace, and a light load
	// on a device with many spaces open.
	tickInterval  = 50 * time.Millisecond
	awayQueue     = 256 << 10 // reliable binary bytes kept for an away member, past which it leaves
	unreliableLag = 16 << 10  // a connection this far behind misses unreliable messages
	// Opening spaces from guests' pages: a few each, and a bound on them all, so guests can't crowd out the owner.
	guestSpacesPerAddress = 3
	guestSpaces           = 16
)

func pick(declared, fallback, cap int) int {
	value := fallback
	if declared > 0 {
		value = declared
	}
	return min(value, cap)
}

// appLimits are an app's ceilings: its declarations within Skalet's caps, Skalet's defaults where it declares none.
func appLimits(s *manifest.Spaces) (Limits, int) {
	declared := manifest.Limits{}
	if s != nil {
		declared = s.Limits
	}
	l := Limits{
		Participants:      pick(declared.Participants, Defaults.Participants, Caps.Participants),
		Observers:         pick(declared.Observers, Defaults.Observers, Caps.Observers),
		JSONBytes:         pick(declared.JSONBytes, Defaults.JSONBytes, Caps.JSONBytes),
		BinaryBytes:       pick(declared.BinaryBytes, Defaults.BinaryBytes, Caps.BinaryBytes),
		MessagesPerSecond: pick(declared.MessagesPerSecond, Defaults.MessagesPerSecond, Caps.MessagesPerSecond),
		Grace:             time.Duration(pick(declared.GraceSeconds, int(Defaults.Grace/time.Second), int(Caps.Grace/time.Second))) * time.Second,
		AgentInterval:     max(time.Duration(declared.AgentIntervalMs)*time.Millisecond, Caps.AgentInterval),
	}
	if declared.AgentIntervalMs == 0 {
		l.AgentInterval = Defaults.AgentInterval
	}
	return l, pick(declared.OpenSpaces, maxSpacesPerApp, maxSpacesPerApp)
}

// timeNow and timeZero, beside the limits, for the code that reads clocks.
var timeNow = time.Now

var timeZero time.Time
