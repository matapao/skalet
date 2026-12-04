package web

import (
	"context"
	"errors"
	"net"
	"strconv"
	"sync"
)

// EveryInterface binds a listener to the whole network: IPv6 and IPv4 together, or IPv4 alone where there is no IPv6.
const EveryInterface = "::"

// Listen binds bind:port and returns the port it got. An IPv4 bind is tcp4 only: a 0.0.0.0 bind must not also take
// IPv6 clients. The context covers only the bind.
func Listen(ctx context.Context, bind string, port int) (net.Listener, int, error) {
	network := "tcp4"
	if bind == EveryInterface {
		network = "tcp"
	}
	socket, err := (&net.ListenConfig{}).Listen(ctx, network, net.JoinHostPort(bind, strconv.Itoa(port)))
	if err != nil && bind == EveryInterface {
		socket, err = (&net.ListenConfig{}).Listen(ctx, "tcp4", net.JoinHostPort("0.0.0.0", strconv.Itoa(port)))
	}
	if err != nil {
		return nil, 0, err
	}
	address, ok := socket.Addr().(*net.TCPAddr)
	if !ok {
		_ = socket.Close()
		return nil, 0, errors.New("the listener has no TCP address")
	}
	return socket, address.Port, nil
}

// Limit caps a listener's open connections at n, closing the rest at once rather than queueing them.
func Limit(l net.Listener, n int) net.Listener { return &limitListener{l, make(chan struct{}, n)} }

type limitListener struct {
	net.Listener
	slots chan struct{}
}

type limitedConn struct {
	net.Conn
	release func()
}

func (l *limitListener) Accept() (net.Conn, error) {
	for {
		conn, err := l.Listener.Accept()
		if err != nil {
			return nil, err
		}
		select {
		case l.slots <- struct{}{}:
			var once sync.Once
			return &limitedConn{conn, func() { once.Do(func() { <-l.slots }) }}, nil
		default:
			_ = conn.Close()
		}
	}
}

func (c *limitedConn) Close() error {
	err := c.Conn.Close()
	c.release()
	return err
}
