//go:build first

package server

import (
	"strings"
	"testing"
)

// The first variant runs no part: no inference routes, no network setting or door in its settings and start-up line,
// and its sidebar knows no guests.
func TestTheFirstVariantRunsNoPart(t *testing.T) {
	if len(Parts()) != 0 || Variant != "first" {
		t.Fatal("the first variant carries parts:", len(Parts()), Variant)
	}
	r := start(t)
	if line := r.out.String(); strings.Contains(line, `"door"`) {
		t.Fatal("the start-up line has a door:", line)
	}
	if status, _ := send(t, "GET", r.url("/api/inference"), "", nil); status.StatusCode != 404 {
		t.Fatal("an inference route answered:", status.StatusCode)
	}
	if _, body := send(t, "GET", r.url("/api/settings"), "", nil); strings.Contains(body, "lan") || strings.Contains(body, "door") {
		t.Fatal("the settings have the network's:", body)
	}
	if status, _ := send(t, "POST", r.url("/api/settings"), `{"lan":true}`, nil); status.StatusCode != 400 {
		t.Fatal("the network's setting was taken:", status.StatusCode)
	}
	if a := r.server.answer(t.Context(), "let guests in"); strings.Contains(a.Reply, "Guests") {
		t.Fatal("the sidebar let guests in:", a.Reply)
	}
}
