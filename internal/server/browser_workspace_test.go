package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"skalet.app/skalet/internal/owner"
	"skalet.app/skalet/internal/web"
	"strings"
	"testing"
	"time"
)

// browserServer runs a Skalet with an owner gate for a browser test, and the test with it once it serves.
func browserServer(t *testing.T, test func(ctx context.Context, s *Server)) {
	t.Helper()
	if os.Getenv("SKALET_TEST_BROWSER") != "1" {
		t.Skip("set SKALET_TEST_BROWSER=1 to run Chromium against the workspace")
	}
	t.Setenv("SKALET_ACCOUNT_DIR", filepath.Join(t.TempDir(), "account"))
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	gate, err := owner.NewGate(owner.HashOf("browser test OS owner"))
	if err != nil {
		t.Fatal(err)
	}
	ready := make(chan *Server, 1)
	done := make(chan error, 1)
	out := &syncBuffer{}
	data := filepath.Join(t.TempDir(), "data")
	go func() {
		done <- Run(ctx, Options{PortSet: true, Data: data, Owner: gate, Out: out}, func(s *Server) { ready <- s })
	}()
	select {
	case s := <-ready:
		defer func() {
			cancel()
			if err := <-done; err != nil {
				t.Error(err)
			}
		}()
		test(ctx, s)
	case err := <-done:
		t.Fatal(err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
}

func TestInstalledWebWorkspace(t *testing.T) {
	static := examples(t, "static-hello")
	browserServer(t, func(ctx context.Context, s *Server) {
		if _, err := s.Apps.Install(ctx, static, false); err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequestWithContext(ctx, http.MethodPut, "/api/workspace/views/sample", strings.NewReader(`{"title":"Sample analysis","panes":[{"title":"Orders","html":"<button data-action='total'>Show total</button><script>self.onmessage=({data})=>{if(data.action==='total')render('<h2>Order total 42</h2>')}</script>"}]}`))
		req.Header.Set("Content-Type", "application/json")
		req.SetPathValue("id", "5450eeee-0351-4560-bc20-874ec23b2828")
		rec := httptest.NewRecorder()
		s.workspace(rec, req)
		if rec.Code != 200 {
			t.Fatal(rec.Body.String())
		}
		ticket, err := s.Browsers.Ticket("launcher")
		if err != nil {
			t.Fatal(err)
		}
		exerciseWorkspace(t, ctx, web.Loopback(s.LauncherPort()), ticket)
	})
}

// An app whose page embeds another of its owner listeners opens with both authorized: the other one's front lets
// the embedded page through, where before it refused it for want of its own ticket.
func TestOpeningAnAppAuthorizesItsOtherOwnerListeners(t *testing.T) {
	static := examples(t, "static-hello")
	browserServer(t, func(ctx context.Context, s *Server) {
		pkg := t.TempDir()
		if err := os.CopyFS(pkg, os.DirFS(static)); err != nil {
			t.Fatal(err)
		}
		manifest := `{"$schema":"https://skalet.app/schemas/app.v0.json","manifest":"app.v0","id":"two-listeners",
"name":"Two listeners","version":"0.1.0","description":"A page and the frames it embeds, on two owner listeners.",
"requires":{"skalet":">=0.1.0"},"run":{"static":{"root":"web"}},"open":"main",
"listeners":{"main":{"audience":"owner"},"frames":{"audience":"owner"}}}`
		if err := os.WriteFile(filepath.Join(pkg, "skalet.json"), []byte(manifest), 0o600); err != nil {
			t.Fatal(err)
		}
		a, err := s.Apps.Install(ctx, pkg, false)
		if err != nil {
			t.Fatal(err)
		}
		frames := a.ListenerURL("frames", "127.0.0.1")
		if frames == "" {
			t.Fatal("the frames listener has no address")
		}
		ticket, err := s.Browsers.Ticket("launcher")
		if err != nil {
			t.Fatal(err)
		}
		d := openWorkspace(t, ctx, web.Loopback(s.LauncherPort()), ticket)
		d.script(`await click('#apps .tile-open');await get('iframe.workspace-frame');`)
		d.frame("iframe.workspace-frame")
		d.script(`await wait(()=>document.body.innerText.includes('Hello from a static app'));
const f=document.createElement('iframe');f.id='embedded';f.src=` + jsString(frames+"/") + `;document.body.append(f);`)
		d.frame("#embedded")
		d.script(`await wait(()=>document.body.innerText.includes('Hello from a static app'))`)
		d.top()
	})
}

// jsString is s as a JavaScript string literal.
func jsString(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) + `"`
}
