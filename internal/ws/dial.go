package ws

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/sha1" // #nosec G505 -- RFC 6455 mandates SHA-1 for Sec-WebSocket-Accept; it is not used for security.
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Dial opens a WebSocket to a plain (ws scheme) address, offering protocols in order, sending origin ("" sends none)
// and any more headers on the handshake, as a proxy in front of Skalet adds its own. It is the client side, which
// Skalet itself never opens: the tests of the packages that serve WebSockets (Spaces, the fronts) reach them with it.
// It lives here, not in a _test.go file, as those packages' tests share it and only this package can make a client's
// Conn (it masks what it sends). Plain ws only, as Skalet's fronts speak it.
func Dial(ctx context.Context, address, origin string, protocols []string, readLimit int64, header http.Header) (*Conn, error) {
	target, err := url.Parse(address)
	if err != nil || target.Scheme != "ws" {
		// nosemgrep: javascript.lang.security.detect-insecure-websocket.detect-insecure-websocket -- Skalet's fronts speak plain HTTP on loopback and the LAN; this client speaks to them
		return nil, errors.New("dial a ws:// address")
	}
	conn, err := (&net.Dialer{Timeout: 5 * time.Second}).DialContext(ctx, "tcp", target.Host)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, 16)
	_, _ = rand.Read(nonce)
	key := base64.StdEncoding.EncodeToString(nonce)
	path := target.RequestURI()
	var request strings.Builder
	request.WriteString("GET " + path + " HTTP/1.1\r\nHost: " + target.Host + "\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n" +
		"Sec-WebSocket-Version: 13\r\nSec-WebSocket-Key: " + key + "\r\n")
	if origin != "" {
		request.WriteString("Origin: " + origin + "\r\n")
	}
	if len(protocols) > 0 {
		request.WriteString("Sec-WebSocket-Protocol: " + strings.Join(protocols, ", ") + "\r\n")
	}
	for name, values := range header {
		for _, value := range values {
			request.WriteString(name + ": " + strings.NewReplacer("\r", "", "\n", "").Replace(value) + "\r\n")
		}
	}
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	if _, err := conn.Write([]byte(request.String() + "\r\n")); err != nil {
		_ = conn.Close()
		return nil, err
	}
	reader := bufio.NewReader(conn)
	response, err := http.ReadResponse(reader, &http.Request{Method: http.MethodGet})
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	_ = response.Body.Close()
	// nosemgrep: go.lang.security.audit.crypto.use_of_weak_crypto.use-of-sha1
	sum := sha1.Sum([]byte(key + websocketGUID)) // #nosec G401 -- required by RFC 6455
	if response.StatusCode != http.StatusSwitchingProtocols ||
		response.Header.Get("Sec-WebSocket-Accept") != base64.StdEncoding.EncodeToString(sum[:]) {
		_ = conn.Close()
		return nil, fmt.Errorf("the server refused the WebSocket: %d", response.StatusCode)
	}
	_ = conn.SetDeadline(time.Time{})
	return newConn(conn, reader, readLimit, response.Header.Get("Sec-WebSocket-Protocol"), true), nil
}
