package apps

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"strconv"

	"skalet.app/skalet/internal/web"
)

const browserStateFile = "browser-state.v1.json"

// browserStateLimit bounds an app's page state, sent and kept whole with each save: room for a document's worth of
// state, and never more than a page reads back, or Skalet holds, at once.
const browserStateLimit = 8 << 20

// BrowserState keeps one JSON document in this app's data. A stale tab cannot overwrite a newer save.
func (a *App) BrowserState(w http.ResponseWriter, r *http.Request) {
	var update []byte
	if r.Method == http.MethodPut {
		var err error
		update, err = web.ReadJSON(r, browserStateLimit)
		if err != nil {
			web.ReplyError(w, err)
			return
		}
		if !json.Valid(update) {
			web.ReplyError(w, web.Fail(400, "Invalid app state."))
			return
		}
	}
	a.browserStateMu.Lock()
	defer a.browserStateMu.Unlock()
	root, err := os.OpenRoot(a.m.o.Data.AppData(a.ID()))
	if err != nil {
		web.ReplyError(w, web.Fail(500, "App data is unavailable."))
		return
	}
	defer func() { _ = root.Close() }()
	current, err := readBrowserState(root)
	if err != nil {
		web.ReplyError(w, web.Fail(500, "Could not read app state."))
		return
	}
	tag := stateTag(current)
	if r.Method == http.MethodPut {
		if r.Header.Get("If-Match") != tag {
			w.Header().Set("ETag", tag)
			web.ReplyError(w, web.Fail(412, "Reload the latest app state before saving."))
			return
		}
		if err := saveBrowserState(root, update); err != nil {
			web.ReplyError(w, web.Fail(500, "Could not save app state."))
			return
		}
		w.Header().Set("ETag", stateTag(update))
		w.WriteHeader(204)
		return
	}
	w.Header().Set("ETag", tag)
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(current)
}

func readBrowserState(root *os.Root) ([]byte, error) {
	st, err := root.Lstat(browserStateFile)
	if errors.Is(err, os.ErrNotExist) {
		return []byte("null"), nil
	}
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() || st.Size() > browserStateLimit {
		return nil, errors.New("invalid app state file")
	}
	f, err := root.Open(browserStateFile)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	b, err := io.ReadAll(io.LimitReader(f, browserStateLimit+1))
	if err == nil && (len(b) > browserStateLimit || !json.Valid(b)) {
		return nil, errors.New("invalid app state")
	}
	return b, err
}

func stateTag(data []byte) string {
	h := sha256.Sum256(data)
	return strconv.Quote(hex.EncodeToString(h[:]))
}

func saveBrowserState(root *os.Root, data []byte) error {
	name := ".browser-state-" + randomToken()[:24]
	f, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	defer func() { _ = root.Remove(name) }()
	if _, err = f.Write(data); err == nil {
		err = f.Sync()
	}
	if err := errors.Join(err, f.Close()); err != nil {
		return err
	}
	return root.Rename(name, browserStateFile)
}
