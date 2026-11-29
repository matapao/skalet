package front

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

// service is a target whose backend is an httptest server.
type service struct{ backend *httptest.Server }

func (s *service) Static() string { return "" }
func (s *service) Backend(context.Context, string) (string, string, error) {
	return strings.TrimPrefix(s.backend.URL, "http://"), "the-token", nil
}
func (s *service) Info(string, string) any { return map[string]string{"id": "test"} }

// Format and MCP: the test app has one payload format, note, and its MCP server on main (front_published_test.go).
func (s *service) Format(name string) ([]byte, error) {
	if name == "note" {
		return []byte(noteFormat), nil
	}
	return nil, fs.ErrNotExist
}
func (s *service) MCP(listener, host string) string {
	if listener == "main" {
		return "http://" + host + "/mcp"
	}
	return ""
}

func open(t *testing.T, handler http.Handler) *Front {
	t.Helper()
	backend := httptest.NewServer(handler)
	t.Cleanup(backend.Close)
	f, err := Open(context.Background(), "test", "main", "owner", 0, &service{backend},
		Options{Name: func() string { return "skalet-test" }, Hosts: func() []string { return nil }})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.Close(context.Background()) })
	return f
}

func get(t *testing.T, f *Front, path string, header map[string]string) (int, string) {
	t.Helper()
	request, err := http.NewRequestWithContext(context.Background(), "GET", "http://127.0.0.1:"+strconv.Itoa(f.Port)+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	for name, value := range header {
		request.Header.Set(name, value)
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = response.Body.Close() }()
	body, _ := io.ReadAll(response.Body)
	return response.StatusCode, string(body)
}

func TestTheProxySetsItsOwnForwardingHeaders(t *testing.T) {
	var service string
	f := open(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		service = r.Host
		if r.URL.Path == "/away" {
			http.Redirect(w, r, "http://"+r.Host+"/there", http.StatusFound) // #nosec G710 -- the test's backend, to its own address
			return
		}
		_, port, _ := net.SplitHostPort(r.Host)
		w.Header().Set("content-security-policy", "connect-src ws://localhost:"+port+" ws://"+r.Host+" ws://127.0.0.1:"+port+"1")
		// #nosec G705 -- the test's own backend echoes what it got
		_, _ = fmt.Fprintf(w, "%s|%s|%s|%s|%s|%s|%s|%s", r.Host, r.Header.Get("x-skalet-proxy"), r.Header.Get("x-forwarded-for"),
			r.Header.Get("x-skalet-audience"), r.Header.Get("forwarded"), r.Header.Get("x-forwarded-host"),
			r.Header.Get("origin"), r.Header.Get("referer"))
	}))
	front := "http://127.0.0.1:" + strconv.Itoa(f.Port)
	_, body := get(t, f, "/", map[string]string{"X-Forwarded-For": "6.6.6.6", "Forwarded": "for=6.6.6.6",
		"Origin": front, "Referer": front + "/page?x=1"})
	parts := strings.Split(body, "|")
	// The service sees the request as sent to its own address, its own origin and page; the front's is forwarded.
	if len(parts) != 8 || parts[0] != service || parts[0] == "127.0.0.1:"+strconv.Itoa(f.Port) || parts[1] != "the-token" ||
		parts[2] != "127.0.0.1" || parts[3] != "owner" || strings.Contains(parts[4], "6.6.6.6") ||
		!strings.Contains(parts[4], `host="127.0.0.1:`+strconv.Itoa(f.Port)+`"`) || parts[5] != "127.0.0.1:"+strconv.Itoa(f.Port) ||
		parts[6] != "http://"+service || parts[7] != "http://"+service+"/page?x=1" {
		t.Fatal(body)
	}
	// Its policy names the front for the page's socket, and leaves alone what only starts like its address.
	head, err := http.NewRequestWithContext(context.Background(), "GET", front+"/", nil)
	if err != nil {
		t.Fatal(err)
	}
	answer, err := http.DefaultClient.Do(head)
	if err != nil {
		t.Fatal(err)
	}
	_ = answer.Body.Close()
	_, port, _ := net.SplitHostPort(service)
	if policy := answer.Header.Get("content-security-policy"); policy != "connect-src ws://127.0.0.1:"+strconv.Itoa(f.Port)+
		" ws://127.0.0.1:"+strconv.Itoa(f.Port)+" ws://127.0.0.1:"+port+"1" {
		t.Fatal(policy)
	}
	// A redirect to the service's own address goes to the front's.
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	request, err := http.NewRequestWithContext(context.Background(), "GET", front+"/away", nil)
	if err != nil {
		t.Fatal(err)
	}
	response, err := client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()
	if location := response.Header.Get("location"); location != front+"/there" {
		t.Fatal("the redirect went to", location)
	}
}

func TestTheProxyStreams(t *testing.T) {
	f := open(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("content-type", "text/event-stream")
		flusher, _ := w.(http.Flusher)
		for i := range 3 {
			_, _ = fmt.Fprintf(w, "data: %d\n\n", i)
			flusher.Flush()
			time.Sleep(50 * time.Millisecond)
		}
	}))
	request, err := http.NewRequestWithContext(context.Background(), "GET", "http://127.0.0.1:"+strconv.Itoa(f.Port)+"/", nil)
	if err != nil {
		t.Fatal(err)
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = response.Body.Close() }()
	first, err := bufio.NewReader(response.Body).ReadString('\n')
	if err != nil || first != "data: 0\n" {
		t.Fatalf("%q %v", first, err)
	}
}

func TestTheProxyCarriesWebSockets(t *testing.T) {
	f := open(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("upgrade") != "websocket" {
			http.Error(w, "upgrade", 400)
			return
		}
		conn, buffered, err := http.NewResponseController(w).Hijack()
		if err != nil {
			return
		}
		defer func() { _ = conn.Close() }()
		_, _ = buffered.WriteString("HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n\r\nhello")
		_ = buffered.Flush()
	}))
	conn, err := (&net.Dialer{}).DialContext(context.Background(), "tcp", "127.0.0.1:"+strconv.Itoa(f.Port))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	_, _ = fmt.Fprintf(conn, "GET / HTTP/1.1\r\nHost: 127.0.0.1:%d\r\nOrigin: http://127.0.0.1:%d\r\nConnection: Upgrade\r\n"+
		"Upgrade: websocket\r\nSec-WebSocket-Version: 13\r\nSec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==\r\n\r\n", f.Port, f.Port)
	_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	data, _ := io.ReadAll(conn)
	if !strings.HasPrefix(string(data), "HTTP/1.1 101") || !strings.HasSuffix(string(data), "hello") {
		t.Fatalf("%q", data)
	}
}

func TestAnUpgradeFromAnotherOriginIsRefused(t *testing.T) {
	f := open(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(101) }))
	status, _ := get(t, f, "/", map[string]string{"Connection": "Upgrade", "Upgrade": "websocket", "Origin": "http://127.0.0.1:1"})
	if status != 403 {
		t.Fatal(status)
	}
}
