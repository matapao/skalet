package manifest

import (
	"os"
	"regexp"
	"slices"
	"testing"
	"testing/fstest"
)

var idPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)

// FuzzParse holds Parse to app.v0 for whatever skalet.json a package carries: it never panics, and a manifest it takes
// has an id of its own, a folder of pages, one to eight listeners for an audience each, and opens an owner listener or
// none. Checking it against a package never panics either.
func FuzzParse(f *testing.F) {
	for _, file := range []string{"testdata/full.json", "testdata/shared-notes.json", "testdata/owner-only.json",
		"../../examples/static-hello/skalet.json", "../../examples/shared-notes/skalet.json",
		"../../examples/skills-hello/skalet.json"} {
		data, err := os.ReadFile(file) // #nosec G304 -- the package's own fixtures and the repository's examples
		if err != nil {
			f.Fatal(err)
		}
		f.Add(data)
	}
	f.Add([]byte(`{"manifest":"app.v0","id":"api","name":"x","version":"1.0.0","description":"x",` +
		`"requires":{"skalet":">=0.1.0"},"run":{"static":{"root":"web"}},"listeners":{"main":{"audience":"owner"}}}`))
	f.Fuzz(func(t *testing.T, data []byte) {
		m, err := Parse(data)
		if err != nil {
			return
		}
		if !idPattern.MatchString(m.ID) || slices.Contains(reserved, m.ID) {
			t.Fatalf("took the id %q", m.ID)
		}
		if m.Run.Static.Root == "" {
			t.Fatal("took an app with no folder of pages")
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
