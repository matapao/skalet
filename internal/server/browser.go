package server

import (
	"net/http"
	"skalet.app/skalet/internal/owner"
	"skalet.app/skalet/internal/web"
)

func (s *Server) frameTicket(w http.ResponseWriter, r *http.Request) {
	a, err := s.Apps.Get(r.PathValue("id"))
	if err != nil || a == nil {
		web.ReplyError(w, web.Fail(404, "App unavailable."))
		return
	}
	listener := r.PathValue("listener")
	if a.Manifest.Listeners[listener].Audience != "owner" {
		web.ReplyError(w, web.Fail(403, "Choose an owner listener."))
		return
	}
	nonce, err := owner.NewNonce()
	if err != nil {
		web.ReplyError(w, err)
		return
	}
	scope := a.FrameScope(listener)
	token := ""
	if s.o.Owner != nil {
		token, err = s.Browsers.Ticket(scope)
		if err != nil {
			web.ReplyError(w, err)
			return
		}
	}
	web.Reply(w, 200, map[string]string{"ticket": token, "nonce": nonce, "proof": s.Browsers.ListenerProof(scope, nonce)})
}
