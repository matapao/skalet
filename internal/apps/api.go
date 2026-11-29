package apps

import (
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"

	"skalet.app/skalet/internal/install"
	"skalet.app/skalet/internal/launcher"
	"skalet.app/skalet/internal/web"
	"skalet.app/skalet/schemas"
)

// Routes adds the apps' API to the launcher: only the owner installs, updates, removes, starts and stops apps.
func Routes(l *launcher.Launcher, m *Manager) {
	toolRoutes(l, m)
	l.Handle("GET /api/apps", func(w http.ResponseWriter, _ *http.Request) {
		views := []View{}
		for _, a := range m.List() {
			views = append(views, m.view(a))
		}
		web.Reply(w, http.StatusOK, map[string]any{"apps": views})
	})
	l.Handle("POST /api/apps", func(w http.ResponseWriter, r *http.Request) {
		app, err := installFrom(m, r)
		if err != nil {
			web.ReplyError(w, err)
			return
		}
		web.Reply(w, http.StatusCreated, m.view(app))
	})
	for _, action := range []string{"start", "stop", "restart"} {
		l.Handle("POST /api/apps/{id}/"+action, func(w http.ResponseWriter, r *http.Request) {
			a, err := m.Get(r.PathValue("id"))
			if err == nil && action != "start" {
				err = a.Stop(r.Context())
			}
			if err == nil && action != "stop" {
				err = a.Start(r.Context())
			}
			if err != nil {
				web.ReplyError(w, err)
				return
			}
			web.Reply(w, http.StatusOK, a.View())
		})
	}
	l.Handle("DELETE /api/apps/{id}", func(w http.ResponseWriter, r *http.Request) {
		if err := m.Remove(r.Context(), r.PathValue("id"), r.URL.Query().Get("purge") == "true"); err != nil {
			web.ReplyError(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	l.Handle("GET /api/apps/{id}/log", func(w http.ResponseWriter, r *http.Request) {
		a, err := m.Get(r.PathValue("id"))
		if err != nil {
			web.ReplyError(w, err)
			return
		}
		data, err := a.log.tail(64 << 10)
		if err != nil {
			data = nil
		}
		w.Header().Set("content-type", "text/plain; charset=utf-8")
		w.Header().Set("cache-control", "no-store")
		// nosemgrep: go.lang.security.audit.xss.no-direct-write-to-responsewriter.no-direct-write-to-responsewriter -- plain text with nosniff, never HTML
		_, _ = w.Write(data) // #nosec G705 -- plain text with nosniff
	})
	l.Handle("GET /api/apps/{id}/resources", func(w http.ResponseWriter, r *http.Request) {
		a, err := m.Get(r.PathValue("id"))
		if err != nil {
			web.ReplyError(w, err)
			return
		}
		resources := a.Resources()
		resources.ToolsOn = m.ToolsOn(a.Manifest.ID)
		web.Reply(w, http.StatusOK, resources)
	})
	l.Handle("GET /api/apps/{id}/skills/{skill}/{file}", func(w http.ResponseWriter, r *http.Request) {
		a, err := m.Get(r.PathValue("id"))
		if err != nil {
			web.ReplyError(w, err)
			return
		}
		text, err := a.SkillFile(r.PathValue("skill"), r.PathValue("file"))
		if err != nil {
			web.ReplyError(w, web.Fail(http.StatusNotFound, a.Manifest.Name+" has no such file in its skills."))
			return
		}
		w.Header().Set("content-type", "text/markdown; charset=utf-8")
		w.Header().Set("cache-control", "no-store")
		// nosemgrep: go.lang.security.audit.xss.no-direct-write-to-responsewriter.no-direct-write-to-responsewriter -- Markdown with nosniff, never HTML
		_, _ = w.Write(text) // #nosec G705 -- Markdown with nosniff
	})
	l.Handle("GET /api/apps/{id}/icon", func(w http.ResponseWriter, r *http.Request) {
		a, err := m.Get(r.PathValue("id"))
		if err != nil || a.Manifest.Icon == "" {
			http.NotFound(w, r)
			return
		}
		// An SVG opened on its own runs no script on the launcher's origin.
		w.Header().Set("content-security-policy", "default-src 'none'; style-src 'unsafe-inline'; sandbox")
		http.ServeFile(w, r, filepath.Join(a.Dir, filepath.FromSlash(a.Manifest.Icon)))
	})
}

// installFrom installs from a path on this device (JSON, schemas/install.schema.json), or from a .tgz in the body.
func installFrom(m *Manager, r *http.Request) (*App, error) {
	media, _, _ := mime.ParseMediaType(r.Header.Get("content-type"))
	if media == "application/gzip" || media == "application/x-gzip" {
		return installUpload(m, r)
	}
	data, err := web.ReadJSON(r, 8192)
	if err != nil {
		return nil, err
	}
	if _, err := schemas.Parse("install", data); err != nil {
		return nil, web.Fail(http.StatusBadRequest, err.Error())
	}
	var body struct {
		Source string `json:"source"`
		Force  bool   `json:"force"`
	}
	if err := json.Unmarshal(data, &body); err != nil {
		return nil, web.Fail(http.StatusBadRequest, "Invalid request.")
	}
	if !filepath.IsAbs(body.Source) {
		return nil, web.Fail(http.StatusBadRequest, "Name the package by its full path.")
	}
	return m.Install(r.Context(), body.Source, body.Force)
}

func installUpload(m *Manager, r *http.Request) (*App, error) {
	if err := os.MkdirAll(m.o.Data.Staging(), 0o700); err != nil {
		return nil, err
	}
	file, err := os.CreateTemp(m.o.Data.Staging(), "upload-*.tgz")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.Remove(file.Name()) }()
	written, err := io.Copy(file, io.LimitReader(r.Body, install.Default.Tarball+1))
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return nil, err
	}
	if written > install.Default.Tarball {
		return nil, web.Fail(http.StatusRequestEntityTooLarge, "The package is too large.")
	}
	return m.Install(r.Context(), file.Name(), r.URL.Query().Get("force") == "true")
}
