package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"time"

	"skalet.app/skalet/internal/gateway"
	"skalet.app/skalet/internal/held"
	"skalet.app/skalet/internal/web"
)

// heldOwnerRoutes are the owner's, on the launcher, behind its owner gate: the calls their own rules hold, which they
// decide and settle in Skalet's Door, and the rules themselves, for each tool of a connector.
func (s *Server) heldOwnerRoutes() {
	s.Launcher.Handle("POST /api/held/decision", s.ownerDecision)
	s.Launcher.Handle("POST /api/held/settle", s.ownerSettle)
	s.Launcher.Handle("POST /api/connectors/{id}/rules", s.connectorRule)
}

// ownerDecision is the owner's answer to a call their rule held: approved, it goes once, as it was asked for.
func (s *Server) ownerDecision(w http.ResponseWriter, r *http.Request) {
	var b struct {
		ID      string
		Approve bool
		Sent    json.RawMessage
	}
	if !s.heldRequest(w, r, "held-decision", &b) || !s.ownerDecides(w, b.ID) {
		return
	}
	if b.Sent != nil {
		web.ReplyError(w, web.Fail(http.StatusBadRequest, "The owner approves a call as it was asked for."))
		return
	}
	c, send, err := s.Held.Decide(b.ID, b.Approve, nil, time.Now())
	if err == nil && send {
		c = s.releaseHeld(r.Context(), c)
	}
	s.replyHeld(w, c, err)
}

// ownerSettle is the owner's word on a call of theirs nobody knows arrived. It sends nothing.
func (s *Server) ownerSettle(w http.ResponseWriter, r *http.Request) {
	var b struct {
		ID      string
		Arrived bool
	}
	if !s.heldRequest(w, r, "held-settle", &b) || !s.ownerDecides(w, b.ID) {
		return
	}
	c, err := s.Held.Settle(b.ID, b.Arrived, time.Now())
	s.replyHeld(w, c, err)
}

// ownerDecides says call id is the owner's to decide: one their rule held. An app's own holds are its page's.
func (s *Server) ownerDecides(w http.ResponseWriter, id string) bool {
	if c, ok := s.Held.Get(id); ok && c.Owner {
		return true
	}
	web.ReplyError(w, web.Fail(http.StatusNotFound, "No call held for you has that id."))
	return false
}

// ownerHeld are the calls the owner's rules hold, newest first: what the Door shows them, and how many wait.
func (s *Server) ownerHeld() (calls []held.Call, waiting int) {
	if s.Held == nil {
		return nil, 0
	}
	for _, c := range s.Held.List("", "") {
		if !c.Owner {
			continue
		}
		if c.Status == held.Pending || c.Status == held.Uncertain {
			waiting++
		}
		calls = append(calls, c.Shown())
	}
	slices.Reverse(calls) // the newest first
	return calls, waiting
}

// connectorRule is the owner's rule for one tool of a connector, as they saw it at revision.
func (s *Server) connectorRule(w http.ResponseWriter, r *http.Request) {
	var b struct{ Revision, Tool, Rule string }
	if !readRequest(w, r, "connector-rule", shortRequest, &b) {
		return
	}
	if err := s.Connectors.SetRule(r.PathValue("id"), b.Revision, b.Tool, b.Rule); err != nil {
		status := http.StatusConflict
		if errors.Is(err, gateway.ErrUnavailable) {
			status = http.StatusNotFound
		}
		web.ReplyError(w, web.Fail(status, err.Error()))
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
