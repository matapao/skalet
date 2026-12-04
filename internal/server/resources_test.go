package server

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"skalet.app/skalet/internal/apps"
	"skalet.app/skalet/internal/launcher"
	"skalet.app/skalet/internal/owner"
	"skalet.app/skalet/internal/paths"
	"skalet.app/skalet/internal/resource"
)

type resourceFixture struct {
	s       *Server
	app     *apps.App
	client  *owner.Client
	address string
}

func setupResource(t *testing.T) resourceFixture {
	t.Helper()
	token, hash, err := owner.NewToken()
	if err != nil {
		t.Fatal(err)
	}
	gate, err := owner.NewGate(hash)
	if err != nil {
		t.Fatal(err)
	}
	m, err := apps.Open(t.Context(), apps.Options{Data: paths.Data(t.TempDir()), Version: "0.1.0", Offline: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { m.Close(context.Background()) })
	app, err := m.Install(t.Context(), examples(t, "static-hello"), false)
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{Apps: m, o: Options{Owner: gate}}
	h := httptest.NewUnstartedServer(nil)
	u, _ := url.Parse("http://" + h.Listener.Addr().String())
	port, _ := strconv.Atoi(u.Port())
	s.launcherPort = port
	s.Launcher = launcher.New(launcher.Options{Port: func() int { return port }, Owner: gate})
	s.resourceRoutes(t.Context())
	h.Config.Handler = s.Launcher
	h.Start()
	t.Cleanup(h.Close)
	return resourceFixture{s, app, owner.NewClient(token), h.URL}
}

// call sends a request for one of a's grants as its page does (web/browser/resources.ts), through its owner front's
// browser API, which proved the owner and names the app: the resource's own answer, or an error when Skalet refused.
func (f resourceFixture) call(t *testing.T, a *apps.App, query url.Values, header http.Header, body io.Reader) (*http.Response, error) {
	t.Helper()
	if body == nil {
		body = http.NoBody
	}
	r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/.skalet/host/resources?"+query.Encode(), body)
	maps.Copy(r.Header, header)
	w := httptest.NewRecorder()
	f.s.appResourceFor(w, r, a)
	response := w.Result()
	if response.Header.Get("X-Skalet-Resource-Response") != "1" {
		_ = response.Body.Close()
		return nil, fmt.Errorf("refused: %d", response.StatusCode)
	}
	return response, nil
}

// fetch asks for a granted address with upstream, the request the page made and signed, and the cookies a browser
// sends its front.
func (f resourceFixture) fetch(t *testing.T, name string, upstream *http.Request) (*http.Response, error) {
	t.Helper()
	header := http.Header{"X-Skalet-Upstream-Url": {upstream.URL.String()}, "X-Skalet-Upstream-Method": {upstream.Method}}
	for from, to := range map[string]string{"Authorization": "X-Skalet-Upstream-Signature", "Content-Type": "Content-Type", "Cookie": "Cookie"} {
		if value := upstream.Header.Get(from); value != "" {
			header.Set(to, value)
		}
	}
	return f.call(t, f.app, url.Values{"name": {name}, "op": {"fetch"}}, header, upstream.Body)
}

func (f resourceFixture) folder(t *testing.T, a *apps.App, op, path string, body io.Reader) (*http.Response, error) {
	t.Helper()
	return f.call(t, a, url.Values{"name": {"docs"}, "op": {op}, "path": {path}}, nil, body)
}

func (f resourceFixture) change(t *testing.T, name string, spec any, want int) {
	t.Helper()
	method := "PUT"
	if spec == nil {
		method = "DELETE"
	}
	b, _ := json.Marshal(spec)
	r := newResourceRequest(t, method, f.address+"/api/resource-grants/"+f.app.ID()+"/"+name, bytes.NewReader(b))
	r.Header.Set("Content-Type", "application/json")
	res, err := f.client.DoVerified(r)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != want {
		body, _ := io.ReadAll(res.Body)
		t.Fatal(res.StatusCode, string(body))
	}
}

func TestResourceSignedHTTPS(t *testing.T) {
	f := setupResource(t)
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	const route = "/api/pass?key=a%2Fb"
	const date = "Thu, 03 Dec 2026 12:00:00 GMT"
	body := []byte("{ \"sample\":true }\n")
	message := func(method, path string, b []byte) []byte {
		return fmt.Appendf(nil, "%s\n%s\n123\n%x", method, path, sha256.Sum256(b))
	}
	var hits atomic.Int32
	up := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		b, _ := io.ReadAll(r.Body)
		sig, _ := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(r.Header.Get("Authorization"), "Signature test.123."))
		if r.URL.RequestURI() != route || !bytes.Equal(b, body) || !ed25519.Verify(pub, message(r.Method, r.URL.RequestURI(), b), sig) || r.Header.Get("Cookie") != "" || r.Header.Get("X-Skalet-App") != "" || r.Header.Get("Content-Type") != "application/json" {
			t.Error("signed envelope or headers changed")
		}
		w.Header().Set("Date", date)
		w.Header().Set("Retry-After", "10")
		w.Header().Set("Set-Cookie", "private=1")
		w.WriteHeader(429)
		_, _ = w.Write([]byte{0, 255, 10})
	}))
	defer up.Close()
	dest := up.URL + route
	f.change(t, "sign", resourceSpec{Method: "POST", URL: dest}, 200)
	// Trust only this disposable TLS endpoint in the test. The production client refuses loopback.
	f.useTestEndpoint(t, "sign", up)
	fetch := func(target string) (*http.Response, error) {
		r := newResourceRequest(t, "POST", target, bytes.NewReader(body))
		r.Header.Set("Authorization", "Signature test.123."+base64.RawURLEncoding.EncodeToString(ed25519.Sign(key, message("POST", route, body))))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Cookie", "private=1")
		return f.fetch(t, "sign", r)
	}
	if response, err := fetch(dest + "&other=true"); err == nil {
		_ = response.Body.Close()
		t.Fatal("accepted a different URL")
	}
	response, err := fetch(dest)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(response.Body)
	_ = response.Body.Close()
	if response.StatusCode != 429 || !bytes.Equal(b, []byte{0, 255, 10}) || response.Header.Get("Date") != date || response.Header.Get("Retry-After") != "10" || response.Header.Get("Set-Cookie") != "" {
		t.Fatal(response.Status, response.Header, b)
	}
	f.change(t, "sign", nil, 204)
	if response, err := fetch(dest); err == nil {
		_ = response.Body.Close()
		t.Fatal("revoked grant accepted")
	}
	if hits.Load() != 1 {
		t.Fatal("revocation failed", hits.Load())
	}
}

func TestResourceOwnerFolder(t *testing.T) {
	f := setupResource(t)
	dir := t.TempDir()
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "private"), []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "link")); err != nil {
		t.Fatal(err)
	}
	b, stop, err := resource.ListenFolder(t.Context(), dir, true)
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	f.change(t, "docs", resourceSpec{Folder: &b}, 200)
	w := httptest.NewRecorder()
	f.s.appResourceFor(w, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/.skalet/host/resources", nil), f.app)
	listed := w.Body.Bytes()
	if !bytes.Contains(listed, []byte(`"name":"docs"`)) || strings.Contains(string(listed), b.Secret) || strings.Contains(string(listed), dir) {
		t.Fatal(string(listed))
	}
	call := func(op, path, body string, want int) string {
		t.Helper()
		res, err := f.folder(t, f.app, op, path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = res.Body.Close() }()
		b, _ := io.ReadAll(res.Body)
		if res.StatusCode != want {
			t.Fatal(op, path, res.StatusCode, string(b))
		}
		return string(b)
	}
	call("mkdir", "work", "", 204)
	call("write", "work/report", "abc\x00xyz", 204)
	if got := call("read", "work/report", "", 200); got != "abc\x00xyz" {
		t.Fatal(got)
	}
	if got := call("list", "work", "", 200); !strings.Contains(got, "report") {
		t.Fatal(got)
	}
	call("read", "link/private", "", 404)
	call("write", "link/new", "x", 400)
	call("list", "../", "", 400)
	b.Write = false
	f.change(t, "docs", resourceSpec{Folder: &b}, 200)
	if response, err := f.folder(t, f.app, "write", "work/report", nil); err == nil {
		_ = response.Body.Close()
		t.Fatal("write on read-only grant")
	}
	_, err = f.s.Apps.Install(t.Context(), examples(t, "static-hello"), true)
	if err != nil {
		t.Fatal(err)
	}
	next, err := f.s.Apps.Get(f.app.ID())
	if err != nil {
		t.Fatal(err)
	}
	if response, err := f.folder(t, next, "read", "work/report", nil); err == nil {
		_ = response.Body.Close()
		t.Fatal("grant survived app replacement")
	}
}

func TestResourceGrantRequiresNativeOwner(t *testing.T) {
	f := setupResource(t)
	r := newResourceRequest(t, "PUT", f.address+"/api/resource-grants/"+f.app.ID()+"/sample", strings.NewReader(`{"method":"GET","url":"https://example.invalid/pass"}`))
	res, err := http.DefaultClient.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != 401 {
		t.Fatal(res.StatusCode)
	}
	f.change(t, "sample", resourceSpec{Method: "GET", URL: "http://example.invalid/pass"}, 400)
	f.change(t, "sample", map[string]any{"method": "GET", "url": "https://example.invalid/pass", "unexpected": true}, 400)
}

func TestResourceUnsignedPOSTAndSignedGET(t *testing.T) {
	f := setupResource(t)
	const content = `{"code":"test"}`
	for _, method := range []string{"GET", "POST"} {
		t.Run(method, func(t *testing.T) {
			body, signature := "", "Signature fixture.123.example"
			if method == "POST" {
				body, signature = content, ""
			}
			up := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				raw, _ := io.ReadAll(r.Body)
				if r.Method != method || r.URL.RequestURI() != "/service" || string(raw) != body || r.Header.Get("Authorization") != signature {
					t.Error("upstream envelope changed")
				}
				w.WriteHeader(http.StatusCreated)
			}))
			defer up.Close()
			dest := up.URL + "/service"
			f.change(t, "sample", resourceSpec{Method: method, URL: dest}, 200)
			f.useTestEndpoint(t, "sample", up)
			r := newResourceRequest(t, method, dest, strings.NewReader(body))
			r.Header.Set("Authorization", signature)
			res, err := f.fetch(t, "sample", r)
			if err != nil {
				t.Fatal(err)
			}
			_ = res.Body.Close()
			if res.StatusCode != 201 {
				t.Fatal(res.Status)
			}
		})
	}
}

func newResourceRequest(t *testing.T, method, target string, body io.Reader) *http.Request {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, target, body)
	if err != nil {
		t.Fatal(err)
	}
	return req
}

func (f resourceFixture) useTestEndpoint(t *testing.T, name string, up *httptest.Server) {
	t.Helper()
	set := &f.s.resources
	set.mu.Lock()
	defer set.mu.Unlock()
	g := set.grants[resourceID{f.app.ID(), name}]
	if g == nil {
		t.Fatal("fixture grant unavailable")
	}
	g.client = up.Client()
}

// An app's resource requests under way together are bounded by its own slots, so one app's pending requests, waiting
// on the Door, hold up no other app's.
func TestEachAppHasResourceSlotsOfItsOwn(t *testing.T) {
	set := resourceSet{slots: map[string]chan struct{}{}}
	taken := make([]func(), 0, resourceSlots)
	for range resourceSlots {
		free, ok := set.slot("busy")
		if !ok {
			t.Fatal("an app had fewer slots than its own")
		}
		taken = append(taken, free)
	}
	if _, ok := set.slot("busy"); ok {
		t.Fatal("an app went past its slots")
	}
	free, ok := set.slot("other")
	if !ok {
		t.Fatal("one app's pending requests held up another's")
	}
	free()
	taken[0]()
	if _, ok := set.slot("busy"); !ok {
		t.Fatal("a freed slot stayed taken")
	}
}
