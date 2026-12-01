//go:build !first

package server

import (
	"encoding/json"
	"net"
	"net/http"
	"time"

	"skalet.app/skalet/internal/manifest"
	"skalet.app/skalet/internal/spaces"
	"skalet.app/skalet/internal/web"
	"skalet.app/skalet/schemas"
)

// joinByCode is the door's code box: a guest's code finds an open space of any app on a guests' listener, and the
// door answers with that app's join page and a one-time ticket.
func (n *network) joinByCode(w http.ResponseWriter, r *http.Request) {
	s := n.s
	data, err := web.ReadJSON(r, 1024)
	if err != nil {
		web.ReplyError(w, err)
		return
	}
	if _, err := schemas.Parse("door-join", data); err != nil {
		web.ReplyError(w, web.Fail(http.StatusBadRequest, err.Error()))
		return
	}
	var body struct {
		Code string `json:"code"`
		Name string `json:"name"`
	}
	_ = json.Unmarshal(data, &body)
	address, _, _ := net.SplitHostPort(r.RemoteAddr)
	space, failure := s.Spaces.ByCode(body.Code, address)
	if failure != nil {
		web.ReplyError(w, web.Fail(http.StatusNotFound, failure.Message))
		return
	}
	app, err := s.Apps.Get(space.App)
	if err != nil || app.Manifest.Listeners[space.Listener].Audience != manifest.LAN {
		web.ReplyError(w, web.Fail(http.StatusNotFound, "No space has that code."))
		return
	}
	ticket, err := space.Ticket(body.Name, spaces.Participant, spaces.Person, doorTicket)
	if err != nil {
		ticket, err = space.Ticket(body.Name, spaces.Observer, spaces.Person, doorTicket)
	}
	if err != nil {
		web.ReplyError(w, web.Fail(http.StatusConflict, "That space is full."))
		return
	}
	host, _, splitErr := net.SplitHostPort(r.Host)
	if splitErr != nil {
		host = r.Host
	}
	url := app.ListenerURL(space.Listener, host) + app.JoinPath(space.Listener) + "#skalet.space=" + space.ID +
		"&skalet.ticket=" + ticket
	web.Reply(w, http.StatusOK, map[string]string{"url": url, "app": app.Manifest.Name})
}

// doorTicket is how long a place the door holds waits: a guest may read out the code before going in.
const doorTicket = 5 * time.Minute
