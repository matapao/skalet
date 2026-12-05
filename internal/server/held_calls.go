package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"skalet.app/skalet/internal/apps"
	"skalet.app/skalet/internal/gateway"
	"skalet.app/skalet/internal/held"
	"skalet.app/skalet/internal/web"
)

// heldSendTime bounds an approved call's send, which goes apart from the request that approved it: the gateway
// transport's own minute, and a minute more for an app's Door to pass the reply.
const heldSendTime = 2 * time.Minute

// heldBody bounds a request that carries a call's arguments: the gateway's limit on them (held.MaxArguments), escaped
// as JSON may write them, and room for the request's other fields.
const heldBody = 2*held.MaxArguments + 4<<10

// heldFolder is a folder's name, as a turn names its folder (schemas/assistant-turn).
var heldFolder = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$`)

// turnTools are a turn's tools by name, and those an app's turn gives its own mode, ask, each with how long its calls
// wait for the person's decision (0 for not at all): each call of one is held for the person. Only a connector tool
// can be held, and only an app's turn holds.
func turnTools(app string, raw []json.RawMessage) (names []string, ask map[string]time.Duration, err error) {
	if raw == nil {
		return nil, nil, nil
	}
	names, ask = []string{}, map[string]time.Duration{}
	for _, item := range raw {
		var tool struct {
			Name, Mode string
			Wait       int
		}
		if json.Unmarshal(item, &tool.Name) != nil && json.Unmarshal(item, &tool) != nil {
			return nil, nil, web.Fail(http.StatusBadRequest, "Invalid tool.")
		}
		names = append(names, tool.Name)
		if tool.Mode != "ask" {
			if tool.Wait != 0 {
				return nil, nil, web.Fail(http.StatusBadRequest, "Only a held call waits for the person.")
			}
			continue
		}
		if app == "" || !strings.HasPrefix(tool.Name, connectorPrefix) {
			return nil, nil, web.Fail(http.StatusBadRequest, "Only an app's turn holds a call, and only a connector tool's.")
		}
		ask[tool.Name] = min(time.Duration(tool.Wait)*time.Second, functionWait)
	}
	return names, ask, nil
}

// holding marks the grants an app's turn gave mode ask, with the turn's folder and how long each call waits, so each of
// their calls is held.
func holding(grants map[string]toolSource, ask map[string]time.Duration, folder string) {
	if grants == nil {
		return // Skalet's own turn, which turnTools lets hold nothing
	}
	for name, wait := range ask {
		source, ok := grants[name]
		if !ok {
			continue // not granted, as the turn left it out
		}
		source.hold, source.folder, source.wait = true, folder, wait
		grants[name] = source
	}
}

// awaitHeld waits up to wait for the person's decision on c, whose outcome is then what the agent hears; without one
// in time, or when the turn ends first, it hears that the call is held.
func (s *Server) awaitHeld(ctx context.Context, c held.Call, wait time.Duration) map[string]any {
	ctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	got, err := s.Held.Wait(ctx, c.ID)
	if err != nil {
		return heldResult(c, nil)
	}
	switch got.Status {
	case held.Sent:
		var result map[string]any
		if json.Unmarshal(got.Result, &result) == nil && result != nil {
			return result
		}
		return map[string]any{"content": []map[string]string{{"type": "text", "text": "Sent, as the person approved it; its answer couldn't be kept."}}}
	case held.Declined:
		return toolError("The person declined this call. Nothing was sent.")
	case held.Uncertain:
		return toolError("This call may have been sent, but its answer was lost. Don't repeat it: the person will check whether it arrived.")
	default:
		return toolError("The person approved this call, but it could not be sent. Nothing left.")
	}
}

// skaletCaller is how a held call names Skalet's own turns, which have no app: no app takes the name (manifest's
// reserved ids).
const skaletCaller = "skalet"

// holdConnectorCall keeps a call of a connector tool for the person instead of sending it: the owner's to decide when
// their rule for the tool asks first, else the app's.
func (s *Server) holdConnectorCall(app, folder, name string, args json.RawMessage, revision, key string) (held.Call, error) {
	if s.Held == nil || s.Connectors == nil {
		return held.Call{}, errors.New("held calls are unavailable")
	}
	c, t, ok := s.connectorTool(app, name)
	if !ok || c.Rule(t.Name) == gateway.RuleOff || (revision != "" && revision != c.Revision) {
		return held.Call{}, gateway.ErrUnavailable
	}
	if len(args) == 0 {
		args = json.RawMessage("{}")
	}
	if app == "" {
		app = skaletCaller
	}
	return s.Held.Hold(held.Call{App: app, Folder: folder, Tool: name, Connector: c.ID, Name: t.Name, Revision: c.Revision,
		Arguments: args, Key: key, Owner: c.OwnerRule(t.Name) == gateway.RuleAsk}, time.Now())
}

// ownerAsks says whether the owner's own rule asks first, of a tool's rules as toolRule gives them.
func ownerAsks(_, owners string) bool { return owners == gateway.RuleAsk }

// toolRule is the rule app's held call of a tool meets now, and the owner's own of it: both off when the tool is gone.
func (s *Server) toolRule(app, name string) (rule, owners string) {
	c, t, ok := s.connectorTool(app, name)
	if !ok {
		return gateway.RuleOff, gateway.RuleOff
	}
	return c.Rule(t.Name), c.OwnerRule(t.Name)
}

// heldResult is what an agent hears of a call held for the person: that nothing went, and the call's id.
func heldResult(c held.Call, err error) map[string]any {
	if err != nil {
		return toolError("This call could not be held for the person: " + err.Error() + ". Nothing was sent.")
	}
	text := "Held for the person's approval as " + c.ID + ": nothing was sent. If they approve it, it goes once, as they approve it. Don't call it again."
	return map[string]any{"content": []map[string]string{{"type": "text", "text": text}},
		"structuredContent": map[string]any{"held": map[string]any{"id": c.ID, "status": c.Status}}}
}

// errStopping refuses an approval while Skalet stops: the call waits for the person, pending, until Skalet is back.
var errStopping = errors.New("skalet is stopping")

// heldSends are the approved calls on their way, each sent apart from the request that approved it.
type heldSends struct {
	mu       sync.Mutex
	stopping bool
	going    sync.WaitGroup
}

// stop refuses approvals from now on and waits for the sends on their way: the gateway's Close cut them, and each
// records what came of it before Skalet lets its data folder go.
func (h *heldSends) stop() {
	h.mu.Lock()
	h.stopping = true
	h.mu.Unlock()
	h.going.Wait()
}

// decideHeld records the person's answer to call id. An approval that sends starts the send apart from ctx's request,
// and the call comes back sending, at once: nobody waits for the connector, and a page that closes or reloads cuts
// nothing. Only the answer that moved the call from pending sends (held.Store.Decide).
func (s *Server) decideHeld(ctx context.Context, id string, approve bool, sent json.RawMessage) (held.Call, error) {
	s.heldSends.mu.Lock()
	defer s.heldSends.mu.Unlock()
	if approve && s.heldSends.stopping {
		return held.Call{}, errStopping
	}
	c, send, err := s.Held.Decide(id, approve, sent, time.Now())
	if err == nil && send {
		going := context.WithoutCancel(ctx)
		s.heldSends.going.Go(func() { s.releaseHeld(going, c) })
	}
	return c, err
}

// releaseHeld sends an approved call, once, within heldSendTime, and records what came of it: a turn waiting for the
// call hears it there, and a page reads it in the calls. A record that cannot be written leaves the attempt on disk,
// which the next start reads as uncertain.
func (s *Server) releaseHeld(ctx context.Context, c held.Call) {
	ctx, cancel := context.WithTimeout(ctx, heldSendTime)
	defer cancel()
	outcome, result := held.Refused, json.RawMessage(nil)
	app := c.App
	if app == skaletCaller {
		app = ""
	}
	// The person approved this very call: the Door, which would ask them again, has nothing more to review.
	caller, _, err := s.connectorCaller(app)
	if rule, _ := s.toolRule(app, c.Tool); err == nil && rule == gateway.RuleOff {
		err = gateway.ErrUnavailable // the owner, or the app, turned it off since: it never leaves
	}
	if err == nil {
		var raw json.RawMessage
		raw, err = s.Connectors.Call(ctx, c.Connector, c.Name, c.Going(), caller, nil, c.Revision, nil)
		switch {
		case err == nil:
			outcome, result = held.Answered, raw
		case errors.Is(err, gateway.ErrNoReply):
			outcome = held.Unknown
		}
	}
	_, _ = s.Held.Delivered(c.ID, c.Attempt, outcome, result, time.Now())
}

// heldRoutes are an app page's held calls, on its own listener (browserAPI): the front proved the owner and chose the
// app, and the page sees, holds and decides its app's calls alone.
func (s *Server) heldRoutes(mux *http.ServeMux, a *apps.App) {
	mux.HandleFunc("GET /.skalet/host/held", func(w http.ResponseWriter, r *http.Request) {
		folder := r.URL.Query().Get("folder")
		if folder != "" && !heldFolder.MatchString(folder) {
			web.ReplyError(w, web.Fail(http.StatusBadRequest, "Invalid folder."))
			return
		}
		calls := []held.Call{}
		if s.Held != nil {
			calls = s.Held.List(a.ID(), folder)
		}
		for i := range calls {
			calls[i] = calls[i].Shown()
		}
		web.Reply(w, http.StatusOK, map[string]any{"calls": calls})
	})
	mux.HandleFunc("POST /.skalet/host/held", func(w http.ResponseWriter, r *http.Request) {
		var b struct {
			Tool, Revision, Folder, Key string
			Arguments                   json.RawMessage
		}
		if !s.heldRequest(w, r, "held-call", &b) {
			return
		}
		c, err := s.holdConnectorCall(a.ID(), b.Folder, b.Tool, b.Arguments, b.Revision, b.Key)
		s.replyHeld(w, c, err)
	})
	mux.HandleFunc("POST /.skalet/host/held/decision", func(w http.ResponseWriter, r *http.Request) {
		var b struct {
			ID      string
			Approve bool
			Sent    json.RawMessage
		}
		if !s.heldRequest(w, r, "held-decision", &b) || !s.heldOf(w, a, b.ID) || !s.appDecides(w, b.ID) {
			return
		}
		if c, _ := s.Held.Get(b.ID); b.Approve && c.Status == held.Pending && ownerAsks(s.toolRule(c.App, c.Tool)) {
			c, err := s.Held.Escalate(b.ID)
			if err != nil {
				s.replyHeld(w, c, err)
				return
			}
			web.Reply(w, http.StatusConflict, map[string]any{"error": "The owner's rule for this tool now asks first: the owner decides it in Skalet.", "call": c.Shown()})
			return
		}
		c, err := s.decideHeld(r.Context(), b.ID, b.Approve, b.Sent)
		s.replyHeld(w, c, err)
	})
	mux.HandleFunc("POST /.skalet/host/held/settle", func(w http.ResponseWriter, r *http.Request) {
		var b struct {
			ID      string
			Arrived bool
		}
		if !s.heldRequest(w, r, "held-settle", &b) || !s.heldOf(w, a, b.ID) || !s.appDecides(w, b.ID) {
			return
		}
		c, err := s.Held.Settle(b.ID, b.Arrived, time.Now())
		s.replyHeld(w, c, err)
	})
}

// heldRequest reads a page's request into body, as its schema holds it.
func (s *Server) heldRequest(w http.ResponseWriter, r *http.Request, schema string, body any) bool {
	if s.Held == nil {
		web.ReplyError(w, web.Fail(http.StatusServiceUnavailable, "Held calls are unavailable."))
		return false
	}
	return readRequest(w, r, schema, heldBody, body)
}

// heldOf says id is one of a's calls, and answers as if there were no such call when it is another app's.
func (s *Server) heldOf(w http.ResponseWriter, a *apps.App, id string) bool {
	if c, ok := s.Held.Get(id); ok && c.App == a.ID() {
		return true
	}
	web.ReplyError(w, web.Fail(http.StatusNotFound, "No such held call."))
	return false
}

// appDecides says the app's page decides call id, and refuses when only the owner does, in Skalet.
func (s *Server) appDecides(w http.ResponseWriter, id string) bool {
	if c, _ := s.Held.Get(id); c.Owner {
		web.ReplyError(w, web.Fail(http.StatusForbidden, "Only the owner decides this call, in Skalet."))
		return false
	}
	return true
}

func (s *Server) replyHeld(w http.ResponseWriter, c held.Call, err error) {
	c = c.Shown()
	switch {
	case err == nil:
		web.Reply(w, http.StatusOK, map[string]any{"call": c})
	case errors.Is(err, held.ErrDecided), errors.Is(err, held.ErrSettled):
		web.Reply(w, http.StatusConflict, map[string]any{"error": err.Error(), "call": c})
	case errors.Is(err, held.ErrFull):
		web.ReplyError(w, web.Fail(http.StatusTooManyRequests, "Too many calls are waiting for the person."))
	case errors.Is(err, held.ErrInvalid):
		web.ReplyError(w, web.Fail(http.StatusBadRequest, "Invalid held call."))
	case errors.Is(err, gateway.ErrUnavailable):
		web.ReplyError(w, web.Fail(http.StatusConflict, "This connector tool is unavailable."))
	case errors.Is(err, errStopping):
		web.ReplyError(w, web.Fail(http.StatusServiceUnavailable, "Skalet is stopping: the call waits for the person until it is back."))
	default:
		web.ReplyError(w, web.Fail(http.StatusInternalServerError, "The held call could not be recorded."))
	}
}
