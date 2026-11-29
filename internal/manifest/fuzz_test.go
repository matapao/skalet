package manifest

import (
	"errors"
	"os"
	"regexp"
	"slices"
	"testing"
	"testing/fstest"
)

var idPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)

// FuzzParse holds Parse to app.v0 for whatever skalet.json a package carries: it never panics, and a manifest it takes
// has an id of its own, exactly one way to run, one to eight listeners for an audience each, and opens an owner
// listener or none. Choosing how it runs, and checking it against a package, never panic either.
func FuzzParse(f *testing.F) {
	for _, file := range []string{"testdata/full.json", "testdata/shared-notes.json", "testdata/owner-only.json",
		"../../examples/static-hello/skalet.json", "../../examples/service-hello/skalet.json"} {
		data, err := os.ReadFile(file) // #nosec G304 -- the package's own fixtures and the repository's examples
		if err != nil {
			f.Fatal(err)
		}
		f.Add(data)
	}
	f.Add([]byte(`{"manifest":"app.v0","id":"api","name":"x","version":"1.0.0","description":"x",` +
		`"requires":{"skalet":">=0.1.0"},"run":{"static":{"root":"web"}},"listeners":{"main":{"audience":"owner"}}}`))
	devices := []Device{{}, {Platform: "linux-arm64", MemoryMB: 512}, {Platform: "darwin-arm64", MemoryMB: 16384,
		Node: "26.13.1"}, {Platform: "win32-x64", Node: "24.11.0"}}
	f.Fuzz(func(t *testing.T, data []byte) {
		m, err := Parse(data)
		if err != nil {
			return
		}
		if !idPattern.MatchString(m.ID) || slices.Contains(reserved, m.ID) {
			t.Fatalf("took the id %q", m.ID)
		}
		if (m.Run.Static == nil) == (len(m.Run.Service) == 0) || len(m.Run.Service) > 4 {
			t.Fatalf("took %d ways to run beside static %v", len(m.Run.Service), m.Run.Static != nil)
		}
		if len(m.Listeners) < 1 || len(m.Listeners) > 8 {
			t.Fatalf("took %d listeners", len(m.Listeners))
		}
		for name, listener := range m.Listeners {
			if listener.Audience != Owner && listener.Audience != LAN {
				t.Fatalf("listener %s is for %q", name, listener.Audience)
			}
		}
		if open := m.OpenListener(); open != "" && m.Listeners[open].Audience != Owner {
			t.Fatalf("opens %q, which is not an owner listener", open)
		}
		if names := m.ListenerNames(); !slices.IsSorted(names) || len(names) != len(m.Listeners) {
			t.Fatalf("listener names %v", names)
		}
		for _, d := range devices {
			if _, err := m.Choose(d); m.Run.Static != nil && !errors.Is(err, ErrStatic) {
				t.Fatalf("a static app chose a way to run: %v", err)
			}
		}
		_ = m.Check(fstest.MapFS{})
	})
}

// FuzzCompare holds versions to an order: a version equals itself, and a before b is b after a.
func FuzzCompare(f *testing.F) {
	for _, pair := range [][2]string{{"1.2.3", "1.2.3-beta.1"}, {"0.1.0", "v0.1.0"}, {"1.10.0", "1.9.9"},
		{"x", "1.0.0"}, {"1.0.0-a", "1.0.0-b"}, {"+1.2.3", "01.2.3"}} {
		f.Add(pair[0], pair[1])
	}
	f.Fuzz(func(t *testing.T, a, b string) {
		if Compare(a, a) != 0 {
			t.Fatalf("%q is not equal to itself", a)
		}
		ab, ba := Compare(a, b), Compare(b, a)
		if ab != -ba || ab < -1 || ab > 1 {
			t.Fatalf("Compare(%q, %q) = %d, Compare(%q, %q) = %d", a, b, ab, b, a, ba)
		}
		if AtLeast(a, ">="+b) != (ab >= 0) {
			t.Fatalf("AtLeast(%q, >=%q) disagrees with Compare", a, b)
		}
	})
}
