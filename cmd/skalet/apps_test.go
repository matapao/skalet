package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"skalet.app/skalet/internal/install"
	"skalet.app/skalet/internal/launcher"
	"skalet.app/skalet/internal/owner"
	"skalet.app/skalet/internal/server"
)

// announcedService is Skalet's service as the person's skalet command finds it: a gated launcher with the routes
// given, announced where skalet system install has it announce itself, and the person's default data folder, in their
// home, with no Skalet of their own on it. token is the owner's token the command holds.
func announcedService(t *testing.T, routes ...func(*launcher.Launcher)) (home string, seen *[]string, token string) {
	t.Helper()
	l := asUser(t, "me")
	home = t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("SKALET_DATA", "")
	read, held := systemRead, ownerToken
	t.Cleanup(func() { systemRead, ownerToken = read, held })
	token, hash, err := owner.NewToken()
	if err != nil {
		t.Fatal(err)
	}
	ownerToken = func() string { return token }
	address, seen := gatedService(t, hash, routes...)
	record, _ := json.Marshal(server.Existing{Existing: true, Skalet: "test", Launcher: address, PID: 1})
	systemRead = func(path string) ([]byte, error) {
		if path != l.Launcher {
			return nil, os.ErrNotExist
		}
		return record, nil
	}
	return home, seen, token
}

// skalet install and update send Skalet's service the package's bytes, as the launcher's Add an app does: a folder
// packed, or a .tgz as it is, read as the person from wherever they keep it, with the owner's token once the service
// proves it holds its hash. What the service refuses, and what isn't a package, is said.
func TestInstallSendsThePackagesBytesAsAddAnAppDoes(t *testing.T) {
	var mu sync.Mutex
	var uploads []string // each upload's content type, query and the id it unpacked to
	home, seen, token := announcedService(t, func(l *launcher.Launcher) {
		l.Handle("POST /api/apps", func(w http.ResponseWriter, r *http.Request) {
			data, _ := io.ReadAll(r.Body)
			file := filepath.Join(t.TempDir(), "upload.tgz")
			if err := os.WriteFile(file, data, 0o600); err != nil {
				t.Error(err)
			}
			m, err := install.Unpack(file, filepath.Join(t.TempDir(), "staged"))
			if err != nil {
				w.WriteHeader(http.StatusUnprocessableEntity)
				_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
				return
			}
			mu.Lock()
			uploads = append(uploads, r.Header.Get("content-type")+" "+r.URL.RawQuery+" "+m.ID)
			mu.Unlock()
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]string{"id": m.ID, "name": m.Name, "version": m.Version})
		})
	})
	folder := filepath.Join(home, "static-hello")
	if err := os.CopyFS(folder, os.DirFS(filepath.Join("..", "..", "examples", "static-hello"))); err != nil {
		t.Fatal(err)
	}
	var out, errs bytes.Buffer
	if code := run([]string{"install", folder}, &out, &errs); code != 0 || out.String() != "Installed Static hello 0.1.0.\n" {
		t.Fatalf("exit %d: %q %q", code, out.String(), errs.String())
	}
	data, err := install.Pack(folder)
	if err != nil {
		t.Fatal(err)
	}
	tgz := filepath.Join(home, "static-hello.tgz")
	if err := os.WriteFile(tgz, data, 0o600); err != nil {
		t.Fatal(err)
	}
	if code := run([]string{"update", "--force", tgz}, &out, &errs); code != 0 {
		t.Fatalf("exit %d: %q", code, errs.String())
	}
	want := []string{"application/gzip  static-hello", "application/gzip force=true static-hello"}
	if strings.Join(uploads, ",") != strings.Join(want, ",") {
		t.Fatalf("the service got %q, not %q", uploads, want)
	}
	each := "/api/health ,/api/owner/proof ,/api/apps " + token
	if strings.Join(*seen, ",") != each+","+each {
		t.Fatalf("the service saw %q: the package goes with the owner's token, after the proof", *seen)
	}

	// The service's refusal is said as it says it; a folder that isn't a package goes nowhere.
	if err := os.WriteFile(filepath.Join(folder, "skalet.json"), []byte(`{"id": "static-hello"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	errs.Reset()
	if code := run([]string{"install", folder}, &out, &errs); code != 1 || !strings.HasPrefix(errs.String(), "skalet: skalet.json: ") {
		t.Fatalf("exit %d: %q", code, errs.String())
	}
	before := len(*seen)
	errs.Reset()
	if code := run([]string{"install", t.TempDir()}, &out, &errs); code != 1 ||
		!strings.Contains(errs.String(), "the package has no skalet.json at its top") {
		t.Fatalf("exit %d: %q", code, errs.String())
	}
	if strings.Join((*seen)[before:], ",") != "/api/health " || len(uploads) != 2 {
		t.Fatalf("a folder that isn't a package was sent: %q", (*seen)[before:])
	}
}
