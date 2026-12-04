package ws

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
)

// echo serves a WebSocket that speaks "echo.v1" and sends back what it reads.
func echo(t *testing.T, readLimit int64) string {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		protocol := ""
		if slices.Contains(Offered(r), "echo.v1") {
			protocol = "echo.v1"
		}
		conn, err := Accept(w, r, protocol, readLimit)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		defer conn.CloseNow()
		ctx := context.WithoutCancel(r.Context())
		for {
			kind, data, err := conn.Read(ctx)
			if err != nil {
				return
			}
			if kind == Binary {
				_ = conn.WriteBinary(data, time.Now().Add(time.Second))
			} else {
				_ = conn.Write(data, time.Now().Add(time.Second))
			}
		}
	}))
	t.Cleanup(server.Close)
	return "ws" + strings.TrimPrefix(server.URL, "http")
}

func TestBothWaysWithTheProtocolBothSpeak(t *testing.T) {
	address := echo(t, 1<<20)
	conn, err := Dial(context.Background(), address, "", []string{"other.v1", "echo.v1"}, 1<<20, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.CloseNow()
	if conn.Protocol != "echo.v1" {
		t.Fatalf("agreed on %q", conn.Protocol)
	}
	if err := conn.Write([]byte(`{"hello":true}`), time.Now().Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	kind, data, err := conn.Read(context.Background())
	if err != nil || kind != opText || string(data) != `{"hello":true}` {
		t.Fatal(kind, string(data), err)
	}
	big := make([]byte, 70_000) // past the 16-bit length: the 64-bit form, masked
	for i := range big {
		big[i] = byte(i)
	}
	if err := conn.WriteBinary(big, time.Now().Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	kind, data, err = conn.Read(context.Background())
	if err != nil || kind != Binary || len(data) != len(big) || data[69_999] != big[69_999] {
		t.Fatal(kind, len(data), err)
	}
	if err := conn.Close(CloseNormal, ""); err != nil {
		t.Fatal(err)
	}
}

func TestAMessageOverTheLimitClosesWith1009(t *testing.T) {
	address := echo(t, 100)
	conn, err := Dial(context.Background(), address, "", nil, 1<<20, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.CloseNow()
	if conn.Protocol != "" {
		t.Fatal(conn.Protocol)
	}
	_ = conn.Write([]byte(strings.Repeat("x", 200)), time.Now().Add(time.Second))
	if _, _, err := conn.Read(context.Background()); err == nil {
		t.Fatal("read past the limit")
	}
	if conn.PeerCloseCode() != CloseTooBig {
		t.Fatal(conn.PeerCloseCode())
	}
}

func TestARequestThatIsNotAHandshake(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, err := Accept(w, r, "", 100); errors.Is(err, ErrHandshake) {
			http.Error(w, "no", http.StatusBadRequest)
		}
	}))
	defer server.Close()
	request, err := http.NewRequestWithContext(context.Background(), http.MethodGet, server.URL, http.NoBody)
	if err != nil {
		t.Fatal(err)
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()
	if response.StatusCode != http.StatusBadRequest {
		t.Fatal(response.StatusCode)
	}
}
