package server

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"time"

	"skalet.app/skalet/internal/jsonrpc"
	"skalet.app/skalet/internal/web"
)

// What a turn's agent hears while it waits, besides the answers: that a call it asked progress for is still going,
// that what it may call has changed, and that a call it gave up on has stopped. Streamable HTTP as MCP has it up to
// 2025-11-25: an answer may come as an event stream, and a GET opens one for what the server says unasked.
var (
	// progressEvery is how often a call that asked for progress hears that it's still going. A page answering a
	// function, an owner deciding a held call or a node's agent answering an ask can take minutes; a client that
	// resets its time limit on progress, as the MCP SDKs offer, keeps waiting, and one that doesn't is no worse off.
	progressEvery = 15 * time.Second
	// listEvery is how often an open stream looks whether what its agent may call has changed: the owner turning a
	// connection's tool off, or an app's tools changing, ends what a turn may call within this.
	listEvery = 5 * time.Second
	// keepAliveEvery keeps a quiet stream from looking dead to whatever holds it open: well inside the 30 s a
	// turn's gateway lets a connection idle.
	keepAliveEvery = 25 * time.Second
)

const (
	// mostStreams is how many GET streams one turn holds open: a runtime opens one, and the rest leave room for it to
	// open the next before the last is seen gone.
	mostStreams = 4
	// mostCalls is how many of one turn's requests may be under way at once: runtimes call a handful in parallel, and
	// this bounds what a turn keeps to cancel them.
	mostCalls = 64
)

// menu is what the turn's agent may call now, as tools/list gives it.
func (o *ownerTools) menu(access *turnAccess) []map[string]any {
	list := o.turnList(access.app, access)
	if access.graph != nil {
		list = access.graph.Menu(list)
	}
	return list
}

// menuSum stands for the menu, in whatever order its tools come.
func (o *ownerTools) menuSum(access *turnAccess) [sha256.Size]byte {
	specs := []string{}
	for _, spec := range o.menu(access) {
		data, _ := json.Marshal(spec)
		specs = append(specs, string(data))
	}
	slices.Sort(specs)
	return sha256.Sum256([]byte(strings.Join(specs, "\n")))
}

// reply is one request's answer.
func (o *ownerTools) reply(ctx context.Context, turn string, access *turnAccess, m *jsonrpc.Message) []byte {
	result, failure := o.call(ctx, turn, access, m)
	if failure != nil {
		return jsonrpc.Failure(m.ID, failure)
	}
	return jsonrpc.Result(m.ID, result)
}

// answer replies to one request: as JSON, or, when it asked for progress and takes an event stream, as one that says
// every progressEvery that it's still going, then answers.
func (o *ownerTools) answer(ctx context.Context, w http.ResponseWriter, r *http.Request, turn string, access *turnAccess, m *jsonrpc.Message) {
	token := progressToken(m.Params)
	flusher, ok := w.(http.Flusher)
	if token == nil || !ok || !accepts(r, "text/event-stream") {
		ownerReply(w, o.reply(ctx, turn, access, m))
		return
	}
	answered := make(chan []byte, 1)
	go func() { answered <- o.reply(ctx, turn, access, m) }()
	startEvents(w, flusher)
	tick := time.NewTicker(progressEvery)
	defer tick.Stop()
	for progress := 1; ; progress++ {
		select {
		case reply := <-answered:
			sendEvent(w, flusher, reply)
			return
		case <-tick.C:
			sendEvent(w, flusher, jsonrpc.Notification("notifications/progress", map[string]any{"progressToken": token, "progress": progress}))
		}
	}
}

// progressToken is the token a request gives in its _meta for progress about it, if it gives a string or a number.
func progressToken(params json.RawMessage) json.RawMessage {
	var p struct {
		Meta struct {
			ProgressToken json.RawMessage `json:"progressToken"`
		} `json:"_meta"`
	}
	if json.Unmarshal(params, &p) != nil {
		return nil
	}
	var token any
	if json.Unmarshal(p.Meta.ProgressToken, &token) != nil {
		return nil
	}
	switch token.(type) {
	case string, float64:
		return p.Meta.ProgressToken
	}
	return nil
}

// accepts says whether a request takes a media type.
func accepts(r *http.Request, media string) bool {
	for part := range strings.SplitSeq(r.Header.Get("Accept"), ",") {
		if strings.EqualFold(strings.TrimSpace(strings.SplitN(part, ";", 2)[0]), media) {
			return true
		}
	}
	return false
}

// sendEvent writes one message to an event stream and sends it on.
func sendEvent(w http.ResponseWriter, flusher http.Flusher, message []byte) {
	// nosemgrep: go.lang.security.audit.xss.no-direct-write-to-responsewriter.no-direct-write-to-responsewriter -- server-sent events, text/event-stream, never HTML
	_, _ = w.Write(append(append([]byte("event: message\ndata: "), message...), '\n', '\n'))
	flusher.Flush()
}

// startEvents begins an event stream.
func startEvents(w http.ResponseWriter, flusher http.Flusher) {
	w.Header().Set("content-type", "text/event-stream")
	w.Header().Set("cache-control", "no-store")
	w.WriteHeader(http.StatusOK)
	flusher.Flush()
}

// requestKey is a request's id as one string, however its JSON was spaced.
func requestKey(id json.RawMessage) string {
	var compact bytes.Buffer
	if json.Compact(&compact, id) != nil {
		return string(id)
	}
	return compact.String()
}

// underWay keeps a request's cancel until it's answered, so a notifications/cancelled naming it stops it; false when
// the turn has as many under way as it may.
func (o *ownerTools) underWay(access *turnAccess, id json.RawMessage, cancel context.CancelFunc) (func(), bool) {
	key := requestKey(id)
	o.mu.Lock()
	defer o.mu.Unlock()
	if access.calls == nil {
		access.calls = map[string]context.CancelFunc{}
	}
	if len(access.calls) >= mostCalls {
		return nil, false
	}
	if access.calls[key] != nil { // an id already under way stays the one a cancel names
		return func() {}, true
	}
	access.calls[key] = cancel
	return func() {
		o.mu.Lock()
		defer o.mu.Unlock()
		delete(access.calls, key)
	}, true
}

// cancelled stops the request a notifications/cancelled names, if it's under way.
func (o *ownerTools) cancelled(access *turnAccess, params json.RawMessage) {
	var p struct {
		RequestID json.RawMessage `json:"requestId"`
	}
	if json.Unmarshal(params, &p) != nil || len(p.RequestID) == 0 {
		return
	}
	o.mu.Lock()
	cancel := access.calls[requestKey(p.RequestID)]
	o.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// listen holds a GET stream open for the turn's agent until its turn ends, and says on it when what it may call has
// changed.
func (o *ownerTools) listen(w http.ResponseWriter, r *http.Request, access *turnAccess) {
	flusher, ok := w.(http.Flusher)
	if !ok || !accepts(r, "text/event-stream") {
		w.Header().Set("allow", "GET, POST")
		web.ReplyError(w, web.Fail(http.StatusNotAcceptable, "GET here takes text/event-stream."))
		return
	}
	o.mu.Lock()
	open := access.streams < mostStreams
	if open {
		access.streams++
	}
	o.mu.Unlock()
	if !open {
		web.ReplyError(w, web.Fail(http.StatusTooManyRequests, "This turn has as many streams open as it may."))
		return
	}
	defer func() {
		o.mu.Lock()
		access.streams--
		o.mu.Unlock()
	}()
	var ended <-chan struct{}
	if access.life != nil {
		ended = access.life.Done()
	}
	last := o.menuSum(access)
	startEvents(w, flusher)
	look, keep := time.NewTicker(listEvery), time.NewTicker(keepAliveEvery)
	defer look.Stop()
	defer keep.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-ended:
			return
		case <-keep.C:
			// nosemgrep: go.lang.security.audit.xss.no-direct-write-to-responsewriter.no-direct-write-to-responsewriter -- an event stream's comment line, never HTML
			_, _ = w.Write([]byte(": still here\n\n"))
			flusher.Flush()
		case <-look.C:
			if now := o.menuSum(access); now != last {
				last = now
				sendEvent(w, flusher, jsonrpc.Notification("notifications/tools/list_changed", map[string]any{}))
			}
		}
	}
}
