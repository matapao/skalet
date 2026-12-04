package owner

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A browser's grant lasts while Skalet runs: what a browser keeps, which a program on its port could read while Skalet is
// away, opens nothing after a restart. An installation waiting to pair survives one, until the owner changes, and no
// raw credential is written. With no owner's gate there is no owner to pair with, and no store.
func TestBrowserGrantsEndWithSkaletAndInstallsWithTheOwner(t *testing.T) {
	path := filepath.Join(t.TempDir(), "grants.json")
	if b, err := BrowserStore(path, nil); err == nil || b != nil {
		t.Fatal("browsers paired with no owner")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("a store with no owner wrote", err)
	}
	gate, _ := NewGate(HashOf("first owner"))
	open := func(g *Gate) *Browsers {
		b, err := BrowserStore(path, g)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	b := open(gate)
	frame, err := b.Ticket("app")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = b.Redeem(frame); err == nil {
		t.Fatal("a frame's ticket opened the launcher")
	}
	ticket, err := b.Ticket("launcher")
	if err != nil {
		t.Fatal(err)
	}
	grant, err := b.Redeem(ticket)
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil)
	r.Header.Set(BrowserHeader, grant)
	if !b.Allows(r) {
		t.Fatal("a browser's grant opens nothing")
	}
	if open(gate).Allows(r) {
		t.Fatal("a browser's grant outlived Skalet")
	}
	if _, err = b.Redeem(ticket); err == nil {
		t.Fatal("consumed ticket")
	}
	id, c, err := b.PrepareInstall("", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, pair := range [][2]string{{id, ""}, {c, id}, {id, grant}} {
		if _, err := b.InstallBrowser(pair[0], pair[1]); err == nil {
			t.Fatal("installation requires both pieces")
		}
	}
	b = open(gate)
	second, err := b.InstallBrowser(id, c)
	if err != nil || second == grant {
		t.Fatal("installation grant", err)
	}
	if _, err = b.InstallBrowser(id, c); err == nil {
		t.Fatal("installation transfer reused")
	}
	waiting, cookie, err := b.PrepareInstall("", "")
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path) // #nosec G304 -- generated test grants in t.TempDir
	if err != nil {
		t.Fatal(err)
	}
	for _, raw := range []string{ticket, grant, id, c, second, waiting, cookie} {
		if strings.Contains(string(data), raw) {
			t.Fatal("raw credential persisted")
		}
	}
	next, _ := NewGate(HashOf("new owner"))
	if _, err := open(next).InstallBrowser(waiting, cookie); err == nil {
		t.Fatal("an installation survived owner rotation")
	}
}

func TestFrameCredentialsStayAtTheirListener(t *testing.T) {
	gate, err := NewGate(HashOf("the owner"))
	if err != nil {
		t.Fatal(err)
	}
	b, err := BrowserStore(filepath.Join(t.TempDir(), "grants"), gate)
	if err != nil || b == nil {
		t.Fatal(err)
	}
	nonce, err := NewNonce()
	if err != nil {
		t.Fatal(err)
	}
	other, err := BrowserStore(filepath.Join(t.TempDir(), "other"), gate)
	if err != nil {
		t.Fatal(err)
	}
	answer := b.ListenerProof("a", nonce)
	if answer == "" || b.ListenerProof("a", nonce) != answer || other.ListenerProof("a", nonce) == answer || b.ListenerProof("b", nonce) == answer || b.ListenerProof("a", "bad") != "" {
		t.Fatal("listener proof must bind the challenge, workspace and listener")
	}
	ticket, err := b.Ticket("a")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := b.OpenFrame(ticket, "b"); err == nil {
		t.Fatal("wrong listener")
	}
	cookie, page, err := b.OpenFrame(ticket, "a")
	if err != nil || cookie == page {
		t.Fatal(err)
	}
	r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil)
	r.Header.Set("Cookie", AppCookiePrefix+"a="+cookie+"; "+AppCookiePrefix+"b="+cookie+"; "+InstallCookiePrefix+"4100=private; app=ok")
	r.Header.Set(BrowserHeader, "private")
	for _, sent := range []string{"", cookie, page + "x"} {
		r.Header.Set(FrameHeader, sent)
		if framed, asks := b.Frame(r, "a"); !framed || asks {
			t.Fatal("the frame's cookie, which goes to every loopback port, was taken for its page", sent)
		}
	}
	r.Header.Set(FrameHeader, page)
	if framed, asks := b.Frame(r, "a"); !framed || !asks {
		t.Fatal("the frame's page")
	}
	if framed, _ := b.Frame(r, "b"); framed {
		t.Fatal("frame scope")
	}
	// the app in a second window takes its one cookie, and each window's pages still ask with their own secret
	second, err := b.Ticket("a")
	if err != nil {
		t.Fatal(err)
	}
	cookie2, page2, err := b.OpenFrame(second, "a")
	if err != nil {
		t.Fatal(err)
	}
	r.Header.Set("Cookie", AppCookiePrefix+"a="+cookie2)
	for _, sent := range []string{page, page2} {
		r.Header.Set(FrameHeader, sent)
		if framed, asks := b.Frame(r, "a"); !framed || !asks {
			t.Fatal("a window of the app lost its page when another opened")
		}
	}
	elsewhere, err := b.Ticket("b")
	if err != nil {
		t.Fatal(err)
	}
	cookieB, pageB, err := b.OpenFrame(elsewhere, "b")
	if err != nil {
		t.Fatal(err)
	}
	r.Header.Set(FrameHeader, pageB)
	if framed, asks := b.Frame(r, "a"); !framed || asks {
		t.Fatal("another app's page asked for this one")
	}
	r.Header.Set("Cookie", AppCookiePrefix+"a="+cookieB)
	r.Header.Set(FrameHeader, page)
	if framed, asks := b.Frame(r, "a"); framed || asks {
		t.Fatal("another app's cookie framed this one")
	}
	r.Header.Set("Cookie", AppCookiePrefix+"a="+cookie+"; "+AppCookiePrefix+"b="+cookie+"; "+InstallCookiePrefix+"4100=private; app=ok")
	r.Header.Set(FrameHeader, page)
	StripBrowser(r.Header)
	if r.Header.Get(BrowserHeader) != "" || r.Header.Get(FrameHeader) != "" || r.Header.Get("Cookie") != "app=ok" {
		t.Fatal("credentials reached an app")
	}
}
