// Package web holds the HTTP helpers every Skalet listener uses: security headers, JSON replies and bodies, the Host
// and Origin checks that keep DNS rebinding and other origins out, the private-address check of the LAN side, binding
// and connection caps. They come from Zirbel's packages/server/http.ts and host/http.go.
package web

import (
	"encoding/json"
	"errors"
	"io"
	"log"
	"mime"
	"net/http"
	"strconv"
	"strings"
)

// Error is an error the API answers with its status and message, which the client may show.
type Error struct {
	Status  int
	Message string
}

func (e *Error) Error() string { return e.Message }

// Fail is an error answered with status and message.
func Fail(status int, message string) error { return &Error{status, message} }

// Secure sets the headers every response carries.
func Secure(w http.ResponseWriter) {
	w.Header().Set("x-content-type-options", "nosniff")
	w.Header().Set("referrer-policy", "no-referrer")
}

// PagePolicy is the content security policy of Skalet's own pages: the launcher's and the door's.
const PagePolicy = "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self' data:; connect-src 'self'; " +
	"base-uri 'none'; form-action 'self'; frame-ancestors 'none'"

// Reply answers with value as JSON.
func Reply(w http.ResponseWriter, status int, value any) {
	w.Header().Set("content-type", "application/json; charset=utf-8")
	w.Header().Set("cache-control", "no-store")
	w.WriteHeader(status)
	encoder := json.NewEncoder(w)
	encoder.SetEscapeHTML(false)
	_ = encoder.Encode(value)
}

// ReplyError answers with an *Error's status and message, or with 500 and a message that says nothing of the cause,
// which goes to the log.
func ReplyError(w http.ResponseWriter, err error) {
	var known *Error
	if errors.As(err, &known) {
		Reply(w, known.Status, map[string]string{"error": known.Message})
		return
	}
	log.Print(err)
	Reply(w, http.StatusInternalServerError, map[string]string{"error": "Skalet could not complete that request."})
}

// ReadJSON reads a JSON body of at most max bytes; it doesn't decode it.
func ReadJSON(r *http.Request, max int64) ([]byte, error) {
	if media, _, _ := mime.ParseMediaType(r.Header.Get("content-type")); media != "application/json" {
		return nil, Fail(http.StatusUnsupportedMediaType, "Send application/json.")
	}
	if r.ContentLength > max {
		return nil, Fail(http.StatusRequestEntityTooLarge, "The request is too large.")
	}
	data, err := io.ReadAll(io.LimitReader(r.Body, max+1))
	if err != nil {
		return nil, Fail(http.StatusBadRequest, "The request could not be read.")
	}
	if int64(len(data)) > max {
		return nil, Fail(http.StatusRequestEntityTooLarge, "The request is too large.")
	}
	return data, nil
}

// CheckHost refuses a request whose Host header doesn't name this listener: host:port for one of hosts, or the host
// alone on port 80. It is what stops DNS rebinding.
func CheckHost(r *http.Request, port int, hosts []string) error {
	for _, host := range hosts {
		if strings.EqualFold(r.Host, host+":"+strconv.Itoa(port)) || (port == 80 && strings.EqualFold(r.Host, host)) {
			if !strings.HasPrefix(r.RequestURI, "/") || strings.HasPrefix(r.RequestURI, "//") {
				return Fail(http.StatusBadRequest, "Invalid request URL.")
			}
			return nil
		}
	}
	return Fail(http.StatusForbidden, "This host name is not this listener's.")
}

// OwnOrigin is the origin of the listener a request reached, by its Host header.
func OwnOrigin(r *http.Request) string {
	return "http://" + strings.TrimSuffix(strings.ToLower(r.Host), ":80")
}

// CheckOrigin refuses a browser's request from another origin. A request without an Origin comes from a local
// program and is let through, unless Sec-Fetch-Mode shows a browser sent it, or requireClient asks for an Origin.
func CheckOrigin(r *http.Request, requireClient bool) error {
	origin := r.Header.Get("origin")
	_, fetchMode := r.Header["Sec-Fetch-Mode"]
	missing := origin == "" && (requireClient || (r.Method != http.MethodGet && r.Method != http.MethodHead && fetchMode))
	if missing || (origin != "" && origin != OwnOrigin(r)) {
		return Fail(http.StatusForbidden, "Cross-origin requests are denied.")
	}
	return nil
}

// Upgrade reports a WebSocket upgrade request.
func Upgrade(r *http.Request) bool {
	return HeaderHas(r.Header, "Connection", "upgrade") && strings.EqualFold(r.Header.Get("Upgrade"), "websocket")
}

// CrossOriginWrite reports what every front refuses (docs/plan.md §3.3): a request that may change state (anything but
// GET, HEAD and OPTIONS), or a WebSocket upgrade, from another origin. Apps on one Skalet share a host, so the browser
// counts them as one site and sends each one's cookies to every other; this is what keeps one app's pages from acting
// on another's. An opaque origin ("null") is another origin.
func CrossOriginWrite(r *http.Request) bool {
	safe := r.Method == http.MethodGet || r.Method == http.MethodHead || r.Method == http.MethodOptions
	if safe && !Upgrade(r) {
		return false
	}
	if origin := r.Header.Get("origin"); origin != "" {
		return origin != OwnOrigin(r)
	}
	site := r.Header.Get("sec-fetch-site")
	return site == "cross-site" || site == "same-site"
}

// HeaderHas reports whether a header lists token, as Connection: keep-alive, Upgrade does.
func HeaderHas(h http.Header, name, token string) bool {
	for _, value := range h.Values(name) {
		for _, part := range strings.Split(value, ",") {
			if strings.EqualFold(strings.TrimSpace(part), token) {
				return true
			}
		}
	}
	return false
}

// Loopback is the origin of a listener on this device's loopback address.
func Loopback(port int) string { return "http://127.0.0.1:" + strconv.Itoa(port) }
