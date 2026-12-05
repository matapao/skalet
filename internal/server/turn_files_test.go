package server

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"skalet.app/skalet/internal/tasksandbox"
	"skalet.app/skalet/internal/web"
)

// A turn is given files of its app's own named folder only: Skalet's own turns, a turn with no named folder or with
// none, a folder the app hasn't, and files past the schema's bounds are each refused, saying why, before the turn
// reaches the engine.
func TestAnAppsTurnIsGivenFilesOfItsNamedFolderOnly(t *testing.T) {
	r := start(t)
	m := r.server.Apps
	if _, err := m.Install(t.Context(), askingFor(t, "reports", "codex"), false); err != nil {
		t.Fatal(err)
	}
	s := &Server{Apps: m}
	s.owner = &ownerTools{s: s}
	reached := 0
	s.o.executeTask = func(_ *Server, _ context.Context, _, _ string, _ []byte, _ http.Header) (*http.Response, error) {
		reached++
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("event: done\ndata: {\"ok\":true,\"text\":\"done\"}\n\n"))}, nil
	}
	post := func(app, body string) (int, string) {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/.skalet/host/session", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		if app == "" {
			s.assistantTurn(w, req)
		} else {
			s.appSessionFor(w, req, app)
		}
		return w.Code, w.Body.String()
	}
	turn := func(fields string) string { return `{"runtime":"codex","prompt":"Pay the bill."` + fields + `}` }
	mail := `"files":[{"path":"kept/mail.pdf","name":"Mail from the bank.pdf","type":"application/pdf"}]`
	refused := func(app, body string, status int, why string) {
		t.Helper()
		if code, reply := post(app, body); code != status || !strings.Contains(reply, why) {
			t.Errorf("%s: %d %s", body, code, reply)
		}
	}
	refused("", turn(`,"folder":"report:7",`+mail), http.StatusBadRequest, "Skalet's own turns take no files")
	refused("reports", turn(`,`+mail), http.StatusBadRequest, "in its named folder")
	refused("reports", turn(`,"folder":"none",`+mail), http.StatusBadRequest, "in its named folder")
	refused("reports", turn(`,"folder":"report:7",`+mail), http.StatusServiceUnavailable, "isolated task runner")
	s.taskRunner = &tasksandbox.Runner{}
	refused("reports", turn(`,"folder":"report:7",`+mail), http.StatusNotFound, "no folder by that name")
	many := `"files":[` + strings.Repeat(`{"path":"a.pdf"},`, tasksandbox.MaxFiles) + `{"path":"a.pdf"}]`
	for _, files := range []string{many, `"files":[{"path":""}]`, `"files":[{"path":"a\npdf"}]`, `"files":[{"path":"a.pdf","name":"Mail\u0007"}]`,
		`"files":[{"path":"a.pdf","name":""}]`, `"files":[{"path":"a.pdf","type":"pdf"}]`, `"files":[{"path":"a.pdf","type":"text/plain; charset=utf-8"}]`,
		`"files":[{"path":"a.pdf","size":4}]`, `"files":[{"name":"a.pdf"}]`} {
		refused("reports", turn(`,"folder":"report:7",`+files), http.StatusBadRequest, "")
	}
	if reached != 0 {
		t.Fatalf("%d refused turns reached the engine", reached)
	}
	if code, reply := post("reports", turn(`,"files":[]`)); code != http.StatusOK || reached != 1 {
		t.Fatal("a turn given no files", code, reply)
	}
}

// Each file a turn can't be given is refused, 400, naming it and why: one outside its folder, one that isn't a
// regular file, one that isn't there, and one that is a link or is reached through one.
func TestATurnsFilesAreRefusedSayingWhichAndWhy(t *testing.T) {
	folder, outside := t.TempDir(), filepath.Join(t.TempDir(), "secret.pdf")
	for _, name := range []string{filepath.Join(folder, "kept", "mail.pdf"), outside} {
		if err := os.MkdirAll(filepath.Dir(name), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, []byte("%PDF"), 0o600); err != nil { // #nosec G703 -- a synthetic file in the test's own folders.
			t.Fatal(err)
		}
	}
	root, err := os.OpenRoot(folder)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	if err := givenFiles(root, []tasksandbox.File{{Path: "kept/mail.pdf", Name: "Mail", Type: "application/pdf"}}); err != nil {
		t.Fatal(err)
	}
	refused := func(path, why string) {
		t.Helper()
		err := givenFiles(root, []tasksandbox.File{{Path: "kept/mail.pdf"}, {Path: path}})
		var refusal *web.Error
		if !errors.As(err, &refusal) || refusal.Status != http.StatusBadRequest || !strings.Contains(refusal.Message, strconv.Quote(path)+" "+why) {
			t.Errorf("%s: %v", path, err)
		}
	}
	outsideFolder := "isn't a clean path below the turn's folder"
	refused("../secret.pdf", outsideFolder)
	refused(filepath.ToSlash(outside), outsideFolder)
	refused("kept", "isn't a regular file")
	refused("kept/none.pdf", "isn't in the turn's folder")
	for link, target := range map[string]string{"escape.pdf": outside, "linked": filepath.Join(folder, "kept")} {
		if err := os.Symlink(target, filepath.Join(folder, link)); err != nil {
			t.Skip("no symbolic links here")
		}
	}
	refused("escape.pdf", "is a link")
	refused("linked/mail.pdf", "is reached through a link")
}
