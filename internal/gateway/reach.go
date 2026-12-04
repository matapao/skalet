package gateway

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"syscall"
	"time"
)

// An app's connection reaches the internet alone. The owner's reach this computer's loopback too (fixed): an MCP server
// they run themselves. Through an app's, Skalet would otherwise reach for the app whatever listens on this computer or
// its network, which the app's page can't read. Each address an app's request dials is checked after DNS, so a name
// that resolves to this computer is refused as well, with no proxy between, and its connections are its own, never one
// dialled for the owner.

var errNotPublic = errors.New("an app's connection reaches only addresses on the internet, not this computer or its network")

type reachKey struct{}

// forApp marks ctx's requests as those of a connection of app's; the owner's ("") stay as they are.
func forApp(ctx context.Context, app string) context.Context {
	if app == "" {
		return ctx
	}
	return context.WithValue(ctx, reachKey{}, app)
}

// reachOf marks ctx's requests as connection id's owner's. The caller doesn't hold s.mu.
func (s *Store) reachOf(ctx context.Context, id string) context.Context {
	s.mu.Lock()
	app := s.records[id].App
	s.mu.Unlock()
	return forApp(ctx, app)
}

var (
	ownerReach = defaultTransport()
	appReach   = func() *http.Transport {
		t := defaultTransport()
		t.Proxy = nil // the address dialled is the one checked
		t.DialContext = (&net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second, Control: public}).DialContext
		return t
	}()
)

// defaultTransport is a transport of its own, as Go's default is: its proxies, timeouts and pool sizes.
func defaultTransport() *http.Transport {
	if t, ok := http.DefaultTransport.(*http.Transport); ok {
		return t.Clone()
	}
	return &http.Transport{Proxy: http.ProxyFromEnvironment}
}

// public refuses to dial an address on this computer or a private network.
func public(_, address string, _ syscall.RawConn) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return errNotPublic
	}
	ip, err := netip.ParseAddr(host)
	if err != nil {
		return errNotPublic
	}
	if ip = ip.Unmap(); ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsMulticast() || ip.IsUnspecified() {
		return errNotPublic
	}
	return nil
}

// appAddress says whether an app's connection may have address: HTTPS, to a name not this computer's, or an address on
// the internet. A name that resolves to this computer passes here, and its dial is refused (public).
func appAddress(address string) bool {
	u := fixed(address)
	if u == nil || u.Scheme != "https" {
		return false
	}
	host := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return false
	}
	if ip, err := netip.ParseAddr(host); err == nil {
		return public("tcp", net.JoinHostPort(ip.String(), "443"), nil) == nil
	}
	return true
}

// reach sends a request of an app's connection on appReach, and every other on ownerReach.
type reach struct{}

func (reach) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.Context().Value(reachKey{}) != nil {
		return appReach.RoundTrip(r)
	}
	return ownerReach.RoundTrip(r)
}
