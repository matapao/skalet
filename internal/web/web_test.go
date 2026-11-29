package web

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

func request(method, target string, header map[string]string) *http.Request {
	r := httptest.NewRequestWithContext(context.Background(), method, target, strings.NewReader("{}"))
	for name, value := range header {
		if name == "Host" {
			r.Host = value
			continue
		}
		r.Header.Set(name, value)
	}
	return r
}

func TestCheckHostStopsDNSRebinding(t *testing.T) {
	hosts := []string{"127.0.0.1", "localhost"}
	for host, ok := range map[string]bool{
		"127.0.0.1:4100": true, "localhost:4100": true, "LOCALHOST:4100": true,
		"evil.example:4100": false, "127.0.0.1:4101": false, "127.0.0.1": false,
	} {
		err := CheckHost(request("GET", "/", map[string]string{"Host": host}), 4100, hosts)
		if (err == nil) != ok {
			t.Errorf("%s: ok %v, got %v", host, ok, err)
		}
	}
	if CheckHost(request("GET", "/", map[string]string{"Host": "skalet.local"}), 80, []string{"skalet.local"}) != nil {
		t.Error("port 80 without the port in Host was refused")
	}
}

func TestCheckOrigin(t *testing.T) {
	own := map[string]string{"Host": "127.0.0.1:4100", "Origin": "http://127.0.0.1:4100"}
	if err := CheckOrigin(request("POST", "/api", own), true); err != nil {
		t.Error(err)
	}
	other := map[string]string{"Host": "127.0.0.1:4100", "Origin": "http://127.0.0.1:4110"}
	if CheckOrigin(request("POST", "/api", other), false) == nil {
		t.Error("another origin passed")
	}
	cli := map[string]string{"Host": "127.0.0.1:4100"}
	if err := CheckOrigin(request("POST", "/api", cli), false); err != nil {
		t.Error("a local program without an Origin was refused:", err)
	}
	browser := map[string]string{"Host": "127.0.0.1:4100", "Sec-Fetch-Mode": "cors"}
	if CheckOrigin(request("POST", "/api", browser), false) == nil {
		t.Error("a browser's POST without an Origin passed")
	}
	if CheckOrigin(request("GET", "/", cli), true) == nil {
		t.Error("requireClient let a request without an Origin through")
	}
}

func TestCrossOriginWrites(t *testing.T) {
	cases := []struct {
		method string
		header map[string]string
		cross  bool
	}{
		{"GET", map[string]string{"Origin": "http://127.0.0.1:4111"}, false},
		{"POST", map[string]string{"Origin": "http://127.0.0.1:4110"}, false},
		{"POST", map[string]string{"Origin": "http://127.0.0.1:4111"}, true},
		{"PUT", map[string]string{"Origin": "null"}, true},
		{"DELETE", map[string]string{"Sec-Fetch-Site": "same-site"}, true},
		{"POST", map[string]string{"Sec-Fetch-Site": "same-origin"}, false},
		{"POST", map[string]string{}, false},
		{"GET", map[string]string{"Connection": "Upgrade", "Upgrade": "websocket", "Origin": "http://127.0.0.1:4111"}, true},
		{"GET", map[string]string{"Connection": "keep-alive, Upgrade", "Upgrade": "websocket", "Origin": "http://127.0.0.1:4110"}, false},
	}
	for _, c := range cases {
		c.header["Host"] = "127.0.0.1:4110"
		if got := CrossOriginWrite(request(c.method, "/x", c.header)); got != c.cross {
			t.Errorf("%s %v: got %v", c.method, c.header, got)
		}
	}
}

func TestPrivateAddresses(t *testing.T) {
	for remote, private := range map[string]bool{
		"127.0.0.1:5": true, "[::1]:5": true, "10.1.2.3:5": true, "172.20.0.1:5": true, "192.168.1.9:5": true,
		"169.254.0.7:5": true, "[fd00::1]:5": true, "[fe80::1]:5": true, "[::ffff:192.168.1.9]:5": true,
		"8.8.8.8:5": false, "172.32.0.1:5": false, "[2001:db8::1]:5": false, "garbage": false,
	} {
		if got := Private(remote); got != private {
			t.Errorf("%s: got %v", remote, got)
		}
	}
}

func TestReplyErrorHidesUnknownCauses(t *testing.T) {
	recorder := httptest.NewRecorder()
	ReplyError(recorder, Fail(http.StatusConflict, "Taken."))
	if recorder.Code != http.StatusConflict || !strings.Contains(recorder.Body.String(), "Taken.") {
		t.Fatal(recorder.Code, recorder.Body.String())
	}
	recorder = httptest.NewRecorder()
	ReplyError(recorder, context.DeadlineExceeded)
	if recorder.Code != http.StatusInternalServerError || strings.Contains(recorder.Body.String(), "deadline") {
		t.Fatal(recorder.Body.String())
	}
}

func TestReadJSON(t *testing.T) {
	r := request("POST", "/", map[string]string{"Content-Type": "application/json"})
	if data, err := ReadJSON(r, 10); err != nil || string(data) != "{}" {
		t.Fatal(string(data), err)
	}
	if _, err := ReadJSON(request("POST", "/", map[string]string{"Content-Type": "text/plain"}), 10); err == nil {
		t.Fatal("text/plain was read as JSON")
	}
	big := httptest.NewRequestWithContext(context.Background(), "POST", "/", strings.NewReader(strings.Repeat("x", 20)))
	big.Header.Set("Content-Type", "application/json")
	big.ContentLength = -1
	if _, err := ReadJSON(big, 10); err == nil {
		t.Fatal("a body over the limit was read")
	}
}

func TestLimitRefusesConnectionsOverTheCap(t *testing.T) {
	socket, port, err := Listen(context.Background(), "127.0.0.1", 0)
	if err != nil {
		t.Fatal(err)
	}
	limited := Limit(socket, 1)
	defer func() { _ = limited.Close() }()
	go func() {
		for {
			conn, err := limited.Accept()
			if err != nil {
				return
			}
			_ = conn // held open: the one slot stays taken
		}
	}()
	address := net.JoinHostPort("127.0.0.1", strconv.Itoa(port))
	first, err := (&net.Dialer{}).DialContext(context.Background(), "tcp", address)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = first.Close() }()
	second, err := (&net.Dialer{}).DialContext(context.Background(), "tcp", address)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = second.Close() }()
	_ = second.SetReadDeadline(time.Now().Add(2 * time.Second))
	if _, err := second.Read(make([]byte, 1)); err == nil {
		t.Fatal("the second connection was served")
	}
}
