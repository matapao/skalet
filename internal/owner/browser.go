// Browser grants are scoped to the launcher origin. A shortcut holding the OS owner's credential issues a one-use ticket.
// Only the hash of a browser's credential is kept, in memory: a browser keeps its credential in storage its origin's
// port reaches, a port another program may take while Skalet is away, and what it finds there opens nothing once
// Skalet has restarted. App frames get separate, short-lived tickets bound to a port.
package owner

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"time"
)

const BrowserHeader = "X-Skalet-Browser"
const AppCookiePrefix = "skalet_frame_"

// FrameHeader carries, from an app's page, the secret its frame's origin alone keeps (OpenFrame).
const FrameHeader = "X-Skalet-Frame"
const InstallCookiePrefix = "skalet_install_"

// openingTickets bounds the one-use tickets waiting to be redeemed, each living a minute: more than the windows and
// app frames a person opens in one; and openFrames bounds the app frames' credentials, each living a day: more than
// the frames a person opens in one.
const (
	openingTickets = 128
	openFrames     = 1024
)

// browserLimit bounds the browsers paired with the owner, and the installs waiting to pair, the oldest going first:
// more than a person uses, and each request's check stays a short list.
const browserLimit = 64

type ticket struct {
	until time.Time
	scope string
}

// browserRecord is what Skalet keeps of browsers across restarts: installations waiting to pair, never a grant.
type browserRecord struct {
	Installs []installation `json:"installs,omitempty"`
	Binding  string         `json:"binding"`
}
type Browsers struct {
	listenerKey string // a fresh key for proving which app listeners belong to this running workspace
	mu          sync.Mutex
	path        string
	record      browserRecord
	browsers    []string // the hashes of the grants browsers hold, for as long as Skalet runs
	tickets     map[string]ticket
	// frames are the open app frames by the hash of their cookie, and pages by the hash of the secret their pages
	// send: an app's frames share its one cookie, the last one opened's, and each keeps its own secret.
	frames map[string]ticket
	pages  map[string]ticket
}

// BrowserStore keeps the browsers paired with the owner of gate's hash, and at path the installs waiting to pair, which
// another owner's start forgets. With no gate there is no owner to pair with, and no store.
func BrowserStore(path string, gate *Gate) (*Browsers, error) {
	if gate == nil {
		return nil, errors.New("browsers pair only with the owner, and there is no owner's gate")
	}
	b := &Browsers{listenerKey: rand.Text() + rand.Text(), path: path, tickets: map[string]ticket{}, frames: map[string]ticket{}, pages: map[string]ticket{}}
	binding := proof(gate.hash[:], "browser grant binding", 0)
	data, err := os.ReadFile(path) // #nosec G304 -- Skalet’s private browser grants file
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if len(data) > 0 {
		if err := json.Unmarshal(data, &b.record); err != nil {
			return nil, err
		}
	}
	if b.record.Binding != binding {
		b.record = browserRecord{Binding: binding}
	}
	return b, nil
}

// ListenerProof lets a browser check a listener, including one forwarded by SSH, without sending any credentials.
func (b *Browsers) ListenerProof(scope, nonce string) string {
	if b == nil || scope == "" || !isNonce(nonce) {
		return ""
	}
	return proof([]byte(b.listenerKey), "app listener\x00"+scope+"\x00"+nonce, 0)
}

func (b *Browsers) Allows(r *http.Request) bool {
	if b == nil {
		return false
	}
	raw := r.Header.Get(BrowserHeader)
	if len(raw) < 32 || len(raw) > 128 {
		return false
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.Contains(b.browsers, HashOf(raw))
}
func prune(tickets map[string]ticket) {
	for key, t := range tickets {
		if !t.until.After(time.Now()) {
			delete(tickets, key)
		}
	}
}
func (b *Browsers) Ticket(scope string) (string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	prune(b.tickets)
	if len(b.tickets) >= openingTickets {
		return "", errors.New("too many outstanding browser handoffs")
	}
	token := rand.Text() + rand.Text()
	b.tickets[HashOf(token)] = ticket{until: time.Now().Add(time.Minute), scope: scope}
	return token, nil
}

// take uses up a one-use ticket for scope. The caller holds b.mu.
func (b *Browsers) take(raw, scope string) error {
	hash := HashOf(raw)
	t, ok := b.tickets[hash]
	if !ok || !t.until.After(time.Now()) || t.scope != scope {
		return errors.New("browser handoff expired or already used")
	}
	delete(b.tickets, hash)
	return nil
}

// Redeem takes a one-use ticket for the launcher and gives the browser that brought it a grant of its own.
func (b *Browsers) Redeem(raw string) (string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if err := b.take(raw, "launcher"); err != nil {
		return "", err
	}
	return b.addBrowser(), nil
}

// OpenFrame takes a one-use ticket for an app's frame and gives it a cookie, which its pages load with, and a secret
// its pages send in FrameHeader for anything they ask of Skalet: a browser sends a cookie to every loopback port, and
// a program on another one could replay it, but the secret stays in its frame's origin. The cookie is the app's one
// (AppCookiePrefix and scope), which the app's next frame, in another window, replaces: each frame's secret still
// holds, with whichever of the app's cookies its pages send.
func (b *Browsers) OpenFrame(raw, scope string) (cookie, page string, err error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if err := b.take(raw, scope); err != nil {
		return "", "", err
	}
	prune(b.frames)
	prune(b.pages)
	if len(b.frames) >= openFrames || len(b.pages) >= openFrames {
		return "", "", errors.New("too many open app frames")
	}
	cookie, page = rand.Text()+rand.Text(), rand.Text()+rand.Text()
	open := ticket{until: time.Now().Add(24 * time.Hour), scope: scope}
	b.frames[HashOf(cookie)], b.pages[HashOf(page)] = open, open
	return cookie, page, nil
}

// Frame says whether r comes from a frame the launcher opened for scope: by its cookie, and whether r also carries
// the secret only the origin of one of scope's frames keeps.
func (b *Browsers) Frame(r *http.Request, scope string) (cookie, page bool) {
	if b == nil {
		return false, false
	}
	c, err := r.Cookie(AppCookiePrefix + scope)
	if err != nil || len(c.Value) > 128 {
		return false, false
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if t, ok := b.frames[HashOf(c.Value)]; !ok || t.scope != scope || !t.until.After(time.Now()) {
		return false, false
	}
	sent := r.Header.Get(FrameHeader)
	if sent == "" || len(sent) > 128 {
		return true, false
	}
	t, ok := b.pages[HashOf(sent)]
	return true, ok && t.scope == scope && t.until.After(time.Now())
}

// Discard all frame credentials before a request enters a third-party app, including in a Door preview.
func StripBrowser(h http.Header) {
	h.Del(BrowserHeader)
	h.Del(FrameHeader)
	lines := h.Values("Cookie")
	h.Del("Cookie")
	for _, line := range lines {
		var keep []string
		for part := range strings.SplitSeq(line, ";") {
			part = strings.TrimSpace(part)
			if !strings.HasPrefix(part, AppCookiePrefix) && !strings.HasPrefix(part, InstallCookiePrefix) {
				keep = append(keep, part)
			}
		}
		if len(keep) > 0 {
			h.Add("Cookie", strings.Join(keep, "; "))
		}
	}
}
