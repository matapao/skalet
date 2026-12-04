package runtimes

import (
	"net/http"
	"skalet.app/skalet/internal/launcherview"
	"skalet.app/skalet/internal/web"
)

func ReplyList(w http.ResponseWriter, r *http.Request, list []Status, problem string) {
	v := struct {
		Runtimes []Status `json:"runtimes"`
		Problem  string   `json:"problem,omitempty"`
	}{list, problem}
	if launcherview.Requested(w, r) {
		launcherview.Render(w, "runtimes", v)
		return
	}
	web.Reply(w, http.StatusOK, v)
}
func replyStatus(w http.ResponseWriter, r *http.Request, status Status) {
	if launcherview.Requested(w, r) {
		launcherview.Render(w, "runtime", status)
		return
	}
	web.Reply(w, http.StatusOK, status)
}
