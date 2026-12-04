// Package launcherview renders owner-only launcher fragments with contextual HTML escaping.
package launcherview

import (
	"bytes"
	"embed"
	"encoding/json"
	"html/template"
	"net/http"

	"skalet.app/skalet/internal/web"
)

//go:embed apps.gohtml door.gohtml settings.gohtml runtimes.gohtml
var files embed.FS

var views = template.Must(template.New("").Funcs(template.FuncMap{
	"json": func(v any) (string, error) { b, err := json.Marshal(v); return string(b), err },
	"pretty": func(v json.RawMessage) (string, error) {
		b, err := json.MarshalIndent(v, "", "  ")
		return string(b), err
	},
	"str": func(s *string) string {
		if s == nil {
			return ""
		}
		return *s
	},
	"truth": func(v *bool) bool { return v != nil && *v },
}).ParseFS(files, "*.gohtml"))

// Requested distinguishes the launcher's explicit fragment request from regular API clients.
func Requested(w http.ResponseWriter, r *http.Request) bool {
	w.Header().Add("Vary", "Accept")
	return r.Header.Get("Accept") == "text/vnd.skalet.fragment+html"
}

func Render(w http.ResponseWriter, name string, data any) {
	Serve(w, views, name, data)
}

// Serve renders a template belonging to a build-specific launcher part.
func Serve(w http.ResponseWriter, views *template.Template, name string, data any) {
	var body bytes.Buffer
	if err := views.ExecuteTemplate(&body, name, data); err != nil {
		web.ReplyError(w, err)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; base-uri 'none'; frame-ancestors 'none'; form-action 'none'")
	_, _ = body.WriteTo(w)
}
