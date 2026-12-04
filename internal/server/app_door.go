package server

import (
	"net/http"

	"skalet.app/skalet/internal/appdoor"
	"skalet.app/skalet/internal/web"
)

func (s *Server) doorRoutes() {
	s.Launcher.Handle("GET /api/launcher/door", s.doorPanel)
	s.Launcher.Handle("GET /api/door", func(w http.ResponseWriter, r *http.Request) { s.doorList(w, r, r.URL.Query().Get("app")) })
	s.Launcher.Handle("GET /api/door/{id}", func(w http.ResponseWriter, r *http.Request) {
		entry, data, ok := s.Door.Preview(r.PathValue("id"))
		if !ok {
			web.ReplyError(w, web.Fail(http.StatusNotFound, "This packet is no longer awaiting review."))
			return
		}
		web.Reply(w, 200, map[string]any{"entry": entry, "packet": appdoor.Pack(data)})
	})
	s.Launcher.Handle("POST /api/door/{id}/decision", func(w http.ResponseWriter, r *http.Request) {
		var d struct {
			Digest string
			Allow  bool
		}
		if !readRequest(w, r, "door-decision", shortRequest, &d) {
			return
		}
		if err := s.Door.Decide(r.PathValue("id"), d.Digest, d.Allow); err != nil {
			web.ReplyError(w, web.Fail(409, "This decision could not be recorded."))
			return
		}
		w.WriteHeader(204)
	})
}
func (s *Server) doorList(w http.ResponseWriter, r *http.Request, id string) {
	dir := appdoor.Direction(r.URL.Query().Get("direction"))
	if dir == "all" {
		dir = ""
	}
	if dir != "" && dir != appdoor.In && dir != appdoor.Out {
		web.ReplyError(w, web.Fail(400, "Choose all, in or out."))
		return
	}
	entries, _ := s.Door.List(id, dir)
	web.Reply(w, 200, map[string]any{"entries": entries})
}
