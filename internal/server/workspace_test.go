package server

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"skalet.app/skalet/internal/paths"
	"strings"
	"testing"
)

func TestSharedWorkspaceKeepsViewsAndRejectsStaleLayouts(t *testing.T) {
	data := paths.Data(t.TempDir())
	if err := os.MkdirAll(filepath.Dir(data.State("workspace.json")), 0700); err != nil {
		t.Fatal(err)
	}
	s := &Server{Data: data}
	id := "b247240c-809e-4d35-ad05-47e3af85c144"
	call := func(method, name, match, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequestWithContext(t.Context(), method, "/api/workspace", strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("If-Match", `"`+match+`"`)
		r.SetPathValue("id", name)
		w := httptest.NewRecorder()
		s.workspace(w, r)
		return w
	}
	layout := `{"pages":[],"layout":{},"visible":true}`
	if r := call("PUT", "", "0", layout); r.Code != 200 {
		t.Fatal(r.Code, r.Body.String())
	}
	if r := call("PUT", "", "0", layout); r.Code != 409 {
		t.Fatal("stale change", r.Code)
	}
	if r := call("PUT", id, "", `{"title":"Study","panes":[{"title":"Totals","html":"<p>42</p>"}]}`); r.Code != 200 {
		t.Fatal(r.Code, r.Body.String())
	}
	s = &Server{Data: data}
	if r := call("GET", "", "", ""); r.Code != 200 || !strings.Contains(r.Body.String(), id) || !strings.Contains(r.Body.String(), `"visible":true`) {
		t.Fatal("restart lost workspace", r.Body.String())
	}
	if r := call(http.MethodDelete, id, "", ""); r.Code != 200 {
		t.Fatal(r.Code)
	}
	if r := call("GET", "", "", ""); strings.Contains(r.Body.String(), id) {
		t.Fatal("forgotten view survived")
	}
}
