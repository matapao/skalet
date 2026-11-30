package web

import (
	"net"
	"sync"
)

// Tracked is a listener that keeps every connection it accepted until it closes, so a server can close them all when
// it stops: http.Server's Shutdown and Close never close a connection a handler took over (a WebSocket, its own or
// one a proxy passes on), which would outlive the server otherwise.
type Tracked struct {
	net.Listener
	mu     sync.Mutex
	open   map[*trackedConn]struct{}
	closed bool
}

// Track keeps l's connections.
func Track(l net.Listener) *Tracked {
	return &Tracked{Listener: l, open: map[*trackedConn]struct{}{}}
}

type trackedConn struct {
	net.Conn
	once sync.Once
	set  *Tracked
}

// Close closes the connection and forgets it.
func (c *trackedConn) Close() error {
	c.once.Do(func() { c.set.forget(c) })
	return c.Conn.Close()
}

// Accept accepts a connection and keeps it; after CloseAll, every connection is closed as it comes.
func (t *Tracked) Accept() (net.Conn, error) {
	for {
		conn, err := t.Listener.Accept()
		if err != nil {
			return nil, err
		}
		c := &trackedConn{Conn: conn, set: t}
		t.mu.Lock()
		closed := t.closed
		if !closed {
			t.open[c] = struct{}{}
		}
		t.mu.Unlock()
		if !closed {
			return c, nil
		}
		_ = conn.Close()
	}
}

func (t *Tracked) forget(c *trackedConn) {
	t.mu.Lock()
	delete(t.open, c)
	t.mu.Unlock()
}

// CloseAll closes every connection still open, those a handler took over among them, and every one accepted after.
func (t *Tracked) CloseAll() {
	t.mu.Lock()
	t.closed = true
	open := t.open
	t.open = map[*trackedConn]struct{}{}
	t.mu.Unlock()
	for c := range open {
		_ = c.Conn.Close()
	}
}
