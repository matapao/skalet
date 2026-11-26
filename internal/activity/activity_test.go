package activity

import (
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

func TestSessionsKeepTheirThreadsBoundedAndSurviveARestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state", "activity.json")
	store := Open(path)
	clock := time.Date(2026, 11, 26, 12, 0, 0, 0, time.UTC)
	store.now = func() time.Time { clock = clock.Add(time.Second); return clock }
	store.Note("skalet", "Skalet", "skalet", "Skalet started.")
	for i := range maxEntries + 5 {
		store.Note("app:notes", "Notes", "started", "Started "+strconv.Itoa(i))
	}
	sessions := store.Sessions()
	if len(sessions) != 2 || sessions[0].ID != "app:notes" || len(sessions[0].Entries) != maxEntries {
		t.Fatalf("%d sessions, first %s with %d entries", len(sessions), sessions[0].ID, len(sessions[0].Entries))
	}
	if sessions[0].Entries[maxEntries-1].Text != "Started "+strconv.Itoa(maxEntries+4) {
		t.Fatal(sessions[0].Entries[maxEntries-1])
	}
	again := Open(path)
	if got := again.Sessions(); len(got) != 2 || got[1].Title != "Skalet" {
		t.Fatalf("%+v", got)
	}
	for i := range maxSessions + 3 {
		again.Note("app:"+strconv.Itoa(i), "App", "installed", "Installed.")
	}
	kept := again.Sessions()
	if len(kept) != maxSessions {
		t.Fatal(len(kept), "sessions kept")
	}
	// The sessions longest unchanged went first.
	ids := map[string]bool{}
	for _, session := range kept {
		ids[session.ID] = true
	}
	if ids["skalet"] || ids["app:notes"] || !ids["app:"+strconv.Itoa(maxSessions+2)] {
		t.Fatal("kept", ids)
	}
}
