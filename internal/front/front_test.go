package front

import (
	"context"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

// pages is a target whose files are a folder of the test's own.
type pages struct{ root string }

func (p *pages) Static() string          { return p.root }
func (p *pages) Info(string, string) any { return map[string]string{"id": "test"} }

// Format: the test app has one payload format, note (front_published_test.go).
func (p *pages) Format(name string) ([]byte, error) {
	if name == "note" {
		return []byte(noteFormat), nil
	}
	return nil, fs.ErrNotExist
}

// folder writes the app's files, name to text, into a folder of the test's own.
func folder(t *testing.T, files map[string]string) *pages {
	t.Helper()
	root := t.TempDir()
	for name, text := range files {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return &pages{root}
}

func open(t *testing.T) *Front {
	t.Helper()
	f, err := Open(context.Background(), "test", "main", "owner", Owner, 0,
		folder(t, map[string]string{"index.html": "the app", "notes/a.txt": "a note"}),
		Options{Name: func() string { return "skalet-test" }})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.Close(context.Background()) })
	return f
}

func get(t *testing.T, f *Front, path string, header map[string]string) (int, string) {
	t.Helper()
	return do(t, f, http.MethodGet, path, header)
}

func do(t *testing.T, f *Front, method, path string, header map[string]string) (int, string) {
	t.Helper()
	request, err := http.NewRequestWithContext(context.Background(), method, "http://127.0.0.1:"+strconv.Itoa(f.Port)+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	for name, value := range header {
		request.Header.Set(name, value)
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = response.Body.Close() }()
	body, _ := io.ReadAll(response.Body)
	return response.StatusCode, string(body)
}

// A front serves its app's files, and only to read: a folder without an index.html isn't listed, and nothing outside
// the app's folder is reached.
func TestAFrontServesItsAppsFiles(t *testing.T) {
	f := open(t)
	if code, body := get(t, f, "/", nil); code != http.StatusOK || body != "the app" {
		t.Fatalf("%d %q", code, body)
	}
	if code, body := get(t, f, "/notes/a.txt", nil); code != http.StatusOK || body != "a note" {
		t.Fatalf("%d %q", code, body)
	}
	for _, path := range []string{"/notes/", "/missing.html", "/../front_test.go", "/%2e%2e/front_test.go"} {
		if code, body := get(t, f, path, nil); code != http.StatusNotFound && code != http.StatusBadRequest {
			t.Errorf("%s: %d %q", path, code, body)
		}
	}
	for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodDelete} {
		if code, _ := do(t, f, method, "/", nil); code != http.StatusMethodNotAllowed {
			t.Errorf("%s: %d", method, code)
		}
	}
	if code, _ := do(t, f, http.MethodPost, "/", map[string]string{"Origin": "http://127.0.0.1:1"}); code != http.StatusForbidden {
		t.Errorf("a write from another origin: %d", code)
	}
}

func TestAnUpgradeFromAnotherOriginIsRefused(t *testing.T) {
	f := open(t)
	status, _ := get(t, f, "/", map[string]string{"Connection": "Upgrade", "Upgrade": "websocket", "Origin": "http://127.0.0.1:1"})
	if status != 403 {
		t.Fatal(status)
	}
}

// An app's files are checked on every load: the browser keeps its copy while a file is the one it has, and a file an
// install wrote again, later, is served anew, so a reinstalled app's pages, scripts and styles show at once.
func TestAnAppsFilesAreCheckedOnEveryLoad(t *testing.T) {
	app := folder(t, map[string]string{"index.html": "the app", "app.js": "the script"})
	f, err := Open(context.Background(), "test", "main", "owner", Owner, 0, app, Options{Name: func() string { return "skalet-test" }})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.Close(context.Background()) })
	load := func(path, since string) (int, http.Header, string) {
		request, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://127.0.0.1:"+strconv.Itoa(f.Port)+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		if since != "" {
			request.Header.Set("If-Modified-Since", since)
		}
		response, err := http.DefaultClient.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = response.Body.Close() }()
		body, _ := io.ReadAll(response.Body)
		return response.StatusCode, response.Header, string(body)
	}
	for _, path := range []string{"/", "/app.js"} {
		_, first, _ := load(path, "")
		if kept, _, _ := load(path, first.Get("Last-Modified")); first.Get("Cache-Control") != "no-cache" || kept != http.StatusNotModified {
			t.Errorf("%s: %q, then %d", path, first.Get("Cache-Control"), kept)
		}
		name := filepath.Join(app.root, "index.html")
		if path == "/app.js" {
			name = filepath.Join(app.root, "app.js")
		}
		if err := os.WriteFile(name, []byte("reinstalled"), 0o600); err != nil {
			t.Fatal(err)
		}
		later := time.Now().Add(2 * time.Second)
		if err := os.Chtimes(name, later, later); err != nil {
			t.Fatal(err)
		}
		if again, _, body := load(path, first.Get("Last-Modified")); again != http.StatusOK || body != "reinstalled" {
			t.Errorf("%s after a reinstall: %d %q", path, again, body)
		}
	}
}
