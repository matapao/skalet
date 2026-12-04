package appdoor

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"unicode/utf8"
)

// Payload preserves opaque bytes and keeps ordinary UTF-8 legible in the owner's preview.
type Payload struct {
	Encoding string `json:"encoding"`
	Value    string `json:"value"`
}

func Pack(data []byte) Payload {
	if utf8.Valid(data) {
		return Payload{"utf8", string(data)}
	}
	return Payload{"base64", base64.StdEncoding.EncodeToString(data)}
}
func (p Payload) Bytes() ([]byte, error) {
	switch p.Encoding {
	case "utf8":
		return []byte(p.Value), nil
	case "base64":
		return base64.StdEncoding.DecodeString(p.Value)
	}
	return nil, errors.New("unknown packet encoding")
}

// Packet contains the application-level bytes of one HTTP crossing. Transport credentials are added by the gateway.
type Packet struct {
	Method  string      `json:"method,omitempty"`
	URL     string      `json:"url,omitempty"`
	Status  int         `json:"status,omitempty"`
	Headers http.Header `json:"headers,omitempty"`
	Body    Payload     `json:"body"`
}

func (g *Gate) Packet(ctx context.Context, r Route, p Packet) (Packet, error) {
	body, err := json.Marshal(p)
	if err != nil {
		return Packet{}, err
	}
	approved, err := g.Pass(ctx, r, body)
	if err != nil {
		return Packet{}, err
	}
	var got Packet
	err = json.Unmarshal(approved, &got)
	return got, err
}

// ReadPacket reads what a Door carries in one transfer, MaxPacket at most: more is ErrLarge.
func ReadPacket(r io.Reader) ([]byte, error) {
	if r == nil {
		return nil, nil
	}
	data, err := io.ReadAll(io.LimitReader(r, MaxPacket+1))
	if len(data) > MaxPacket {
		return nil, ErrLarge
	}
	return data, err
}

func appHeaders(h http.Header) http.Header {
	result := h.Clone()
	for name := range strings.SplitSeq(result.Get("Connection"), ",") {
		result.Del(strings.TrimSpace(name))
	}
	for k := range result {
		if strings.HasPrefix(strings.ToLower(k), "x-skalet-") {
			delete(result, k)
		}
	}
	for _, k := range []string{"Connection", "Proxy-Connection", "Proxy-Authorization", "Upgrade", "Transfer-Encoding", "TE", "Trailer", "Keep-Alive", "Content-Length"} {
		result.Del(k)
	}
	return result
}

type capture struct {
	header    http.Header
	committed http.Header
	status    int
	body      bytes.Buffer
	err       error
	stop      context.CancelFunc
}

func (c *capture) Header() http.Header { return c.header }
func (c *capture) WriteHeader(code int) {
	if c.status != 0 {
		return
	}
	c.status = code
	c.committed = c.header.Clone()
	if code < 200 || strings.HasPrefix(strings.ToLower(c.header.Get("Content-Type")), "text/event-stream") || c.header.Get("Trailer") != "" {
		c.err = ErrUnavailable
		c.stop()
	}
}
func (c *capture) Write(b []byte) (int, error) {
	if c.status == 0 {
		c.WriteHeader(http.StatusOK)
	}
	if c.body.Len()+len(b) > MaxPacket {
		c.err = ErrLarge
		c.stop()
	}
	if c.err != nil {
		return 0, c.err
	}
	return c.body.Write(b)
}

// ReverseProxy aborts its handler when a bounded writer stops a streaming response.
func serveCaptured(next http.Handler, out *capture, req *http.Request) {
	defer func() {
		if p := recover(); p != nil {
			if e, ok := p.(error); !ok || !errors.Is(e, http.ErrAbortHandler) {
				panic(p)
			}
			out.err = ErrUnavailable
		}
	}()
	next.ServeHTTP(out, req)
}

// HTTP holds an external request before the app handler, then holds its response before the caller.
// Duplex streams need a reviewed message transport. A raw upgrade never enters an opted-in app.
func (g *Gate) HTTP(app, listener string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodConnect || r.Header.Get("Upgrade") != "" || r.URL.IsAbs() || len(r.Trailer) > 0 {
			http.Error(w, "The Door accepts bounded HTTP messages.", http.StatusBadRequest)
			return
		}
		body, err := ReadPacket(r.Body)
		if err != nil {
			http.Error(w, "The Door could not read this request.", http.StatusRequestEntityTooLarge)
			return
		}
		route := Route{App: app, Peer: listener, Operation: r.Method, Direction: In, Exchange: ID()}
		in, err := g.Packet(r.Context(), route, Packet{Method: r.Method, URL: r.URL.RequestURI(), Headers: appHeaders(r.Header), Body: Pack(body)})
		if err != nil {
			http.Error(w, "The Door did not admit the request.", http.StatusForbidden)
			return
		}
		data, err := in.Body.Bytes()
		if err != nil {
			http.Error(w, "Invalid packet.", http.StatusBadRequest)
			return
		}
		ctx, stop := context.WithCancel(r.Context())
		defer stop()
		req := r.Clone(ctx)
		req.Header = in.Headers
		req.Body = io.NopCloser(bytes.NewReader(data))
		req.ContentLength = int64(len(data))
		out := &capture{header: make(http.Header), stop: stop}
		serveCaptured(next, out, req)
		if out.status == 0 {
			out.WriteHeader(http.StatusOK)
		}
		if out.err != nil {
			http.Error(w, "The Door could not admit this response.", http.StatusBadGateway)
			return
		}
		route.Direction = Out
		reply, err := g.Packet(r.Context(), route, Packet{Status: out.status, Headers: appHeaders(out.committed), Body: Pack(out.body.Bytes())})
		if err != nil {
			http.Error(w, "The Door did not release the response.", http.StatusForbidden)
			return
		}
		data, err = reply.Body.Bytes()
		if err != nil {
			http.Error(w, "Invalid packet.", http.StatusBadGateway)
			return
		}
		for k, vs := range reply.Headers {
			for _, v := range vs {
				w.Header().Add(k, v)
			}
		}
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(reply.Status)
		_, _ = w.Write(data) // #nosec G705 -- approved application response served on the application's own origin
	})
}
