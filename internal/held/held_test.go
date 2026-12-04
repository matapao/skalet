package held

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

var at = time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)

func sample(app, folder string) Call {
	return Call{App: app, Folder: folder, Tool: "gw___mail__send", Connector: "mail", Name: "send", Revision: "r1", Arguments: json.RawMessage(`{"to":"sample@example.invalid"}`)}
}

func open(t *testing.T, dir string) *Store {
	t.Helper()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// A call approved from two windows at once goes once: only the answer that moved it from pending sends, and the same
// answer again is what was done, never a second send.
func TestAnApprovedCallGoesOnce(t *testing.T) {
	s := open(t, filepath.Join(t.TempDir(), "held"))
	c, err := s.Hold(sample("notes", "report:7"), at)
	if err != nil {
		t.Fatal(err)
	}
	var sends sync.WaitGroup
	var mu sync.Mutex
	sent := 0
	for range 8 {
		sends.Go(func() {
			if _, send, err := s.Decide(c.ID, true, nil, at); err == nil && send {
				mu.Lock()
				sent++
				mu.Unlock()
			}
		})
	}
	sends.Wait()
	if sent != 1 {
		t.Fatalf("approved %d times", sent)
	}
	out, _ := s.Get(c.ID)
	if out.Status != Sending || out.Attempt == "" {
		t.Fatal("the attempt was not recorded before sending", out.Status)
	}
	if shown := out.Shown(); shown.Attempt != "" || shown.ID != out.ID || out.Attempt == "" {
		t.Fatal("a call was shown with the attempt only its sender closes")
	}
	if _, _, err := s.Decide(c.ID, false, nil, at); !errors.Is(err, ErrDecided) {
		t.Fatal("declined a call already going", err)
	}
	if _, err := s.Delivered(c.ID, "another attempt", Answered, nil, at); !errors.Is(err, ErrDecided) {
		t.Fatal("another attempt closed this one", err)
	}
	done, err := s.Delivered(c.ID, out.Attempt, Answered, json.RawMessage(`{"content":[]}`), at)
	if err != nil || done.Status != Sent || string(done.Result) != `{"content":[]}` || done.Attempt != "" {
		t.Fatal(done, err)
	}
	if _, send, err := s.Decide(c.ID, true, nil, at); err != nil || send {
		t.Fatal("approving a sent call again sent it", send, err)
	}
}

// A restart that finds an attempt still recorded makes the call uncertain, on disk, and nothing sends it again; the
// person's word ends it, sending nothing.
func TestARestartMidSendIsUncertainAndNeverResent(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "held")
	s := open(t, dir)
	c, err := s.Hold(sample("notes", ""), at)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Decide(c.ID, true, nil, at); err != nil {
		t.Fatal(err)
	}
	again := open(t, dir)
	got, ok := again.Get(c.ID)
	if !ok || got.Status != Uncertain || got.Attempt != "" {
		t.Fatal("a call that may have left was not uncertain after a restart", got.Status)
	}
	if _, send, err := again.Decide(c.ID, true, nil, at); err != nil || send {
		t.Fatal("an uncertain call was sent again", send, err)
	}
	third := open(t, dir)
	if got, _ := third.Get(c.ID); got.Status != Uncertain {
		t.Fatal("uncertainty did not last", got.Status)
	}
	settled, err := third.Settle(c.ID, false, at)
	if err != nil || settled.Status != NotSent || !settled.Settled {
		t.Fatal(settled, err)
	}
	if _, err := third.Settle(c.ID, true, at); !errors.Is(err, ErrSettled) {
		t.Fatal("settled twice", err)
	}
}

// What came of an attempt: refused is not sent, unknown is uncertain, and a reply too large or not JSON is still sent,
// without the reply.
func TestAnAttemptsOutcome(t *testing.T) {
	s := open(t, filepath.Join(t.TempDir(), "held"))
	outcome := func(o Outcome, result string) Call {
		t.Helper()
		c, err := s.Hold(sample("notes", ""), at)
		if err != nil {
			t.Fatal(err)
		}
		c, _, err = s.Decide(c.ID, true, nil, at)
		if err != nil {
			t.Fatal(err)
		}
		c, err = s.Delivered(c.ID, c.Attempt, o, json.RawMessage(result), at)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	if c := outcome(Refused, ""); c.Status != NotSent || c.EndedAt == nil {
		t.Fatal(c.Status)
	}
	if c := outcome(Unknown, ""); c.Status != Uncertain || c.EndedAt != nil {
		t.Fatal(c.Status)
	}
	if c := outcome(Answered, "not json"); c.Status != Sent || c.Result != nil {
		t.Fatal(c.Status, string(c.Result))
	}
	declined, _ := s.Hold(sample("notes", ""), at)
	if c, send, err := s.Decide(declined.ID, false, nil, at); err != nil || send || c.Status != Declined {
		t.Fatal(c.Status, send, err)
	}
	if _, _, err := s.Decide(declined.ID, true, nil, at); !errors.Is(err, ErrDecided) {
		t.Fatal("approved a declined call", err)
	}
}

// An app sees its own calls, by task when it asks; a runaway agent holds no more than maxPendingApp; finished calls
// are kept to maxKeptApp, the oldest going first; and a removed app's calls go, but one still out.
func TestAnAppsHeldCalls(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "held")
	s := open(t, dir)
	for i := range maxPendingApp {
		task := "a"
		if i%2 == 1 {
			task = "b"
		}
		if _, err := s.Hold(sample("notes", task), at.Add(time.Duration(i)*time.Second)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.Hold(sample("notes", "a"), at); !errors.Is(err, ErrFull) {
		t.Fatal("held past the limit", err)
	}
	if _, err := s.Hold(sample("other", "a"), at); err != nil {
		t.Fatal("one app's runaway stopped another's", err)
	}
	if n := len(s.List("notes", "b")); n != maxPendingApp/2 {
		t.Fatal(n)
	}
	if list := s.List("other", ""); len(list) != 1 || list[0].App != "other" {
		t.Fatal(list)
	}
	all := s.List("", "")
	if len(all) != maxPendingApp+1 || !all[0].HeldAt.Equal(at) {
		t.Fatal("not every app's, oldest first")
	}
	first := s.List("notes", "")[0]
	for _, c := range s.List("notes", "") {
		if _, _, err := s.Decide(c.ID, false, nil, c.HeldAt); err != nil {
			t.Fatal(err)
		}
	}
	for i := range maxKeptApp {
		c, err := s.Hold(sample("notes", "c"), at.Add(time.Hour+time.Duration(i)*time.Second))
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := s.Decide(c.ID, false, nil, at); err != nil {
			t.Fatal(err)
		}
	}
	if n := len(s.List("notes", "")); n != maxKeptApp {
		t.Fatal("kept", n)
	}
	if _, ok := s.Get(first.ID); ok {
		t.Fatal("the oldest finished call was kept")
	}
	if _, err := os.Stat(filepath.Join(dir, first.ID+".json")); !os.IsNotExist(err) {
		t.Fatal("the oldest finished call stayed on disk")
	}
	out, _ := s.Hold(sample("other", ""), at)
	if _, _, err := s.Decide(out.ID, true, nil, at); err != nil {
		t.Fatal(err)
	}
	if err := s.Forget("other", ""); err != nil {
		t.Fatal(err)
	}
	if list := s.List("other", ""); len(list) != 1 || list[0].ID != out.ID {
		t.Fatal("forgot a call still out, or kept one that wasn't", list)
	}
}

// Two tabs preparing the same call under the app's key hold it once; an approval may give what goes instead of the
// arguments asked for, and the record keeps both.
func TestAKeyedCallIsHeldOnceAndGoesAsApproved(t *testing.T) {
	s := open(t, filepath.Join(t.TempDir(), "held"))
	asked := sample("notes", "report:7")
	asked.Key = "card:42"
	first, err := s.Hold(asked, at)
	if err != nil {
		t.Fatal(err)
	}
	second, err := s.Hold(asked, at.Add(time.Second))
	if err != nil || second.ID != first.ID || len(s.List("notes", "")) != 1 {
		t.Fatal("the same keyed call was held twice", second.ID, err)
	}
	if other, err := s.Hold(Call{App: "other", Key: "card:42", Tool: "x", Arguments: json.RawMessage(`{}`)}, at); err != nil || other.ID == first.ID {
		t.Fatal("another app's key matched this app's call", err)
	}
	if _, _, err := s.Decide(first.ID, false, json.RawMessage(`{}`), at); !errors.Is(err, ErrInvalid) {
		t.Fatal("a decline carried what to send", err)
	}
	if _, _, err := s.Decide(first.ID, true, json.RawMessage(`[1]`), at); !errors.Is(err, ErrInvalid) {
		t.Fatal("approved with arguments that are not an object", err)
	}
	if got, _ := s.Get(first.ID); got.Status != Pending {
		t.Fatal("a refused approval changed the call", got.Status)
	}
	sent := json.RawMessage(`{"to":"sample@example.invalid","body":"as the card showed it"}`)
	c, send, err := s.Decide(first.ID, true, sent, at)
	if err != nil || !send || string(c.Going()) != string(sent) || string(c.Arguments) != string(asked.Arguments) {
		t.Fatal("what goes is not what was approved", string(c.Going()), err)
	}
	if again, _ := s.Hold(asked, at); again.ID != first.ID || again.Status != Sending {
		t.Fatal("holding an approved call again made a new one", again.Status)
	}
	for _, key := range []string{"bad key", strings.Repeat("k", 129)} {
		bad := sample("notes", "")
		bad.Key = key
		if _, err := s.Hold(bad, at); !errors.Is(err, ErrInvalid) {
			t.Fatal("held under an invalid key", key)
		}
	}
}

// A pending call becomes the owner's to decide when their rule tightens; one already decided stays as it was.
func TestAPendingCallBecomesTheOwners(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "held")
	s := open(t, dir)
	c, _ := s.Hold(sample("notes", ""), at)
	if got, err := s.Escalate(c.ID); err != nil || !got.Owner {
		t.Fatal(got, err)
	}
	if got, _ := open(t, dir).Get(c.ID); !got.Owner {
		t.Fatal("the owner's call was not kept as theirs")
	}
	done, _ := s.Hold(sample("notes", ""), at)
	if _, _, err := s.Decide(done.ID, false, nil, at); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Escalate(done.ID); err != nil || got.Owner {
		t.Fatal("a decided call changed hands", err)
	}
	if _, err := s.Escalate("nope"); !errors.Is(err, ErrUnknown) {
		t.Fatal(err)
	}
}

// A waiter hears a call's outcome once it has one, and the call as it is when it stops waiting first.
func TestWaitingForAHeldCallsOutcome(t *testing.T) {
	s := open(t, filepath.Join(t.TempDir(), "held"))
	c, _ := s.Hold(sample("notes", ""), at)
	short, cancel := context.WithTimeout(t.Context(), 10*time.Millisecond)
	defer cancel()
	if got, err := s.Wait(short, c.ID); err == nil || got.Status != Pending {
		t.Fatal("a wait that ran out did not say so", got.Status, err)
	}
	outcome := make(chan Call, 1)
	id := c.ID
	go func() {
		got, _ := s.Wait(t.Context(), id)
		outcome <- got
	}()
	c, _, err := s.Decide(id, true, nil, at)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Delivered(c.ID, c.Attempt, Answered, json.RawMessage(`{"ok":true}`), at); err != nil {
		t.Fatal(err)
	}
	if got := <-outcome; got.Status != Sent || string(got.Result) != `{"ok":true}` {
		t.Fatal("the waiter missed the outcome", got.Status)
	}
	if _, err := s.Wait(t.Context(), "nope"); !errors.Is(err, ErrUnknown) {
		t.Fatal(err)
	}
}

// An unreadable record stops the store rather than lose a call it could send twice; invalid calls are never held.
func TestHeldCallsRefuseWhatTheyCannotKeep(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "held")
	s := open(t, dir)
	for _, c := range []Call{{App: "notes", Tool: "x", Arguments: json.RawMessage(`{`)}, {Tool: "x", Arguments: json.RawMessage(`{}`)}, {App: "notes", Tool: "x", Arguments: make(json.RawMessage, MaxArguments+1)}} {
		if _, err := s.Hold(c, at); err == nil {
			t.Fatal("held an invalid call")
		}
	}
	c, err := s.Hold(sample("notes", ""), at)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, c.ID+".json"), []byte("{"), 0o600); err != nil { // #nosec G703 -- the test's own held record.
		t.Fatal(err)
	}
	if _, err := Open(dir); err == nil {
		t.Fatal("opened with a call it could not read")
	}
	for _, id := range []string{"", "nope"} {
		if _, _, err := s.Decide(id, true, nil, at); !errors.Is(err, ErrUnknown) {
			t.Fatal(err)
		}
	}
}

// A folder the app removed takes its calls with it, whatever became of them: one still out goes once its outcome
// comes, which the person who approved it hears. The app's other folders' calls, and another app's in a folder of the
// same name, stay.
func TestARemovedFolderTakesItsCalls(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "held")
	s := open(t, dir)
	hold := func(app, folder string) Call {
		c, err := s.Hold(sample(app, folder), at)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	hold("notes", "report:7")
	declined, out := hold("notes", "report:7"), hold("notes", "report:7")
	if _, _, err := s.Decide(declined.ID, false, nil, at); err != nil {
		t.Fatal(err)
	}
	out, _, err := s.Decide(out.ID, true, nil, at)
	if err != nil {
		t.Fatal(err)
	}
	hold("notes", "report:8")
	hold("other", "report:7")
	if err := s.Forget("notes", "report:7"); err != nil {
		t.Fatal(err)
	}
	if list := s.List("notes", "report:7"); len(list) != 1 || list[0].ID != out.ID {
		t.Fatal("forgot a call still out, or kept one that wasn't", list)
	}
	done, err := s.Delivered(out.ID, out.Attempt, Answered, json.RawMessage(`{"ok":true}`), at)
	if err != nil || done.Status != Sent {
		t.Fatal("the approver didn't hear the outcome", done.Status, err)
	}
	if _, ok := s.Get(out.ID); ok {
		t.Fatal("a forgotten call stayed after its outcome")
	}
	if _, err := os.Stat(filepath.Join(dir, out.ID+".json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("a forgotten call stayed on disk", err)
	}
	again := open(t, dir)
	if len(again.List("notes", "report:7")) != 0 || len(again.List("notes", "report:8")) != 1 || len(again.List("other", "report:7")) != 1 {
		t.Fatal("the folder's calls stayed, or others went", again.List("", ""))
	}
}
