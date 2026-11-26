package spaces

import (
	"encoding/json"
	"errors"
	"sync"
	"sync/atomic"
	"time"

	"skalet.app/skalet/internal/jsonrpc"
	"skalet.app/skalet/internal/spaces/rules"
)

// provider is an app's rules connection over the local socket: the rules its service provides, and the way to it.
type provider struct {
	app    string
	ids    map[string]bool
	tick   time.Duration // 0: the rules keep their own time
	out    func(message []byte) bool
	closed atomic.Bool

	mu      sync.Mutex
	nextID  int64
	waiting map[int64]chan *jsonrpc.Message
}

func (p *provider) serves(id string) bool { return p.ids[id] && !p.closed.Load() }
func (p *provider) alive() bool           { return !p.closed.Load() }

func (p *provider) notify(method string, params any) { p.out(jsonrpc.Notification(method, params)) }

// call sends a request and waits for its answer, at most five seconds.
func (p *provider) call(method string, params any) (*jsonrpc.Message, error) {
	p.mu.Lock()
	p.nextID++
	id := p.nextID
	answer := make(chan *jsonrpc.Message, 1)
	p.waiting[id] = answer
	p.mu.Unlock()
	defer func() {
		p.mu.Lock()
		delete(p.waiting, id)
		p.mu.Unlock()
	}()
	if !p.out(jsonrpc.Request(id, method, params)) {
		return nil, errors.New("the app's service isn't connected")
	}
	select {
	case message := <-answer:
		return message, nil
	case <-time.After(5 * time.Second):
		return nil, errors.New("the app's service didn't answer")
	}
}

// answered hands a response to the call waiting for it.
func (p *provider) answered(m *jsonrpc.Message) {
	var id int64
	if json.Unmarshal(m.ID, &id) != nil {
		return
	}
	p.mu.Lock()
	answer := p.waiting[id]
	p.mu.Unlock()
	if answer != nil {
		answer <- m
	}
}

// create asks the app's service for a space's rules: anew, or from restore, the last state they published.
func (p *provider) create(space *Space, id string, config json.RawMessage, restore json.RawMessage) (rules.Rules, *jsonrpc.Error) {
	params := map[string]any{"space": space.ID, "rules": id, "config": config}
	if config == nil {
		params["config"] = nil
	}
	if restore != nil {
		params["restore"] = restore
	}
	answer, err := p.call("rules.create", params)
	if err != nil {
		return nil, fail("unavailable", err.Error())
	}
	if answer.Error != nil {
		return nil, fail("protocol", "The app refused the space: "+answer.Error.Message)
	}
	return &remote{p: p, space: space.ID}, nil
}

func (p *provider) dispose(space string) {
	p.notify("rules.dispose", map[string]string{"space": space})
}

// remote is one space's rules in an app's service. What it says back comes as space.publish and space.reject.
type remote struct {
	p       *provider
	space   string
	elapsed time.Duration
}

func (r *remote) Join(m rules.Member) {
	r.p.notify("rules.join", map[string]any{"space": r.space, "member": m})
}
func (r *remote) Leave(id string) {
	r.p.notify("rules.leave", map[string]string{"space": r.space, "member": id})
}
func (r *remote) Away(id string) {
	r.p.notify("rules.away", map[string]string{"space": r.space, "member": id})
}
func (r *remote) Back(id string) {
	r.p.notify("rules.back", map[string]string{"space": r.space, "member": id})
}

func (r *remote) Act(id string, action json.RawMessage) rules.Outcome { return r.ActSeq(id, 0, action) }

func (r *remote) ActSeq(id string, seq int64, action json.RawMessage) rules.Outcome {
	r.p.notify("rules.act", map[string]any{"space": r.space, "member": id, "seq": seq, "action": action})
	return rules.Outcome{}
}

// Tick tells the rules of the time passing, at the rate they asked for; their state comes when they publish it.
func (r *remote) Tick(dt time.Duration) bool {
	if r.p.tick == 0 {
		return false
	}
	if r.elapsed += dt; r.elapsed >= r.p.tick {
		r.p.notify("rules.tick", map[string]any{"space": r.space, "dt": r.elapsed.Milliseconds()})
		r.elapsed = 0
	}
	return false
}

func (r *remote) Snapshot() json.RawMessage { return nil }

// provide makes an app's connection its rules' provider. Spaces with those rules whose provider had gone are given
// their rules again, restored from the state they last published.
func (k *Kernel) provide(app string, ids []string, tick time.Duration, out func([]byte) bool) *provider {
	p := &provider{app: app, ids: map[string]bool{}, tick: tick, out: out, waiting: map[int64]chan *jsonrpc.Message{}}
	for _, id := range ids {
		p.ids[id] = true
	}
	k.mu.Lock()
	old := k.providers[app]
	k.providers[app] = p
	k.mu.Unlock()
	if old != nil {
		old.closed.Store(true)
	}
	go k.restore(app, p)
	return p
}

func (k *Kernel) restore(app string, p *provider) {
	for _, s := range k.Spaces(app) {
		s.mu.Lock()
		orphan := s.remote != nil && s.remote != p && p.ids[s.RulesID]
		state := s.state
		s.mu.Unlock()
		if !orphan {
			continue
		}
		made, err := p.create(s, s.RulesID, nil, state)
		if err != nil {
			k.Close(s.ID, "app-stopped", "The app's rules couldn't take this space back.")
			continue
		}
		s.mu.Lock()
		s.rules, s.remote = made, p
		for _, m := range s.ordered() {
			if m.Role == Participant {
				made.Join(rules.Member{ID: m.ID, N: m.N, Name: m.Name, Kind: m.Kind})
			}
		}
		s.mu.Unlock()
	}
}

// lost marks an app's rules connection gone: its spaces refuse actions until it is back.
func (k *Kernel) lost(p *provider) {
	p.closed.Store(true)
	k.mu.Lock()
	if k.providers[p.app] == p {
		delete(k.providers, p.app)
	}
	k.mu.Unlock()
}
