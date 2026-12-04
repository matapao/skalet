package apps

import (
	"maps"
	"slices"
	"testing"

	"skalet.app/skalet/internal/manifest"
)

// An owner listener may be framed by the app's other owner listeners that have a port, never by a guests' one.
func TestOwnerSiblingsAreTheAppsOtherOwnerListeners(t *testing.T) {
	a := &App{Manifest: &manifest.Manifest{ID: "desk", Listeners: map[string]manifest.Listener{
		"main": {Audience: "owner"}, "frames": {Audience: "owner"}, "previews": {Audience: "owner"}, "guests": {Audience: "lan"},
	}}, Ports: map[string]int{"main": 4110, "frames": 4111, "guests": 4112}}
	if got := a.ownerSiblings("main"); !slices.Equal(got, []string{"http://127.0.0.1:4111"}) {
		t.Fatalf("main's siblings: %v", got)
	}
	if got := a.ownerSiblings("frames"); !slices.Equal(got, []string{"http://127.0.0.1:4110"}) {
		t.Fatalf("frames' siblings: %v", got)
	}
	if got := a.OwnerOrigins(); !maps.Equal(got, map[string]string{"main": "http://127.0.0.1:4110", "frames": "http://127.0.0.1:4111"}) {
		t.Fatalf("owner origins: %v", got)
	}
	a.Manifest.Listeners = map[string]manifest.Listener{"main": {Audience: "owner"}}
	if got := a.ownerSiblings("main"); len(got) != 0 {
		t.Fatalf("a lone listener has siblings: %v", got)
	}
}
