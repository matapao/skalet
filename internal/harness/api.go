package harness

import (
	"encoding/json"
	"net/http"

	"skalet.app/skalet/internal/launcher"
	"skalet.app/skalet/internal/web"
	"skalet.app/skalet/schemas"
)

// Routes adds the harnesses' API to the launcher, the owner's alone: each harness's status, its sign-in, and where its
// program is. No answer carries a credential.
func Routes(l *launcher.Launcher, h *Harnesses) {
	l.Handle("GET /api/harnesses", func(w http.ResponseWriter, r *http.Request) {
		web.Reply(w, http.StatusOK, map[string]any{"harnesses": h.List(r.Context())})
	})
	l.Handle("GET /api/harnesses/{id}", one(func(w http.ResponseWriter, r *http.Request, d *Driver) {
		web.Reply(w, http.StatusOK, h.Status(r.Context(), d))
	}))
	l.Handle("POST /api/harnesses/{id}/sign-in", one(func(w http.ResponseWriter, r *http.Request, d *Driver) {
		var body struct {
			Elsewhere bool `json:"elsewhere"`
		}
		if err := read(r, "harness-sign-in", &body); err != nil {
			web.ReplyError(w, err)
			return
		}
		if _, err := h.SignIn(r.Context(), d, body.Elsewhere); err != nil {
			web.ReplyError(w, err)
			return
		}
		web.Reply(w, http.StatusOK, h.Status(r.Context(), d))
	}))
	l.Handle("POST /api/harnesses/{id}/sign-in/code", one(func(w http.ResponseWriter, r *http.Request, d *Driver) {
		var body struct {
			Code string `json:"code"`
		}
		if err := read(r, "harness-code", &body); err != nil {
			web.ReplyError(w, err)
			return
		}
		if err := h.SendCode(d, body.Code); err != nil {
			web.ReplyError(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	l.Handle("DELETE /api/harnesses/{id}/sign-in", one(func(w http.ResponseWriter, r *http.Request, d *Driver) {
		if err := h.Cancel(d); err != nil {
			web.ReplyError(w, err)
			return
		}
		web.Reply(w, http.StatusOK, h.Status(r.Context(), d))
	}))
	l.Handle("PUT /api/harnesses/{id}/program", one(func(w http.ResponseWriter, r *http.Request, d *Driver) {
		var body struct {
			Program *string `json:"program"`
		}
		if err := read(r, "harness-program", &body); err != nil {
			web.ReplyError(w, err)
			return
		}
		program := ""
		if body.Program != nil {
			program = *body.Program
		}
		status, err := h.Choose(r.Context(), d, program)
		if err != nil {
			web.ReplyError(w, err)
			return
		}
		web.Reply(w, http.StatusOK, status)
	}))
}

// one finds the harness a request names.
func one(handle func(http.ResponseWriter, *http.Request, *Driver)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		d := Find(r.PathValue("id"))
		if d == nil {
			web.ReplyError(w, web.Fail(http.StatusNotFound, "Skalet knows no harness "+r.PathValue("id")+"."))
			return
		}
		handle(w, r, d)
	}
}

// read reads a request's JSON body, checked against its schema.
func read(r *http.Request, schema string, into any) error {
	data, err := web.ReadJSON(r, 8192)
	if err != nil {
		return err
	}
	if _, err := schemas.Parse(schema, data); err != nil {
		return web.Fail(http.StatusBadRequest, err.Error())
	}
	if err := json.Unmarshal(data, into); err != nil {
		return web.Fail(http.StatusBadRequest, "Invalid request.")
	}
	return nil
}
