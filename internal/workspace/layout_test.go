package workspace

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

const a = "http://127.0.0.1:4100"
const b = "http://127.0.0.1:4101"

var allowed = map[string]bool{a: true, b: true}

func edit(t *testing.T, s State, action Action) State {
	t.Helper()
	raw, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	next, err := Apply(raw, action, allowed)
	if err != nil {
		t.Fatal(action, err)
	}
	if !next.Layout.valid() {
		t.Fatalf("invalid layout after %+v", action)
	}
	return next
}
func TestOpenSplitSwapPinCloseAndResize(t *testing.T) {
	s := edit(t, State{}, Action{Scope: "page", Do: "open", URL: a + "/work?q=1"})
	s = edit(t, s, Action{Scope: "page", Do: "open", URL: b})
	s = edit(t, s, Action{Scope: "tile", Do: "split", Origin: a, Side: "left"})
	tiles := s.Layout.active().Tiles
	if s.Layout.Current != "w2" || *tiles.Root.First.Origin != a || *tiles.Root.Second.Origin != b {
		t.Fatal(tiles)
	}
	first, second, split := tiles.Root.First.ID, tiles.Root.Second.ID, tiles.Root.ID
	s = edit(t, s, Action{Scope: "tile", Do: "place", URL: b, Pane: first})
	if *s.Layout.active().Tiles.Root.Second.Origin != a {
		t.Fatal("page swap lost other page")
	}
	s = edit(t, s, Action{Scope: "tile", Do: "keep", URL: b, Pane: first})
	s = edit(t, s, Action{Scope: "tile", Do: "focus", Pane: first})
	s = edit(t, s, Action{Scope: "tile", Do: "resize", Split: split, Ratio: .85})
	if s.Layout.active().Tiles.Root.Ratio != .85 {
		t.Fatal("resize")
	}
	s = edit(t, s, Action{Scope: "tile", Do: "even", Split: split})
	if s.Layout.active().Tiles.Root.Ratio != .5 {
		t.Fatal("even")
	}
	s = edit(t, s, Action{Scope: "page", Do: "close", Origin: b})
	if p := s.Layout.active().Tiles.Root.First; p.Origin != nil || p.Place.Origin != b {
		t.Fatal("pin lost", p)
	}
	s = edit(t, s, Action{Scope: "setup", Do: "show", Setup: "w1"})
	s = edit(t, s, Action{Scope: "page", Do: "open", URL: b})
	if s.Layout.Current != "w2" || *s.Layout.active().Tiles.Focus != first {
		t.Fatal("open should return to the pin")
	}
	s = edit(t, s, Action{Scope: "tile", Do: "unkeep", Pane: second})
	s = edit(t, s, Action{Scope: "tile", Do: "close", Pane: first})
	if s.Layout.active().Tiles.Root.First.ID != second {
		t.Fatal("surviving pane did not get the space")
	}
	s = edit(t, s, Action{Scope: "page", Do: "home"})
	if s.Visible {
		t.Fatal("home")
	}
}
func TestEditSetups(t *testing.T) {
	s := edit(t, State{}, Action{Scope: "setup", Do: "add", Kind: "multi"})
	if s.Layout.active().Name != "Multi 2" {
		t.Fatal(s.Layout)
	}
	s = edit(t, s, Action{Scope: "setup", Do: "rename", Setup: "w3", Name: " My\n  setup "})
	s = edit(t, s, Action{Scope: "setup", Do: "move", Setup: "w3", To: 0})
	s = edit(t, s, Action{Scope: "setup", Do: "bar", At: "bottom"})
	s = edit(t, s, Action{Scope: "setup", Do: "start", Start: "w3"})
	s = edit(t, s, Action{Scope: "setup", Do: "step", By: 1})
	if s.Layout.Current != "w1" || s.Layout.List[0].Name != "My setup" || s.Layout.Bar != "bottom" {
		t.Fatal(s.Layout)
	}
	s = edit(t, s, Action{Scope: "workspace", Do: "boot"})
	if s.Layout.Current != "w3" {
		t.Fatal("startup")
	}
	s = edit(t, s, Action{Scope: "setup", Do: "remove", Setup: "w3"})
	if s.Layout.Start != "last" || s.Layout.Current != "w1" {
		t.Fatal(s.Layout)
	}
	for range 12 {
		s = edit(t, s, Action{Scope: "setup", Do: "add", Kind: "single"})
	}
	if len(s.Layout.List) != 9 {
		t.Fatal("setup bound")
	}
	for range 12 {
		s = edit(t, s, Action{Scope: "setup", Do: "remove", Setup: s.Layout.Current})
	}
	if len(s.Layout.List) != 1 {
		t.Fatal("last setup removed")
	}
}
func TestLayoutRestoreAndLimits(t *testing.T) {
	s := edit(t, State{}, Action{Scope: "setup", Do: "show", Setup: "w2"})
	for range 30 {
		ps := s.Layout.active().Tiles.panes()
		for _, p := range ps {
			s = edit(t, s, Action{Scope: "tile", Do: "split", Side: "down", Pane: p.ID})
		}
		if len(s.Layout.active().Tiles.panes()) == 16 {
			break
		}
	}
	s = edit(t, s, Action{Scope: "tile", Do: "split", Side: "right"})
	if len(s.Layout.active().Tiles.panes()) != 16 {
		t.Fatal("pane limit")
	}
	for _, url := range []string{"https://example.com", a + "@example.com", "http://name@127.0.0.1:4100", a + "\\@outside/"} {
		if _, err := Apply(nil, Action{Scope: "page", Do: "open", URL: url}, allowed); err == nil {
			t.Fatal("accepted unknown listener", url)
		}
	}
	s = edit(t, s, Action{Scope: "page", Do: "open", URL: a})
	s = edit(t, s, Action{Scope: "page", Do: "open", URL: b})
	raw, _ := json.Marshal(s)
	got, err := Apply(raw, Action{Scope: "workspace", Do: "sync"}, map[string]bool{b: true})
	if err != nil || !slices.Equal(got.Pages, []string{b}) || got.Layout.active().Tiles.showing(a) != nil {
		t.Fatal("removed app retained")
	}
	s.Layout.List[0].Tiles = Tiles{Root: &Node{Kind: "split", ID: "s1"}}
	raw, _ = json.Marshal(s)
	got, err = Apply(raw, Action{Scope: "workspace", Do: "boot"}, allowed)
	if err != nil || got.Layout.Current != "w1" || len(got.Pages) != 2 {
		t.Fatal("legacy recovery")
	}
}

// A layout saved while a pane was kept for one of Skalet's views loads, that pane vacant, and no pane is kept for a
// view any more.
func TestALayoutSavedWithAViewInAPaneLoadsWithoutIt(t *testing.T) {
	raw := []byte(`{"layout":{"list":[{"id":"w1","name":"Single","kind":"single","tiles":{"root":null,"focus":null}},` +
		`{"id":"w2","name":"Multi","kind":"multi","tiles":{"root":{"kind":"pane","id":"p1","origin":null,` +
		`"place":{"kind":"view","connector":"skalet","view":"orders"}},"focus":null}}],"current":"w2","start":"last",` +
		`"bar":"top"},"pages":[],"visible":true}`)
	got, err := Apply(raw, Action{Scope: "workspace", Do: "boot"}, allowed)
	if err != nil || got.Layout.Current != "w2" {
		t.Fatal("the saved layout wasn't kept", err)
	}
	if pane := got.Layout.active().Tiles.target("p1"); pane == nil || pane.Place != nil {
		t.Fatalf("the view's pane: %+v", pane)
	}
	if _, err := Apply(raw, Action{Scope: "tile", Do: "keep-view", Pane: "p1"}, allowed); err == nil {
		t.Error("a pane kept for a view")
	}
}
func FuzzWorkspace(f *testing.F) {
	f.Add([]byte(`{"layout":{},"pages":["http://127.0.0.1:4100"]}`), []byte{0, 1, 2, 3, 4, 5})
	f.Fuzz(func(t *testing.T, raw, ops []byte) {
		if len(raw) > 128<<10 || len(ops) > 100 {
			t.Skip()
		}
		s, err := Apply(raw, Action{Scope: "workspace", Do: "boot"}, allowed)
		if err != nil {
			t.Fatal(err)
		}
		actions := []Action{{Scope: "page", Do: "open", URL: a}, {Scope: "tile", Do: "split", Side: "down"}, {Scope: "tile", Do: "close"}, {Scope: "tile", Do: "keep", URL: b, Side: "left"}, {Scope: "setup", Do: "add", Kind: "multi"}, {Scope: "page", Do: "close", Origin: b}}
		for _, op := range ops {
			s = edit(t, s, actions[int(op)%len(actions)])
		}
		if !s.Layout.valid() {
			t.Fatal("unreadable saved layout")
		}
		for _, page := range s.Pages {
			if !strings.HasPrefix(page, "http://127.0.0.1:") || origin(page, allowed) == "" {
				t.Fatal("foreign page")
			}
		}
	})
}
