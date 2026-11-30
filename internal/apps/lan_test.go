package apps

import (
	"context"
	"sync"
	"testing"
)

// Switches of the LAN at once apply one after the other: whichever came last, the manager's LAN state and its lan
// fronts agree, never a lan front open with the LAN off, or the other way round.
func TestLANSwitchesAtOnceEndAsTheLastAppliedSays(t *testing.T) {
	m, _ := manager(t)
	if _, err := m.Install(context.Background(), "../../examples/static-hello", false); err != nil {
		t.Fatal(err)
	}
	a, err := m.Get("static-hello")
	if err != nil {
		t.Fatal(err)
	}
	guests := func() bool {
		a.mu.Lock()
		defer a.mu.Unlock()
		_, open := a.fronts["guests"]
		return open
	}
	for round := range 5 {
		var wait sync.WaitGroup
		for i := range 16 {
			wait.Go(func() { _ = m.SetLAN(context.Background(), (i+round)%2 == 0) })
		}
		wait.Wait()
		m.mu.Lock()
		on := m.lan
		m.mu.Unlock()
		if guests() != on {
			t.Fatalf("round %d: the LAN is on=%v, and the lan front open=%v", round, on, guests())
		}
	}
	if err := m.SetLAN(context.Background(), false); err != nil || guests() {
		t.Fatal("the lan front outlived the LAN:", err)
	}
}
