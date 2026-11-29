package apps

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"skalet.app/skalet/internal/launcher"
	"skalet.app/skalet/internal/settings"
)

// The launcher's tool routes: an app's tools with their inputs, the owner's switch (checked against its schema, and
// kept), and a call refused while the switch is off and its input held to the tool's schema once on.
func TestTheLaunchersToolRoutes(t *testing.T) {
	m, _ := manager(t)
	if _, err := m.Install(context.Background(), publishing(t, "first", "main"), false); err != nil {
		t.Fatal(err)
	}
	store, err := settings.Open(filepath.Join(t.TempDir(), "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	l := launcher.New(launcher.Options{Boot: "boot", Port: func() int { return 4100 }, Settings: store,
		SetLAN: func(context.Context, bool) error { return nil }, Door: func() string { return "" }})
	Routes(l, m)
	ask := func(method, path, body string) (int, string) {
		r := httptest.NewRequestWithContext(context.Background(), method, path, strings.NewReader(body))
		r.Host = "127.0.0.1:4100"
		if body != "" {
			r.Header.Set("content-type", "application/json")
		}
		w := httptest.NewRecorder()
		l.ServeHTTP(w, r)
		return w.Code, w.Body.String()
	}

	code, body := ask(http.MethodGet, "/api/apps/first/tools", "")
	var view ToolsView
	if code != http.StatusOK || json.Unmarshal([]byte(body), &view) != nil || view.On || len(view.Tools) != 2 ||
		!strings.Contains(string(view.Tools[0].Input), `"required":["to"]`) {
		t.Fatalf("%d %s", code, body)
	}
	if code, body := ask(http.MethodPost, "/api/apps/first/tools/board", `{}`); code != http.StatusForbidden ||
		!strings.Contains(body, "aren't on for your agents") {
		t.Fatalf("a call while off: %d %s", code, body)
	}
	for _, bad := range []string{`{"on":"yes"}`, `{}`, `{"on":true,"more":1}`} {
		if code, _ := ask(http.MethodPost, "/api/apps/first/tools", bad); code != http.StatusBadRequest {
			t.Fatalf("%s: %d", bad, code)
		}
	}
	if code, body := ask(http.MethodPost, "/api/apps/first/tools", `{"on":true}`); code != http.StatusOK ||
		!strings.Contains(body, `"on":true`) || !m.ToolsOn("first") {
		t.Fatalf("on: %d %s", code, body)
	}
	if code, body := ask(http.MethodGet, "/api/apps", ""); code != http.StatusOK ||
		!strings.Contains(body, `"tools":2,"toolsOn":true`) {
		t.Fatalf("the launcher's list, its switch on: %d %s", code, body)
	}
	if code, body := ask(http.MethodGet, "/api/apps/first/resources", ""); code != http.StatusOK ||
		!strings.Contains(body, `"toolsOn":true`) || !strings.Contains(body, `"name":"move"`) {
		t.Fatalf("resources: %d %s", code, body)
	}
	if code, body := ask(http.MethodPost, "/api/apps/first/tools/move", `{"to":12}`); code != http.StatusBadRequest ||
		!strings.Contains(body, "The input of move isn't right") {
		t.Fatalf("an input its schema refuses: %d %s", code, body)
	}
	if code, _ := ask(http.MethodPost, "/api/apps/first/tools/jump", `{}`); code != http.StatusNotFound {
		t.Fatalf("a tool it hasn't: %d", code)
	}
	if code, _ := ask(http.MethodGet, "/api/apps/nobody/tools", ""); code != http.StatusNotFound {
		t.Fatalf("an app that isn't there: %d", code)
	}
}
