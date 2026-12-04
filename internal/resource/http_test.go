package resource

import (
	"bytes"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFolderBrokerVerifiesPeerAndAccess(t *testing.T) {
	dir := t.TempDir()
	a, stop, err := ListenFolder(t.Context(), dir, false)
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	other, closeOther, err := ListenFolder(t.Context(), t.TempDir(), true)
	if err != nil {
		t.Fatal(err)
	}
	defer closeOther()
	c, err := FolderClient(a.Certificate)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := FolderClient([]byte("bad")); err == nil {
		t.Fatal("accepted invalid certificate")
	}
	call := func(port int, token, op string) (int, error) {
		r, _ := http.NewRequestWithContext(t.Context(), "POST", FolderURL(port, op, "example"), nil)
		r.Header.Set("Authorization", "Bearer "+token)
		res, err := c.Do(r)
		if err != nil {
			return 0, err
		}
		_ = res.Body.Close()
		return res.StatusCode, nil
	}
	if _, err := call(other.Port, a.Secret, "read"); err == nil {
		t.Fatal("trusted another broker")
	}
	if code, err := call(a.Port, other.Secret, "read"); err != nil || code != 403 {
		t.Fatal(code, err)
	}
	if code, err := call(a.Port, a.Secret, "write"); err != nil || code != 403 {
		t.Fatal(code, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "example")); !os.IsNotExist(err) {
		t.Fatal(err)
	}
}

func TestResourcePublicTransportAndBounds(t *testing.T) {
	for _, s := range []string{"http://example.invalid/fetch", "https://user@example.invalid/fetch", "https://example.invalid/a#b", "/local"} {
		if HTTPS("POST", s) {
			t.Fatal(s)
		}
	}
	if HTTPS("DELETE", "https://example.invalid/a") || !HTTPS("GET", "https://example.invalid/a?b=%2F") {
		t.Fatal("incorrect HTTPS grant")
	}
	c := PublicClient()
	if _, err := dialPublic(t.Context(), "tcp", "127.0.0.1:80"); err == nil {
		t.Fatal("local destination accepted")
	}
	if _, err := dialPublic(t.Context(), "tcp", "169.254.169.254:80"); err == nil {
		t.Fatal("local destination accepted")
	}
	if !errors.Is(c.CheckRedirect(nil, nil), http.ErrUseLastResponse) {
		t.Fatal("redirect allowed")
	}
	if _, err := Read(bytes.NewReader(make([]byte, Limit+1))); err == nil {
		t.Fatal("unbounded response")
	}
}

func TestOversizedWritePreservesFile(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "existing")
	if err := os.WriteFile(file, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	if err := writeFile(root, "existing", strings.NewReader(strings.Repeat("x", Limit+1))); err == nil {
		t.Fatal("oversized write accepted")
	}
	b, err := os.ReadFile(file) // #nosec G304 -- this test’s fixed fixture under t.TempDir().
	if err != nil || string(b) != "original" {
		t.Fatal(string(b), err)
	}
}
