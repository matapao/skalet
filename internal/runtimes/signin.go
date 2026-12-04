package runtimes

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"

	"skalet.app/skalet/internal/web"
)

// Limits of a sign-in.
var (
	signInTime  = 15 * time.Minute // how long one may be left open: a person's sign-in in a browser, a second factor too
	waitForPage = 10 * time.Second // how long starting one waits for its page, and its code, before answering
)

// saidChars is how much of a sign-in's output Skalet keeps, from its end: the last lines, where a runtime says why it
// failed, and never a whole output that grows while one is left open.
const saidChars = 4000

// A sign-in's states.
const (
	waiting = "waiting"
	done    = "done"
	failed  = "failed"
)

// SignInView is what the launcher shows of a sign-in: its page, the code it shows, and how it went. Never a token.
type SignInView struct {
	Elsewhere bool    `json:"elsewhere"`
	State     string  `json:"state"` // waiting, done or failed
	URL       *string `json:"url"`
	UserCode  *string `json:"userCode"`
	TakesCode bool    `json:"takesCode"` // a code from its page goes back to it
	Error     *string `json:"error"`
}

// signIn is a runtime's own sign-in, running: it opens the browser itself and prints its page's address; a code its
// page shows goes to its input.
type signIn struct {
	d         *Driver
	elsewhere bool
	cmd       *exec.Cmd
	stdin     io.WriteCloser
	writing   sync.Mutex

	mu        sync.Mutex
	said      [2][]byte // the end of its output and of its error output
	page      string
	code      string
	state     string
	failure   string
	endedHere string        // why Skalet ended it, which is what it says then
	changed   chan struct{} // closed and replaced when its page, its code or its state changes
}

// SignIn starts a runtime's own sign-in, or gives the one under way, and waits a little for its page (and, from
// another device, its code). One runs at a time for each runtime.
func (h *Runtimes) SignIn(ctx context.Context, d *Driver, elsewhere bool) (*SignInView, error) {
	if elsewhere && d.elsewhere == nil {
		return nil, web.Fail(http.StatusBadRequest, d.Name+" signs in on this device only.")
	}
	h.mu.Lock()
	s := h.signIns[d.ID]
	if s != nil && !s.ended() && s.elsewhere != elsewhere {
		s.end("Sign-in called off.")
		s = nil
	}
	if s == nil || s.ended() {
		started, err := h.startSignIn(ctx, d, elsewhere)
		if err != nil {
			h.mu.Unlock()
			return nil, err
		}
		s = started
		h.signIns[d.ID] = s
	}
	h.mu.Unlock()
	s.wait(time.Now().Add(waitForPage), func() bool { return s.page != "" && (!s.elsewhere || s.code != "") })
	return s.view(), nil
}

func (h *Runtimes) startSignIn(ctx context.Context, d *Driver, elsewhere bool) (*signIn, error) {
	folder, err := h.prepare(d)
	if err != nil {
		return nil, err
	}
	program, _ := h.find(d)
	if program == "" {
		return nil, web.Fail(http.StatusConflict, d.Name+" isn't on this device.")
	}
	args := d.signIn
	if elsewhere {
		args = d.elsewhere
	}
	// It outlives the request that started it: it ends on its own, or on Cancel, or after signInTime.
	cmd, err := h.command(context.WithoutCancel(ctx), d, program, folder, args)
	if err != nil {
		return nil, web.Fail(http.StatusConflict, err.Error()+".")
	}
	s := &signIn{d: d, elsewhere: elsewhere, cmd: cmd, state: waiting, changed: make(chan struct{})}
	cmd.Stdout, cmd.Stderr = output{s, 0}, output{s, 1}
	groupOf(cmd)
	// What it started, a browser, may hold its output open after it ends.
	cmd.WaitDelay = 2 * time.Second
	if s.stdin, err = cmd.StdinPipe(); err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, web.Fail(http.StatusConflict, d.Name+" could not start its sign-in: "+err.Error()+".")
	}
	timer := time.AfterFunc(signInTime, func() { s.end("Sign-in left open for " + span(signInTime) + ".") })
	go func() {
		err := cmd.Wait()
		timer.Stop()
		h.ended(s, err)
	}()
	return s, nil
}

func span(d time.Duration) string {
	if d >= time.Minute {
		return fmt.Sprintf("%d min", int(d/time.Minute))
	}
	return d.String()
}

// ended records how a sign-in went. Its output stays out of the activity, which is in the data folder.
func (h *Runtimes) ended(s *signIn, err error) {
	s.mu.Lock()
	if err == nil {
		s.state = done
	} else {
		s.state = failed
		s.failure = firstOf(s.endedHere, lastLine(s.said[1]), lastLine(s.said[0]), "The sign-in ended: "+err.Error()+".")
	}
	s.wake()
	ok := s.state == done
	s.mu.Unlock()
	h.forget(s.d)
	if ok {
		h.note("signed-in", "Signed in to "+s.d.Name+".")
	} else {
		h.note("sign-in-failed", "Signing in to "+s.d.Name+" didn't finish.")
	}
}

// SendCode sends a code its page showed to a runtime's sign-in under way.
func (h *Runtimes) SendCode(d *Driver, code string) error {
	if !d.takesCode {
		return web.Fail(http.StatusBadRequest, d.Name+" takes no code: its page finishes the sign-in.")
	}
	s := h.current(d)
	if s == nil || s.ended() {
		return web.Fail(http.StatusConflict, "No sign-in to "+d.Name+" is waiting for a code.")
	}
	s.writing.Lock()
	defer s.writing.Unlock()
	_, err := io.WriteString(s.stdin, strings.TrimSpace(code)+"\n")
	return err
}

// Cancel ends a runtime's sign-in under way, and waits a little for it to end.
func (h *Runtimes) Cancel(d *Driver) error {
	s := h.current(d)
	if s == nil || s.ended() {
		return web.Fail(http.StatusConflict, "No sign-in to "+d.Name+" is under way.")
	}
	s.end("Sign-in called off.")
	s.wait(time.Now().Add(5*time.Second), func() bool { return false })
	return nil
}

// Close ends every sign-in and install under way, as Skalet stops.
func (h *Runtimes) Close() {
	h.mu.Lock()
	list := make([]*signIn, 0, len(h.signIns))
	for _, s := range h.signIns {
		list = append(list, s)
	}
	installs := make([]*install, 0, len(h.installs))
	for _, i := range h.installs {
		installs = append(installs, i)
	}
	h.mu.Unlock()
	for _, s := range list {
		s.end("Skalet stopped.")
	}
	for _, i := range installs {
		if i.ended() == "" {
			i.end("Skalet stopped.")
		}
	}
	for _, s := range list {
		s.wait(time.Now().Add(3*time.Second), func() bool { return false })
	}
	stopped := time.After(3 * time.Second)
	for _, i := range installs {
		select {
		case <-i.finished:
		case <-stopped:
			return
		}
	}
}

func (h *Runtimes) current(d *Driver) *signIn {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.signIns[d.ID]
}

func (h *Runtimes) signInView(d *Driver) *SignInView {
	if s := h.current(d); s != nil {
		return s.view()
	}
	return nil
}

func (s *signIn) wake() {
	close(s.changed)
	s.changed = make(chan struct{})
}

func (s *signIn) ended() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state != waiting
}

// end ends the sign-in, which then says why.
func (s *signIn) end(why string) {
	s.mu.Lock()
	if s.endedHere == "" {
		s.endedHere = why
	}
	running := s.state == waiting
	s.mu.Unlock()
	if running {
		killGroup(s.cmd)
	}
}

// wait returns once the sign-in has ended, or ready says so (s.mu held), or at the deadline.
func (s *signIn) wait(deadline time.Time, ready func() bool) {
	for {
		s.mu.Lock()
		finished := s.state != waiting || ready()
		changed := s.changed
		s.mu.Unlock()
		left := time.Until(deadline)
		if finished || left <= 0 {
			return
		}
		select {
		case <-changed:
		case <-time.After(left):
		}
	}
}

func (s *signIn) view() *SignInView {
	s.mu.Lock()
	defer s.mu.Unlock()
	v := &SignInView{Elsewhere: s.elsewhere, State: s.state, TakesCode: s.d.takesCode && !s.elsewhere}
	if s.page != "" {
		page := s.page
		v.URL = &page
	}
	if s.code != "" {
		code := s.code
		v.UserCode = &code
	}
	if s.failure != "" {
		failure := s.failure
		v.Error = &failure
	}
	return v
}

// output is one of a sign-in's outputs: it keeps the end of what was said, and looks there for the page and the code.
type output struct {
	s     *signIn
	which int
}

func (o output) Write(p []byte) (int, error) {
	s := o.s
	s.mu.Lock()
	defer s.mu.Unlock()
	s.said[o.which] = append(s.said[o.which], p...)
	if extra := len(s.said[o.which]) - saidChars; extra > 0 {
		s.said[o.which] = s.said[o.which][extra:]
	}
	said := s.said[o.which]
	if s.page == "" {
		if page := pageIn(string(said)); page != "" {
			s.page = page
			s.wake()
		}
	}
	if s.elsewhere && s.code == "" && s.d.userCode != nil {
		if m := s.d.userCode.FindStringSubmatch(stripVT(string(said))); m != nil {
			s.code = m[1]
			s.wake()
		}
	}
	return len(p), nil
}

// pageIn is a sign-in page's address in what a runtime said: https, up to the first space,
// control character (a terminal link's own, as Claude Code wraps it: OSC 8), quote or closing bracket. Until one of
// those comes, the rest may still be on its way. One that carries a user or a password is refused.
func pageIn(text string) string {
	for at := 0; ; {
		i := strings.Index(text[at:], "https://")
		if i < 0 {
			return ""
		}
		start := at + i
		length := strings.IndexFunc(text[start:], endsPage)
		if length < 0 {
			return "" // still on its way
		}
		page := text[start : start+length]
		at = start + length
		if u, err := url.Parse(page); err == nil && u.Scheme == "https" && u.Host != "" && u.User == nil {
			return page
		}
	}
}

func endsPage(r rune) bool {
	return unicode.IsSpace(r) || r < 0x20 || r == 0x7f || strings.ContainsRune("\"'`)]}>", r)
}

// vt are a terminal's control sequences: CSI (colours) with its parameter, intermediate and final bytes, OSC (titles,
// links) to its BEL or ST, and the other two-byte escapes.
var vt = regexp.MustCompile(`\x1b\[[\x30-\x3f]*[\x20-\x2f]*[\x40-\x7e]|\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)|\x1b[\x40-\x5a\x5c-\x5f]`)

func stripVT(text string) string { return vt.ReplaceAllString(text, "") }

// lastLine is the last line said, without a terminal's control sequences, at most 300 bytes.
func lastLine(said []byte) string {
	lines := strings.Split(strings.TrimSpace(stripVT(string(said))), "\n")
	for _, line := range slices.Backward(lines) {
		if line = strings.TrimSpace(line); line != "" {
			if len(line) > 300 {
				line = strings.ToValidUTF8(line[:300], "") // not half a character at the cut
			}
			return line
		}
	}
	return ""
}
