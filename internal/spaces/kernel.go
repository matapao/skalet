package spaces

import (
	"crypto/rand"
	"encoding/json"
	"math/big"
	"slices"
	"strings"
	"sync"
	"time"

	"skalet.app/skalet/internal/jsonrpc"
	"skalet.app/skalet/internal/manifest"
	"skalet.app/skalet/internal/spaces/rules"
	"skalet.app/skalet/internal/spaces/rules/sharedstate"
)

// builtin are the rules built into Skalet, by id.
var builtin = map[string]rules.Factory{sharedstate.ID: sharedstate.New}

// Kernel holds every open space on the device.
type Kernel struct {
	mu        sync.Mutex
	spaces    map[string]*Space
	providers map[string]*provider // each app's rules connection, by app id
	grants    map[string]*Grant
	wrong     map[string][]time.Time // wrong codes by the address that typed them
	stop      chan struct{}
	done      chan struct{}
}

// New starts the kernel and its tick.
func New() *Kernel {
	k := &Kernel{spaces: map[string]*Space{}, providers: map[string]*provider{}, grants: map[string]*Grant{},
		wrong: map[string][]time.Time{}, stop: make(chan struct{}), done: make(chan struct{})}
	go k.run()
	return k
}

// App is what opening a space needs to know of its app.
type App struct {
	ID        string
	Spaces    *manifest.Spaces
	Listeners map[string]manifest.Listener
}

// Open is a space's opening, as a page, the app's service or the owner asks for it.
type Open struct {
	Rules        *string         `json:"rules"`
	Config       json.RawMessage `json:"config,omitempty"`
	Listener     string          `json:"listener"`
	Members      *OpenMembers    `json:"members,omitempty"`
	Code         OpenCode        `json:"code"`
	Binary       bool            `json:"binary,omitempty"`
	GraceSeconds int             `json:"graceSeconds,omitempty"`
}

// OpenCode is whether a space gets a code: Picked for one Skalet picks, or Chosen, the code itself (four of
// codeAlphabet), which only the app's service may choose: an app with codes of its own picks them all from one set,
// and Skalet's never collide with its own.
type OpenCode struct {
	Picked bool
	Chosen string
}

// UnmarshalJSON takes true, false or a code.
func (c *OpenCode) UnmarshalJSON(data []byte) error {
	if json.Unmarshal(data, &c.Chosen) == nil {
		return nil
	}
	return json.Unmarshal(data, &c.Picked)
}

// OpenMembers are how many of each role a space takes, within its app's limits.
type OpenMembers struct {
	Participants int `json:"participants,omitempty"`
	Observers    int `json:"observers,omitempty"`
}

// Open opens a space for app, by "owner", "app", or a guest's address.
func (k *Kernel) Open(app App, o Open, by string) (*Space, *jsonrpc.Error) {
	limits, perApp := appLimits(app.Spaces)
	if _, ok := app.Listeners[o.Listener]; !ok {
		return nil, fail("protocol", "The app has no listener "+o.Listener+".")
	}
	if chosen := o.Code.Chosen; chosen != "" {
		if by != "app" {
			return nil, fail("forbidden", "Only the app's own service chooses a space's code.")
		}
		if len(chosen) != 4 || strings.Trim(chosen, codeAlphabet) != "" {
			return nil, fail("protocol", "A code is four of "+codeAlphabet+".")
		}
	}
	rulesID := ""
	if o.Rules != nil {
		rulesID = *o.Rules
	}
	space := &Space{k: k, ID: spaceID(), App: app.ID, Listener: o.Listener, RulesID: rulesID, OpenedBy: by,
		binary: o.Binary && app.Spaces != nil && app.Spaces.Binary, limits: limits, invite: secret(),
		expires: time.Now().Add(inviteLifetime), members: map[string]*Member{}, byN: map[int]*Member{},
		tickets: map[string]ticket{}, activity: time.Now()}
	if o.Members != nil {
		space.limits.Participants = pick(o.Members.Participants, limits.Participants, limits.Participants)
		space.limits.Observers = min(o.Members.Observers, limits.Observers)
	}
	if o.GraceSeconds > 0 {
		space.limits.Grace = min(max(time.Duration(o.GraceSeconds)*time.Second, minGrace), limits.Grace)
	}
	if err := k.makeRules(app, space, rulesID, o.Config); err != nil {
		return nil, err
	}
	if err := k.admit(space, by, perApp, o.Code); err != nil {
		if space.remote != nil {
			space.remote.dispose(space.ID) // the rules the app's service made for it
		}
		return nil, err
	}
	return space, nil
}

// admit takes a new space in, within the device's, the app's and guests' limits, with its code.
func (k *Kernel) admit(space *Space, by string, perApp int, code OpenCode) *jsonrpc.Error {
	k.mu.Lock()
	defer k.mu.Unlock()
	if err := k.room(space.App, by, perApp); err != nil {
		return err
	}
	switch {
	case code.Chosen != "":
		if k.coded(code.Chosen) {
			return fail("taken", "Another space has the code "+code.Chosen+".")
		}
		space.Code = code.Chosen
	case code.Picked:
		space.Code = k.freeCode()
	}
	k.spaces[space.ID] = space
	return nil
}

func (k *Kernel) makeRules(app App, space *Space, id string, config json.RawMessage) *jsonrpc.Error {
	if id == "" {
		return nil
	}
	declared := app.Spaces != nil && (slices.Contains(app.Spaces.Builtin, id) || slices.Contains(app.Spaces.Rules, id))
	if !declared {
		return fail("forbidden", "The app's manifest doesn't name the rules "+id+".")
	}
	if factory, ok := builtin[id]; ok && slices.Contains(app.Spaces.Builtin, id) {
		made, err := factory(config)
		if err != nil {
			return fail("protocol", err.Error())
		}
		space.rules = made
		return nil
	}
	k.mu.Lock()
	p := k.providers[app.ID]
	k.mu.Unlock()
	if p == nil || !p.serves(id) {
		return fail("unavailable", "The app's service doesn't provide the rules "+id+" now.")
	}
	made, err := p.create(space, id, config, nil)
	if err != nil {
		return err
	}
	space.rules, space.remote = made, p
	return nil
}

// room refuses a space over the device's, the app's or a guest's limits; k.mu is held.
func (k *Kernel) room(app, by string, perApp int) *jsonrpc.Error {
	byApp, byGuests, byThisGuest := 0, 0, 0
	for _, s := range k.spaces {
		if s.App == app {
			byApp++
		}
		if s.OpenedBy != "owner" && s.OpenedBy != "app" {
			byGuests++
			if s.OpenedBy == by {
				byThisGuest++
			}
		}
	}
	guest := by != "owner" && by != "app"
	switch {
	case len(k.spaces) >= maxSpaces:
		return fail("full", "Skalet has as many spaces open as it takes. Close one first.")
	case byApp >= perApp:
		return fail("full", "The app has as many spaces open as it takes. Close one first.")
	case guest && (byGuests >= guestSpaces || byThisGuest >= guestSpacesPerAddress):
		return fail("full", "Guests have as many spaces open as they may. Join one by its code instead.")
	}
	return nil
}

// Get is an open space.
func (k *Kernel) Get(id string) *Space {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.spaces[id]
}

// Spaces are an app's open spaces.
func (k *Kernel) Spaces(app string) []*Space {
	k.mu.Lock()
	defer k.mu.Unlock()
	list := []*Space{}
	for _, s := range k.spaces {
		if s.App == app {
			list = append(list, s)
		}
	}
	return list
}

// Close closes a space: every member hears why, and goes.
func (k *Kernel) Close(id, reason, message string) {
	k.mu.Lock()
	s := k.spaces[id]
	delete(k.spaces, id)
	ended := []*Grant{}
	for token, g := range k.grants {
		if g.space == id {
			delete(k.grants, token)
			ended = append(ended, g)
		}
	}
	k.mu.Unlock()
	if s != nil {
		s.close(reason, message)
	}
	for _, g := range ended {
		g.end(nil) // the space's closing took its members
	}
}

// CloseApp closes every space of an app, as when it updates or is removed.
func (k *Kernel) CloseApp(app, reason, message string) {
	for _, s := range k.Spaces(app) {
		k.Close(s.ID, reason, message)
	}
}

func (s *Space) close(reason, message string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return
	}
	s.closed = true
	note := jsonrpc.Notification("space.closed", map[string]string{"reason": reason, "message": message})
	for _, m := range s.members {
		m.stopTimers()
		if m.conn != nil {
			m.conn.Text(note)
			m.conn.Close(CloseClosed, "The space closed.")
			m.conn = nil
		}
	}
	if s.remote != nil {
		s.remote.dispose(s.ID)
	}
}

// Dispose closes every space and stops the tick.
func (k *Kernel) Dispose() {
	close(k.stop)
	<-k.done
	k.mu.Lock()
	ids := make([]string, 0, len(k.spaces))
	for id := range k.spaces {
		ids = append(ids, id)
	}
	k.mu.Unlock()
	for _, id := range ids {
		k.Close(id, "closed", "Skalet is stopping.")
	}
}

func (k *Kernel) run() {
	defer close(k.done)
	ticker := time.NewTicker(tickInterval)
	defer ticker.Stop()
	for {
		select {
		case <-k.stop:
			return
		case <-ticker.C:
			k.mu.Lock()
			list := make([]*Space, 0, len(k.spaces))
			for _, s := range k.spaces {
				list = append(list, s)
			}
			k.mu.Unlock()
			for _, s := range list {
				if !s.step(time.Now()) {
					k.Close(s.ID, "idle", "Nobody has been here for a while.")
				}
			}
			k.expireGrants(time.Now())
		}
	}
}

// step runs one tick of a space, and reports whether it stays open: a space nobody is in closes after its idle limit,
// unless the owner or its app opened it and its invite still holds.
func (s *Space) step(now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.prune(now)
	if !s.connected() && now.Sub(s.activity) > idleLimit {
		guest := s.OpenedBy != "owner" && s.OpenedBy != "app"
		if guest || !now.Before(s.expires) {
			return false
		}
	}
	if s.rules != nil && s.rules.Tick(tickInterval) && s.remote == nil {
		s.broadcast()
	}
	return true
}

// Codes are four characters without 0, O, 1 or I, which read as one another.
const codeAlphabet = "23456789ABCDEFGHJKLMNPQRSTUVWXYZ"

// freeCode is a code no open space has; k.mu is held.
func (k *Kernel) freeCode() string {
	for {
		code := make([]byte, 4)
		for i := range code {
			n, _ := rand.Int(rand.Reader, big.NewInt(int64(len(codeAlphabet))))
			code[i] = codeAlphabet[n.Int64()]
		}
		if !k.coded(string(code)) {
			return string(code)
		}
	}
}

// coded reports whether an open space has the code; k.mu is held.
func (k *Kernel) coded(code string) bool {
	for _, s := range k.spaces {
		if s.Code == code {
			return true
		}
	}
	return false
}

// ByCode finds an open space by its code, typed by the guest at address: any case, spaces and dashes. Wrong codes are
// limited per address, ten a minute.
func (k *Kernel) ByCode(typed, address string) (*Space, *jsonrpc.Error) {
	code := strings.ToUpper(strings.NewReplacer(" ", "", "-", "").Replace(typed))
	k.mu.Lock()
	defer k.mu.Unlock()
	now := time.Now()
	recent := slices.DeleteFunc(k.wrong[address], func(at time.Time) bool { return now.Sub(at) > time.Minute })
	if len(recent) >= 10 {
		return nil, fail("rate", "Too many wrong codes. Wait a minute and try again.")
	}
	for _, s := range k.spaces {
		if s.Code != "" && same(s.Code, code) {
			return s, nil
		}
	}
	if len(k.wrong) > 4096 { // forget the oldest addresses rather than grow without end
		k.wrong = map[string][]time.Time{}
	}
	k.wrong[address] = append(recent, now)
	return nil, fail("expired", "No space has that code.")
}
