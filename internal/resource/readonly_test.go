package resource

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

// A read-only answer lists and reads below its root, and refuses every write, the root as a file, and a path out.
func TestServeReadOnlyListsAndReadsOnly(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "out.md"), []byte("# Result"), 0o600); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	serve := func(op, name string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		ServeReadOnly(w, root, op, name)
		return w
	}
	if w := serve("read", "out.md"); w.Code != 200 || w.Body.String() != "# Result" || w.Header().Get("Content-Type") != "application/octet-stream" {
		t.Fatal("read", w.Code, w.Body.String())
	}
	w := serve("list", ".")
	var rows []struct{ Name string }
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &rows) != nil || len(rows) != 1 || rows[0].Name != "out.md" {
		t.Fatal("list", w.Code, w.Body.String())
	}
	for _, bad := range [][2]string{{"write", "out.md"}, {"mkdir", "new"}, {"read", "."}, {"read", "../out.md"}, {"read", "/etc/hosts"}, {"", "out.md"}} {
		if w := serve(bad[0], bad[1]); w.Code != http.StatusBadRequest {
			t.Fatalf("%s %q answered %d", bad[0], bad[1], w.Code)
		}
	}
	if w := serve("read", "missing.md"); w.Code != http.StatusNotFound {
		t.Fatal("a missing file", w.Code)
	}
}
