package server

import (
	"encoding/base64"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"skalet.app/skalet/internal/appdoor"
	"skalet.app/skalet/internal/gateway"
	"skalet.app/skalet/internal/held"
	"skalet.app/skalet/internal/launcherview"
	"skalet.app/skalet/internal/version"
)

type doorPanel struct {
	App        string
	Apps       []string
	Held       []held.Call // the calls the owner's rules hold (held_owner.go)
	Rows       []appdoor.Entry
	Detail     *appdoor.Entry
	SamePacket bool
	Packet     *appdoor.Payload
}

func (s *Server) doorPanel(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	rows, _ := s.Door.List("", "")
	calls, pending := s.ownerHeld()
	for _, row := range rows {
		if row.State == "pending" {
			pending++
		}
	}
	w.Header().Set("X-Skalet-Pending", strconv.Itoa(pending))
	w.Header().Set("Cache-Control", "no-store")
	if q.Get("badge") == "1" { // the launcher's badge, every few seconds: the count alone
		w.WriteHeader(http.StatusNoContent)
		return
	}
	v := doorPanel{App: q.Get("app"), Held: calls}
	names := map[string]bool{}
	if v.App != "" {
		names[v.App] = true
	}
	for _, row := range rows {
		names[row.App] = true
		if v.App != "" && v.App != row.App || q.Get("direction") != "" && q.Get("direction") != string(row.Direction) {
			continue
		}
		v.Rows = append(v.Rows, row)
		if row.ID == q.Get("entry") {
			v.Detail = &row
			if row.State == "pending" && q.Get("seen") == row.ID+"."+row.Digest {
				v.SamePacket = true
			} else if row.State == "pending" {
				if e, b, ok := s.Door.Preview(row.ID); ok && e.Digest == row.Digest {
					p := appdoor.Pack(b)
					// HTML parsers normalize carriage returns and NUL. Preserve those bytes as base64.
					if p.Encoding == "utf8" && strings.ContainsAny(p.Value, "\r\x00") {
						p = appdoor.Payload{Encoding: "base64", Value: base64.StdEncoding.EncodeToString(b)}
					}
					v.Packet = &p
				}
			}
		}
	}
	for name := range names {
		v.Apps = append(v.Apps, name)
	}
	slices.Sort(v.Apps)
	launcherview.Render(w, "door", v)
}

func (s *Server) settingsPanel(w http.ResponseWriter, _ *http.Request) {
	type suggestion struct {
		ID, Name string
		On       bool
	}
	settings := s.Settings.Get()
	prefs := settings.Suggestions
	status := map[string]any{"name": settings.Name}
	s.partsStatus(status)
	rows := []suggestion{{"", "Skalet’s own", prefs.For("")}}
	for _, app := range s.Apps.List() {
		id := app.ID()
		rows = append(rows, suggestion{id, app.Manifest.Name, prefs.For(id)})
	}
	launcherview.Render(w, "settings", struct {
		Suggestions []suggestion
		Connectors  []gateway.Entry
		Status      map[string]any
		Version     string
	}{rows, s.shownConnections(s.Connectors.List(false)), status, version.Version})
}
