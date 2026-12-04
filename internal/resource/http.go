// Package resource implements the two transports an owner can grant to an app: a shared folder and an HTTP address.
package resource

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"
)

// Limit bounds a single buffered file or enrollment response.
const Limit = 8 << 20

func Read(r io.Reader) ([]byte, error) {
	b, err := io.ReadAll(io.LimitReader(r, Limit+1))
	if len(b) > Limit {
		return nil, errors.New("resource exceeds 8 MiB")
	}
	return b, err
}

// Owners grant exact addresses, including any fixed query. The app supplies no destination.
func HTTPS(method, address string) bool {
	u, err := url.ParseRequestURI(address)
	if err != nil {
		return false
	}
	return (method == "POST" || method == "GET") && u.Scheme == "https" &&
		u.Hostname() != "" && u.User == nil && !strings.Contains(address, "#") && u.Path != ""
}

func client(t *http.Transport) *http.Client {
	return &http.Client{Transport: t, Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

func PublicClient() *http.Client {
	return client(&http.Transport{DialContext: dialPublic, DisableCompression: true, DisableKeepAlives: true})
}

func dialPublic(ctx context.Context, network, addr string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if err != nil {
		return nil, err
	}
	var dial net.Dialer
	for _, ip := range ips {
		ip = ip.Unmap()
		if !ip.IsGlobalUnicast() || ip.IsPrivate() || netip.MustParsePrefix("100.64.0.0/10").Contains(ip) {
			continue
		}
		conn, e := dial.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
		if e == nil {
			return conn, nil
		}
	}
	return nil, errors.New("no reachable public HTTPS endpoint")
}

func FolderClient(der []byte) (*http.Client, error) {
	cert, err := x509.ParseCertificate(der)
	if err != nil || cert.IsCA || cert.VerifyHostname("127.0.0.1") != nil {
		return nil, errors.New("invalid folder broker certificate")
	}
	roots := x509.NewCertPool()
	roots.AddCert(cert)
	return client(&http.Transport{DisableKeepAlives: true, TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS13, RootCAs: roots}}), nil
}
