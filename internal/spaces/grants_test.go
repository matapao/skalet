package spaces

import (
	"encoding/json"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"skalet.app/skalet/internal/manifest"
)

// agentIn has an agent take its place through the MCP door with a new grant, and returns the grant.
func agentIn(t *testing.T, r *rig, url string, space *Space) string {
	t.Helper()
	grant := r.k.NewGrant(space, Participant, "Helper", time.Hour)
	if joined, isError := tool(t, url, grant, "space_join", map[string]any{}); isError {
		t.Fatal(joined)
	}
	return grant
}

// agents are the places agents hold in a space: none once it has closed.
func agents(s *Space) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return 0
	}
	n := 0
	for _, m := range s.members {
		if m.Kind == Agent {
			n++
		}
	}
	return n
}

// However a grant ends (its time, the tick, a revoke, its agent's leave, its space's closing), it ends one way: its
// agent's place is given up, and its session takes no other.
func TestEveryEndOfAGrantGivesItsPlaceUp(t *testing.T) {
	r := newRig(t, testApp(manifest.Limits{}))
	door := httptest.NewServer(&MCPDoor{K: r.k})
	defer door.Close()
	ends := map[string]func(space *Space, grant string){
		"its time, as the agent calls": func(_ *Space, grant string) {
			expire(r.k, grant)
			if g, _ := r.k.UseGrant(grant); g != nil {
				t.Fatal("an expired grant was used")
			}
		},
		"its time, on the tick": func(_ *Space, grant string) {
			expire(r.k, grant)
			r.k.expireGrants(time.Now())
		},
		"a revoke": func(_ *Space, grant string) { r.k.Revoke(grant) },
		"its agent's leave": func(_ *Space, grant string) {
			if left, isError := tool(t, door.URL, grant, "space_leave", map[string]any{}); isError {
				t.Fatal(left)
			}
		},
		"its space's closing": func(space *Space, _ string) { r.k.Close(space.ID, "closed", "Closed.") },
	}
	for name, end := range ends {
		space := r.open(t, Open{Rules: sharedState(), Listener: "main"})
		grant := agentIn(t, r, door.URL, space)
		r.k.mu.Lock()
		g := r.k.grants[grant]
		r.k.mu.Unlock()
		if g == nil {
			t.Fatal(name, ": no grant")
			return
		}
		session := g.session
		if agents(space) != 1 {
			t.Fatal(name, ": the agent has no place")
		}
		end(space, grant)
		r.k.mu.Lock()
		_, kept := r.k.grants[grant]
		r.k.mu.Unlock()
		if member, ended := session.joined(); kept || !ended || member != nil || agents(space) != 0 {
			t.Fatalf("%s: the grant kept=%v, its session ended=%v with a member=%v, %d agents in the space", name, kept,
				ended, member != nil, agents(space))
		}
	}
}

// A grant that ends as its agent joins leaves no member behind it.
func TestAJoinAfterItsGrantEndedLeavesNoMember(t *testing.T) {
	r := newRig(t, testApp(manifest.Limits{}))
	space := r.open(t, Open{Rules: sharedState(), Listener: "main"})
	token := r.k.NewGrant(space, Participant, "Helper", time.Hour)
	g, s := r.k.UseGrant(token)
	if g == nil || s == nil {
		t.Fatal("a new grant isn't there")
		return
	}
	r.k.Revoke(token) // after the door found the grant, before the join
	door := &MCPDoor{K: r.k}
	if out := door.tool(token, g, s, "space_join", nil); out["isError"] != true {
		t.Fatal("an ended grant joined:", out)
	}
	if agents(space) != 0 {
		t.Fatal("the join took a place for an ended grant")
	}
}

func expire(k *Kernel, grant string) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if g := k.grants[grant]; g != nil {
		g.expires = time.Now().Add(-time.Second)
	}
}

// An agent's wait reads what its connection heard under its lock, as the space writes it: run with -race.
func TestAnAgentsWaitReadsUnderItsLock(t *testing.T) {
	c := newAgentConn()
	c.served = time.Now() // just served: the next state waits for the interval
	done := make(chan map[string]any, 1)
	go func() { done <- c.wait(0, time.Hour, time.Now().Add(time.Hour)) }()
	for tick := 1; tick <= 200; tick++ {
		state, _ := json.Marshal(map[string]any{"method": "space.state", "params": map[string]any{"tick": tick, "ack": 0,
			"members": []any{}, "state": strconv.Itoa(tick)}})
		c.Text(state)
	}
	c.Close(0, "")
	if view := <-done; view["tick"] != int64(200) || view["closed"] == nil {
		t.Fatal(view)
	}
}
