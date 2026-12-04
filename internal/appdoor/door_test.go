package appdoor

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func opened(t *testing.T) *Gate {
	t.Helper()
	g, err := Open(filepath.Join(t.TempDir(), "door.json"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(g.Close)
	return g
}
func pending(t *testing.T, g *Gate, app string, dir Direction) Entry {
	t.Helper()
	for {
		rows, change := g.List(app, dir)
		for _, r := range rows {
			if r.State == "pending" {
				return r
			}
		}
		select {
		case <-change:
		case <-t.Context().Done():
			t.Fatal("no pending crossing")
		}
	}
}
func TestWebTrafficIsHeldInBothDirections(t *testing.T) {
	g := opened(t)
	ran := make(chan struct{})
	h := g.HTTP("notes", "external", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(ran)
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte("answer"))
	}))
	w := httptest.NewRecorder()
	done := make(chan struct{})
	go func() {
		defer close(done)
		h.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), "POST", "/items", strings.NewReader("question")))
	}()
	in := pending(t, g, "notes", In)
	select {
	case <-ran:
		t.Fatal("request crossed early")
	default:
	}
	_, p, ok := g.Preview(in.ID)
	if !ok || !strings.Contains(string(p), "question") {
		t.Fatal("missing preview")
	}
	if g.Decide(in.ID, "wrong", true) == nil {
		t.Fatal("approved a different packet")
	}
	if err := g.Decide(in.ID, in.Digest, true); err != nil {
		t.Fatal(err)
	}
	out := pending(t, g, "notes", Out)
	if out.Exchange != in.Exchange {
		t.Fatal("lost exchange")
	}
	select {
	case <-done:
		t.Fatal("response crossed early")
	default:
	}
	if err := g.Decide(out.ID, out.Digest, false); err != nil {
		t.Fatal(err)
	}
	<-done
	if w.Code != 403 || strings.Contains(w.Body.String(), "answer") {
		t.Fatal(w.Code, w.Body.String())
	}
	if _, _, ok := g.Preview(out.ID); ok {
		t.Fatal("retained declined bytes")
	}
	if rows, _ := g.List("different", ""); len(rows) != 0 {
		t.Fatal("different app saw history")
	}
}
func TestCancelRestartAndSnapshots(t *testing.T) {
	g := opened(t)
	route := Route{"app", Out, "connector", "read", ID()}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	body := []byte("original")
	done := make(chan error, 1)
	go func() { _, err := g.Pass(ctx, route, body); done <- err }()
	r := pending(t, g, "app", Out)
	body[0] = 'x'
	_, preview, ok := g.Preview(r.ID)
	if !ok || len(preview) == 0 {
		t.Fatal("missing snapshot")
	}
	preview[0] = 'y'
	_, again, _ := g.Preview(r.ID)
	if string(again) != "original" {
		t.Fatal("mutable approval")
	}
	restarted, err := Open(g.path)
	if err != nil {
		t.Fatal(err)
	}
	rows, _ := restarted.List("app", "")
	if len(rows) != 1 || rows[0].State != "interrupted" || restarted.Decide(r.ID, r.Digest, true) == nil {
		t.Fatal("replayed after restart")
	}
	cancel()
	if <-done == nil || g.Decide(r.ID, r.Digest, true) == nil {
		t.Fatal("approved after cancellation")
	}
}
