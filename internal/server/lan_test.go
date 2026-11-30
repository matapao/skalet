package server

import (
	"context"
	"sync"
	"testing"
)

// Switches of the LAN at once apply one after the other, the door and what follows it together: whichever came last,
// the door is open exactly when the followers last heard the LAN is on.
func TestLANSwitchesAtOnceLeaveTheDoorAndItsFollowersAgreeing(t *testing.T) {
	r := start(t)
	var mu sync.Mutex
	followed := false
	r.server.OnLAN(func(_ context.Context, on bool) error {
		mu.Lock()
		defer mu.Unlock()
		followed = on
		return nil
	})
	for round := range 5 {
		var wait sync.WaitGroup
		for i := range 16 {
			wait.Go(func() { _ = r.server.SetLAN(context.Background(), (i+round)%2 == 0) })
		}
		wait.Wait()
		r.server.mu.Lock()
		open := r.server.door != nil
		r.server.mu.Unlock()
		mu.Lock()
		last := followed
		mu.Unlock()
		if open != last {
			t.Fatalf("round %d: the door is open=%v, and its followers heard on=%v", round, open, last)
		}
	}
	if err := r.server.SetLAN(context.Background(), false); err != nil {
		t.Fatal(err)
	}
}
