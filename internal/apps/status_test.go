package apps

import (
	"context"
	"testing"
)

// What each app says of itself is its own, shows in its view, adds up as the work in progress the desktop shell asks
// about before it quits, and goes when the app's process ends.
func TestAnAppsStatusIsItsOwnAndEndsWithIt(t *testing.T) {
	m, _ := manager(t)
	a, err := m.Install(context.Background(), scriptApp(t, "talker", "sleep 60\n"), false)
	if err != nil {
		t.Fatal(err)
	}
	m.SetStatus("talker", Status{Busy: 2, Needs: 1})
	m.SetStatus("other", Status{Busy: 3})
	if got := m.StatusOf("talker"); got != (Status{Busy: 2, Needs: 1}) {
		t.Fatal(got)
	}
	if m.Busy() != 5 {
		t.Fatal("the work in progress adds up to", m.Busy())
	}
	if view := m.view(a); view.Busy != 2 || view.Needs != 1 {
		t.Fatal("the view says", view.Busy, view.Needs)
	}
	m.SetStatus("other", Status{})
	if m.Busy() != 2 || len(m.status) != 1 {
		t.Fatal("an app that says it is idle is still kept:", m.status)
	}

	// An earlier process of the app ending takes nothing back; the running one's does.
	running, earlier := &process{}, &process{}
	a.mu.Lock()
	a.proc, a.state = running, Stopping
	a.mu.Unlock()
	a.exited(context.Background(), earlier)
	if m.StatusOf("talker") == (Status{}) {
		t.Fatal("an earlier process's end took the running one's status")
	}
	a.exited(context.Background(), running)
	if got := m.StatusOf("talker"); got != (Status{}) {
		t.Fatal("the app's status outlived its process:", got)
	}
	if view := m.view(a); view.Busy != 0 || view.Needs != 0 {
		t.Fatal("the view still says", view.Busy, view.Needs)
	}
}
