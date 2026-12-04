package server

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"

	"skalet.app/skalet/internal/appdoor"
	"skalet.app/skalet/internal/apps"
	"skalet.app/skalet/internal/resource"
	"skalet.app/skalet/internal/web"
)

// appResourceFor answers an app's own resource request, from its page, whose owner front proved the owner and chose
// the app (browserAPI).
func (s *Server) appResourceFor(w http.ResponseWriter, r *http.Request, a *apps.App) {
	w.Header().Set("Cache-Control", "no-store")
	app := a.ID()
	set := &s.resources
	if r.Method == "GET" {
		web.Reply(w, 200, map[string]any{"resources": set.list(a)})
		return
	}
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	q, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		http.Error(w, "Invalid resource query", http.StatusBadRequest)
		return
	}
	set.mu.Lock()
	g := set.grants[resourceID{app, q.Get("name")}]
	set.mu.Unlock()
	if g == nil || g.app != a {
		http.Error(w, "Resource has no owner grant", http.StatusForbidden)
		return
	}
	free, ok := set.slot(app)
	if !ok {
		http.Error(w, "Gateway is busy", http.StatusTooManyRequests)
		return
	}
	defer free()

	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	stop := context.AfterFunc(g.life, cancel) //nolint:contextcheck // Revocation must cancel the request context too.
	defer stop()
	if g.life.Err() != nil {
		http.Error(w, "Grant expired", http.StatusForbidden)
		return
	}
	packet, dest, err := g.packet(r, q)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	crossing := appdoor.Route{App: app, Peer: g.name, Operation: q.Get("op"), Direction: appdoor.Out, Exchange: appdoor.ID()}
	packet, err = s.modelPacket(ctx, a.Manifest.Door, crossing, packet)
	if err != nil {
		http.Error(w, "Transfer declined", http.StatusForbidden)
		return
	}
	reply, err := g.send(ctx, dest, packet)
	if err != nil {
		http.Error(w, "Resource unavailable", http.StatusBadGateway)
		return
	}
	crossing.Direction = appdoor.In
	reply, err = s.modelPacket(ctx, a.Manifest.Door, crossing, reply)
	if err != nil {
		http.Error(w, "Transfer declined", http.StatusForbidden)
		return
	}
	body, err := reply.Body.Bytes()
	if err != nil {
		http.Error(w, "Invalid response", http.StatusBadGateway)
		return
	}
	for k, vs := range reply.Headers {
		for _, v := range vs {
			w.Header().Add(k, v)
		}
	}
	w.Header().Set("X-Skalet-Resource-Response", "1")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(reply.Status)
	_, _ = w.Write(body)
}

func (g *resourceGrant) packet(r *http.Request, q url.Values) (p appdoor.Packet, dest string, err error) {
	p.Headers = make(http.Header)
	op := q.Get("op")
	switch {
	case g.Folder == nil && op == "fetch" && len(q) == 2:
		if r.Header.Get("X-Skalet-Upstream-URL") != g.URL || r.Header.Get("X-Skalet-Upstream-Method") != g.Method {
			return p, "", errors.New("destination differs from the owner grant")
		}
		dest, p.Method, p.URL = g.URL, g.Method, g.URL
		signature := r.Header.Get("X-Skalet-Upstream-Signature")
		if signature != "" {
			if !strings.HasPrefix(signature, "Signature ") || len(signature) > 2048 {
				return p, "", errors.New("invalid signature header")
			}
			p.Headers.Set("Authorization", signature)
		}
		if content := r.Header.Get("Content-Type"); content != "" {
			p.Headers.Set("Content-Type", content)
		}
	case g.Folder != nil && len(q) == 3 && q.Has("path"):
		writeAllowed := g.Folder.Write && (op == "write" || op == "mkdir")
		if op != "list" && op != "read" && !writeAllowed {
			return p, "", errors.New("operation outside folder grant")
		}
		dest = resource.FolderURL(g.Folder.Port, op, q.Get("path"))
		p.Method, p.URL = "POST", g.name+"?"+url.Values{"op": {op}, "path": {q.Get("path")}}.Encode()
	default:
		return p, "", errors.New("invalid resource operation")
	}
	b, e := resource.Read(r.Body)
	if e != nil || (len(b) > 0 && (p.Method == "GET" || (op != "fetch" && op != "write"))) {
		return p, "", errors.New("invalid or oversized request body")
	}
	p.Body = appdoor.Pack(b)
	return p, dest, nil
}

func (g *resourceGrant) send(ctx context.Context, dest string, p appdoor.Packet) (appdoor.Packet, error) {
	var reply appdoor.Packet
	body, err := p.Body.Bytes()
	if err != nil {
		return reply, err
	}
	req, err := http.NewRequestWithContext(ctx, p.Method, dest, bytes.NewReader(body)) // #nosec G704 -- fixed URL from the native owner grant or pinned folder broker.
	if err != nil {
		return reply, err
	}
	req.Header = p.Headers.Clone()
	if g.Folder != nil {
		req.Header.Set("Authorization", "Bearer "+g.Folder.Secret)
	}
	res, err := g.client.Do(req) // #nosec G704 -- the grant binds the transport and destination; neither transport follows redirects.
	if err != nil {
		return reply, err
	}
	defer func() { _ = res.Body.Close() }()
	b, err := resource.Read(res.Body)
	if err != nil {
		return reply, err
	}
	reply.Status = res.StatusCode
	reply.Body = appdoor.Pack(b)
	reply.Headers = make(http.Header)
	for _, k := range []string{"Content-Type", "Date", "Retry-After"} {
		if v := res.Header.Get(k); v != "" {
			reply.Headers.Set(k, v)
		}
	}
	return reply, nil
}
