package apps

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"

	"skalet.app/skalet/internal/front"
	"skalet.app/skalet/internal/manifest"
)

// another is an audience a part of a build might serve: here on loopback, as a test's, linking by a host of its own.
var another = front.Audience{Bind: "127.0.0.1", Hosts: func() []string { return []string{"127.0.0.1"} },
	Reach: func() string { return "10.1.2.3" }}

// Serving an audience and withdrawing it at once apply one after the other: whichever came last, the manager's served
// audiences and the apps' fronts agree, never a front open for an audience no longer served, or the other way round.
func TestServingAnAudienceAtOnceEndsAsTheLastAsked(t *testing.T) {
	m, _ := manager(t)
	if _, err := m.Install(context.Background(), "../../examples/static-hello", false); err != nil {
		t.Fatal(err)
	}
	a, err := m.Get("static-hello")
	if err != nil {
		t.Fatal(err)
	}
	audience := a.Manifest.Listeners["guests"].Audience
	open := func() bool {
		a.mu.Lock()
		defer a.mu.Unlock()
		_, ok := a.fronts["guests"]
		return ok
	}
	for round := range 5 {
		var wait sync.WaitGroup
		for i := range 16 {
			wait.Go(func() {
				if (i+round)%2 == 0 {
					_ = m.Serve(context.Background(), audience, another)
				} else {
					m.Withdraw(context.Background(), audience)
				}
			})
		}
		wait.Wait()
		_, served := m.audience(audience)
		if open() != served {
			t.Fatalf("round %d: the audience is served=%v, and its front open=%v", round, served, open())
		}
	}
	m.Withdraw(context.Background(), audience)
	if open() {
		t.Fatal("the front outlived its audience")
	}
}

// An app's link for another audience's listener is on the host its audience reaches this device by while served; its
// pages see only their own audience's listeners; and the owner's fronts can't be served or withdrawn by a part.
func TestAnotherAudiencesLinksAndPagesAreItsOwn(t *testing.T) {
	m, _ := manager(t)
	if _, err := m.Install(context.Background(), "../../examples/static-hello", false); err != nil {
		t.Fatal(err)
	}
	a, err := m.Get("static-hello")
	if err != nil {
		t.Fatal(err)
	}
	audience := a.Manifest.Listeners["guests"].Audience
	if url := a.ListenerURL("guests", ""); !strings.HasPrefix(url, "http://127.0.0.1:") {
		t.Fatalf("not served: %s", url)
	}
	if err := m.Serve(context.Background(), audience, another); err != nil {
		t.Fatal(err)
	}
	if url := a.ListenerURL("guests", ""); !strings.HasPrefix(url, "http://10.1.2.3:") {
		t.Fatalf("served: %s", url)
	}
	if url := a.ListenerURL("guests", "192.168.0.9"); !strings.HasPrefix(url, "http://192.168.0.9:") {
		t.Fatalf("by the host its request named: %s", url)
	}
	text, err := json.Marshal(a.Info(audience, "192.168.0.9:4110"))
	if err != nil || strings.Contains(string(text), `"main"`) || !strings.Contains(string(text), "192.168.0.9") {
		t.Fatalf("another audience's page sees: %s %v", text, err)
	}
	if text, _ := json.Marshal(a.Info(manifest.Owner, "127.0.0.1:4110")); !strings.Contains(string(text), `"main"`) ||
		!strings.Contains(string(text), `"guests"`) {
		t.Fatalf("the owner's page sees: %s", text)
	}
	if err := m.Serve(context.Background(), manifest.Owner, another); err == nil {
		t.Fatal("the owner's fronts were served as another audience's")
	}
	m.Withdraw(context.Background(), audience)
}
