package resource

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A change writes a file whole in its place, or makes a folder, below its root: never a read, the root itself, a path
// out, a file past the limit, or into a folder that isn't there.
func TestServeChangeWritesAndMakesFoldersOnly(t *testing.T) {
	dir := t.TempDir()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	serve := func(op, name, body string) int {
		w := httptest.NewRecorder()
		ServeChange(w, root, op, name, strings.NewReader(body))
		return w.Code
	}
	if code := serve("mkdir", "kept", ""); code != http.StatusNoContent {
		t.Fatal("mkdir", code)
	}
	for _, body := range []string{"first", "second"} {
		if code := serve("write", "kept/report.txt", body); code != http.StatusNoContent {
			t.Fatal("write", code)
		}
	}
	if got, err := os.ReadFile(filepath.Join(dir, "kept", "report.txt")); err != nil || string(got) != "second" { // #nosec G304 -- the test's own temporary folder.
		t.Fatal("the write didn't land whole", string(got), err)
	}
	for _, bad := range [][2]string{{"read", "kept/report.txt"}, {"list", "."}, {"write", "."}, {"write", "../out"}, {"mkdir", "/tmp/x"}, {"", "x"}} {
		if code := serve(bad[0], bad[1], "x"); code != http.StatusBadRequest {
			t.Fatalf("%s %q answered %d", bad[0], bad[1], code)
		}
	}
	for _, failed := range [][3]string{{"write", "missing/report.txt", "x"}, {"write", "large", strings.Repeat("x", Limit+1)}, {"mkdir", "kept", ""}} {
		if code := serve(failed[0], failed[1], failed[2]); code != http.StatusBadRequest {
			t.Fatalf("%s %q answered %d", failed[0], failed[1], code)
		}
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 1 {
		t.Fatal("a failed write left something behind", entries, err)
	}
}
