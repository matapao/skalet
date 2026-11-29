package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// syncBuffer is what develop writes, read while it writes.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// TestDevInstallsTheFolderAgainAfterEachChange runs skalet dev against a stand-in launcher: the folder is installed
// and started, installed again after a change, and an install that fails is said and waited past.
func TestDevInstallsTheFolderAgainAfterEachChange(t *testing.T) {
	folder := t.TempDir()
	write := func(name, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(folder, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("skalet.json", `{"id": "notes"}`)
	installs := make(chan map[string]any, 8)
	var mu sync.Mutex
	calls := 0
	launcher := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/apps":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			mu.Lock()
			calls++
			n := calls
			mu.Unlock()
			if n == 2 {
				w.WriteHeader(http.StatusUnprocessableEntity)
				_, _ = w.Write([]byte(`{"error": "skalet.json: name · required"}`))
			} else {
				_, _ = w.Write([]byte(`{"id": "notes", "name": "Notes", "version": "0.1.0", "static": false}`))
			}
			installs <- body
		case r.Method == http.MethodPost && r.URL.Path == "/api/apps/notes/start":
			_, _ = w.Write([]byte(`{}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer launcher.Close()
	ctx, cancel := context.WithCancel(context.Background())
	out := &syncBuffer{}
	done := make(chan error, 1)
	go func() { done <- develop(ctx, launcher.URL, folder, 10*time.Millisecond, 10*time.Millisecond, out) }()
	next := func(what string) map[string]any {
		t.Helper()
		select {
		case body := <-installs:
			return body
		case <-time.After(10 * time.Second):
			t.Fatal("no install:", what)
			return nil
		}
	}
	if body := next("the first"); body["source"] != folder || body["force"] != true {
		t.Fatalf("installed %v", body)
	}
	write("page.html", "one")
	next("after a change, which fails")
	write("page.html", "two, longer")
	next("after the next change")
	for end := time.Now().Add(10 * time.Second); !strings.Contains(out.String(), "again.\n"); {
		if time.Now().After(end) {
			t.Fatal("it didn't say it installed the app again:", out.String())
		}
		time.Sleep(5 * time.Millisecond)
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	said := out.String()
	for _, want := range []string{"Notes 0.1.0 runs from " + folder, "Not installed again: skalet.json: name · required",
		"Installed Notes 0.1.0 again."} {
		if !strings.Contains(said, want) {
			t.Errorf("it didn't say %q: %s", want, said)
		}
	}
}

// TestDevSeesChangesButNotInWhatItSkips: a file changed is a change; one in node_modules or .git is not.
func TestDevSeesChangesButNotInWhatItSkips(t *testing.T) {
	folder := t.TempDir()
	for _, dir := range []string{"node_modules/x", ".git", "src"} {
		if err := os.MkdirAll(filepath.Join(folder, dir), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	before := fingerprint(folder)
	for _, file := range []string{"node_modules/x/index.js", ".git/HEAD"} {
		if err := os.WriteFile(filepath.Join(folder, file), []byte("skipped"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if fingerprint(folder) != before {
		t.Fatal("a change in node_modules or .git counted")
	}
	if err := os.WriteFile(filepath.Join(folder, "src", "app.js"), []byte("app"), 0o600); err != nil {
		t.Fatal(err)
	}
	if fingerprint(folder) == before {
		t.Fatal("a change in the app's own files didn't count")
	}
	if fingerprint(filepath.Join(folder, "gone")) == fingerprint(filepath.Join(folder, "src")) {
		t.Fatal("a folder that is gone looks like one that is there")
	}
}

// TestAddressSaysWhenNoSkaletRuns: with no Skalet on the data folder, skalet address says so and prints nothing.
func TestAddressSaysWhenNoSkaletRuns(t *testing.T) {
	var out, errs bytes.Buffer
	if code := run([]string{"address", "--data", t.TempDir()}, &out, &errs); code != 1 || out.Len() != 0 {
		t.Fatalf("exit %d, printed %q", code, out.String())
	}
	if !strings.Contains(errs.String(), "no Skalet runs on this data folder") {
		t.Fatal(errs.String())
	}
	if code := run([]string{"address", "extra"}, &out, &errs); code != 1 {
		t.Fatal("an argument it doesn't take was taken")
	}
}
