package server

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"skalet.app/skalet/internal/apps"
	"skalet.app/skalet/internal/web"
	"skalet.app/skalet/schemas"
)

// Answer is what Skalet says to a request in the launcher's sidebar, and the app to open, if any.
type Answer struct {
	Reply string  `json:"reply"`
	Open  *string `json:"open,omitempty"`
}

// ask answers the owner's request in the sidebar, kept in Skalet's own session with the answer. Until an assistant
// app takes requests in words, Skalet knows a few plain ones by rule, not from a model: open an app, and those the
// parts of its build know.
func (s *Server) ask(w http.ResponseWriter, r *http.Request) {
	data, err := web.ReadJSON(r, 4096)
	if err != nil {
		web.ReplyError(w, err)
		return
	}
	if _, err := schemas.Parse("ask", data); err != nil {
		web.ReplyError(w, web.Fail(http.StatusBadRequest, err.Error()))
		return
	}
	var body struct {
		Text string `json:"text"`
	}
	_ = json.Unmarshal(data, &body)
	text := strings.TrimSpace(body.Text)
	s.Activity.Note("skalet", "Skalet", "you", text)
	answer := s.answer(r.Context(), text)
	s.Activity.Note("skalet", "Skalet", "reply", answer.Reply)
	web.Reply(w, http.StatusOK, answer)
}

// help is what Skalet says it can do itself; the parts of its build say what they do after it.
const help = "I can open an app. Try “open Notes”."

// helpAll is Skalet's own help, and the parts'.
func (s *Server) helpAll() string {
	if parts := s.partsHelp(); parts != "" {
		return help + " " + parts
	}
	return help
}

func (s *Server) answer(ctx context.Context, text string) Answer {
	words := strings.Fields(strings.ToLower(strings.Trim(text, ".!? ")))
	if len(words) == 0 {
		return Answer{Reply: s.helpAll()}
	}
	switch strings.Join(words, " ") {
	case "help", "what can you do", "hi", "hello":
		return Answer{Reply: s.helpAll()}
	}
	if answer, ok := s.partAsk(ctx, strings.Join(words, " ")); ok {
		return answer
	}
	if words[0] == "open" {
		words = words[1:]
	}
	a, reply := s.appNamed(strings.Join(words, " "))
	if a == nil {
		return Answer{Reply: reply}
	}
	view := a.View()
	if view.Open == nil {
		return Answer{Reply: a.Manifest.Name + " has no page for you to open."}
	}
	return Answer{Reply: "Opening " + a.Manifest.Name + ".", Open: view.Open}
}

// appNamed is the one app a request names, by its name or id, or the start of either; or what to say instead.
func (s *Server) appNamed(named string) (*apps.App, string) {
	named = strings.TrimPrefix(named, "the ")
	if named == "" {
		return nil, "Which app? " + help
	}
	var found []*apps.App
	for _, a := range s.Apps.List() {
		name, id := strings.ToLower(a.Manifest.Name), a.ID()
		if name == named || id == named {
			return a, ""
		}
		if strings.HasPrefix(name, named) || strings.HasPrefix(id, named) {
			found = append(found, a)
		}
	}
	switch len(found) {
	case 1:
		return found[0], ""
	case 0:
		return nil, "No app here is called “" + named + "”. " + help
	}
	names := make([]string, len(found))
	for i, a := range found {
		names[i] = a.Manifest.Name
	}
	return nil, "Which one: " + strings.Join(names, ", ") + "?"
}
