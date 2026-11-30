package front

import (
	"context"
	"net/http"
	"strconv"
	"testing"
	"time"

	"skalet.app/skalet/internal/ws"
)

// echo takes a WebSocket over and answers each message with itself, on a goroutine of its own, as Spaces does: the
// handler returns, and the connection outlives the request.
func echo(w http.ResponseWriter, r *http.Request) {
	conn, err := ws.Accept(w, r, "", 1<<16)
	if err != nil {
		http.Error(w, "no", http.StatusBadRequest)
		return
	}
	ctx := context.WithoutCancel(r.Context()) // the connection outlives its request
	go func() {
		for {
			kind, data, err := conn.Read(ctx)
			if err != nil {
				conn.CloseNow()
				return
			}
			if kind == 1 {
				_ = conn.Write(data, time.Now().Add(time.Second))
			}
		}
	}()
}

// The front's own WebSockets (Spaces') and those it passes on to the app are both its connections: closing the front,
// as turning the LAN off closes a lan front, ends them, and nothing more passes either way.
func TestClosingAFrontEndsEveryWebSocketItCarries(t *testing.T) {
	backend := http.HandlerFunc(echo) // the app's own WebSocket, passed on by the proxy
	f := open(t, backend)
	f.o.Spaces = http.HandlerFunc(echo) // Spaces', which the front answers itself
	base := "ws://127.0.0.1:" + strconv.Itoa(f.Port)
	for _, path := range []string{"/.skalet/spaces", "/socket"} {
		conn, err := ws.Dial(context.Background(), base+path, "", nil, 1<<16)
		if err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		t.Cleanup(conn.CloseNow)
		if err := conn.Write([]byte("hello"), time.Now().Add(time.Second)); err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		_, data, err := conn.Read(ctx)
		cancel()
		if err != nil || string(data) != "hello" {
			t.Fatalf("%s before closing: %q %v", path, data, err)
		}
		f.Close(context.Background())
		ctx, cancel = context.WithTimeout(context.Background(), 5*time.Second)
		_, data, err = conn.Read(ctx) // the front's closing ends the connection at once: no message, and no wait
		ended := ctx.Err() == nil
		cancel()
		if err == nil || !ended {
			t.Fatalf("%s: still connected after the front closed (read %q, %v)", path, data, err)
		}
		_ = conn.Write([]byte("again"), time.Now().Add(time.Second))
		ctx, cancel = context.WithTimeout(context.Background(), time.Second)
		_, data, err = conn.Read(ctx)
		cancel()
		if err == nil {
			t.Fatalf("%s: a message still passed after the front closed: %q", path, data)
		}
		f = open(t, backend) // the next path on a front of its own
		f.o.Spaces = http.HandlerFunc(echo)
		base = "ws://127.0.0.1:" + strconv.Itoa(f.Port)
	}
}

// A front closed is a port free: the LAN turned off and on again at once opens the same port, which a listener left
// for the server's goroutine to close (one Shutdown ran before it served) would still hold.
func TestAFrontClosedAtOnceFreesItsPort(t *testing.T) {
	f := open(t, http.NotFoundHandler())
	port := f.Port
	f.Close(context.Background())
	o := Options{Name: func() string { return "skalet-test" }, Hosts: func() []string { return nil }}
	for round := range 200 {
		again, err := Open(context.Background(), "test", "main", "owner", port, &service{}, o)
		if err != nil {
			t.Fatalf("round %d: the port of a front just closed isn't free: %v", round, err)
		}
		again.Close(context.Background())
	}
}
