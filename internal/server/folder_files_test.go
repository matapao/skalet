package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"skalet.app/skalet/internal/tasksandbox"
)

// An app's page asks for its tasks' files by task, operation and path only, when its manifest names a runtime: it reads
// with GET (or HEAD) and changes only with POST, writing nothing hidden, and a task it never ran is not found to read.
// Making a task's folder for a change, writing through no link, and the confinement are tasksandbox's and resource's
// (their tests).
func TestAppAsksForItsTaskFilesByTaskOperationAndPathOnly(t *testing.T) {
	f := newHeldFixture(t)
	s := f.s
	for _, app := range []string{"reports", "plain"} {
		runtimes := []string{}
		if app == "reports" {
			runtimes = []string{"codex"}
		}
		if _, err := s.Apps.Install(t.Context(), askingFor(t, app, runtimes...), false); err != nil {
			t.Fatal(err)
		}
	}
	app := "reports"
	ask := func(method, query string) int {
		req := httptest.NewRequestWithContext(t.Context(), method, "/.skalet/host/session?"+query, strings.NewReader("kept"))
		w := httptest.NewRecorder()
		s.appSessionFor(w, req, app)
		return w.Code
	}
	list, write := "folder=report:7&op=list&path=.", "folder=report:7&op=write&path=kept/report.pdf"
	for _, method := range []string{http.MethodGet, http.MethodPost} {
		if code := ask(method, list); code != http.StatusServiceUnavailable {
			t.Fatal("task files without a task runner", method, code)
		}
	}
	s.taskRunner = &tasksandbox.Runner{}
	if code := ask(http.MethodGet, list+"&session=x"); code != http.StatusBadRequest {
		t.Fatal("an unknown parameter was taken", code)
	}
	for _, query := range []string{list, write} {
		method := map[string]string{list: http.MethodGet, write: http.MethodPost}[query]
		if code := ask(method, query); code != http.StatusNotFound {
			t.Fatal("a task never run was found, or made with no home for it", method, code)
		}
	}
	if code := ask(http.MethodPost, "folder=report:7&op=read&path=out.md"); code != http.StatusBadRequest {
		t.Fatal("a POST that changes nothing", code)
	}
	if code := ask(http.MethodHead, "folder=report:7&op=write&path=.claude/settings.json"); code != http.StatusNotFound {
		t.Fatal("a HEAD, which another origin may send, was taken as a change", code)
	}
	for _, hidden := range []string{".claude/settings.json", ".config/codex/config.toml", "kept/.mcp.json"} {
		if code := ask(http.MethodPost, "folder=report:7&op=write&path="+hidden); code != http.StatusForbidden {
			t.Fatal("a page wrote where runtimes keep their state", hidden, code)
		}
	}
	app = "plain"
	if code := ask(http.MethodPost, write); code != http.StatusForbidden {
		t.Fatal("an app that names no runtime made a task folder", code)
	}
}

// What a page learns of its sessions says where Skalet keeps task folders, once there is a task runner to keep them.
func TestSessionInfoSaysWhereFoldersAre(t *testing.T) {
	f := newHeldFixture(t)
	if _, err := f.s.Apps.Install(t.Context(), askingFor(t, "reports", "codex"), false); err != nil {
		t.Fatal(err)
	}
	info := func() string {
		w := httptest.NewRecorder()
		f.s.appSessionFor(w, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/.skalet/host/session", nil), "reports")
		return w.Body.String()
	}
	if got := info(); strings.Contains(got, `"folders"`) {
		t.Fatal("folders without a task runner", got)
	}
	f.s.taskRunner = &tasksandbox.Runner{}
	if got := info(); !strings.Contains(got, `"folders":"tasks"`) {
		t.Fatal(got)
	}
}
