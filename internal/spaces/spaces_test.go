package spaces

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"skalet.app/skalet/internal/manifest"
	"skalet.app/skalet/internal/ws"
)

func sharedState() *string { id := "shared-state-v1"; return &id }

func TestHelloTheFirstStateAndSharedState(t *testing.T) {
	r := newRig(t, testApp(manifest.Limits{}))
	space := r.open(t, Open{Rules: sharedState(), Listener: "main"})
	a, b := dial(t, r), dial(t, r)
	welcome := a.hello(space, "Kari", Participant, "leader.v1", "time.v1", "unknown.v9")
	member, _ := welcome["member"].(map[string]any)
	if member["n"] != 1.0 || member["role"] != Participant || welcome["leader"] != 1.0 {
		t.Fatal(welcome)
	}
	features := strings.Join(toStrings(welcome["features"]), ",")
	if features != "members.v1,state.v1,leader.v1,time.v1" {
		t.Fatalf("features %s", features)
	}
	b.hello(space, "Ola", Participant)
	a.notify("space.act", map[string]any{"seq": 1, "action": map[string]any{"x": 1}})
	state := b.expect(func(m map[string]any) bool {
		return m["method"] == "space.state" && strings.Contains(asJSON(params(m)["state"]), `"x":1`)
	})
	if params(state)["ack"] != 0.0 {
		t.Fatal("b's own ack is 0:", state)
	}
	// The same seq again is stale; a value that isn't compact JSON is refused, then resynced.
	a.notify("space.act", map[string]any{"seq": 1, "action": 2})
	if p := params(a.expect(method("space.rejected"))); p["code"] != "stale-action" {
		t.Fatal(p)
	}
	a.notify("space.act", map[string]any{"seq": 2, "action": json.RawMessage(strings.Repeat("[", 20) + strings.Repeat("]", 20))})
	if p := params(a.expect(method("space.rejected"))); p["code"] != "invalid-action" {
		t.Fatal(p)
	}
}

func TestResumeKeepsTheMemberAndItsAck(t *testing.T) {
	r := newRig(t, testApp(manifest.Limits{}))
	space := r.open(t, Open{Rules: sharedState(), Listener: "main"})
	a := dial(t, r)
	welcome := a.hello(space, "Kari", Participant)
	a.notify("space.act", map[string]any{"seq": 5, "action": "here"})
	a.expect(func(m map[string]any) bool { return m["method"] == "space.state" && params(m)["ack"] == 5.0 })
	a.conn.CloseNow()
	again := dial(t, r)
	again.request("space.hello", map[string]any{"protocol": 1, "space": space.ID,
		"credential": map[string]any{"resume": welcome["resume"]}})
	result, _ := again.expect(answer)["result"].(map[string]any)
	member, _ := result["member"].(map[string]any)
	if result["ack"] != 5.0 || member["n"] != 1.0 {
		t.Fatal(result)
	}
}

func TestCapacityAndObservers(t *testing.T) {
	r := newRig(t, testApp(manifest.Limits{}))
	space := r.open(t, Open{Rules: sharedState(), Listener: "main", Members: &OpenMembers{Participants: 1, Observers: 1}})
	dial(t, r).hello(space, "First", Participant)
	full := dial(t, r)
	full.request("space.hello", map[string]any{"protocol": 1, "space": space.ID,
		"credential": map[string]any{"invite": space.invite, "name": "Second", "role": Participant}})
	if reply := full.expect(answer); !strings.Contains(asJSON(reply["error"]), `"full"`) {
		t.Fatal(reply)
	}
	watcher := dial(t, r)
	watcher.hello(space, "Watcher", Observer)
	watcher.notify("space.act", map[string]any{"seq": 1, "action": 1})
	if p := params(watcher.expect(method("space.rejected"))); p["code"] != "forbidden" {
		t.Fatal(p)
	}
}

func TestTheLeaderRoleMovesOn(t *testing.T) {
	r := newRig(t, testApp(manifest.Limits{}))
	space := r.open(t, Open{Listener: "main"})
	a, b := dial(t, r), dial(t, r)
	a.hello(space, "A", Participant, "leader.v1")
	b.hello(space, "B", Participant, "leader.v1")
	a.request("space.leave", nil)
	if p := params(b.expect(method("space.leader"))); p["leader"] != 2.0 {
		t.Fatal(p)
	}
}

func TestMessagesReachTheirMembersTaggedWithTheSender(t *testing.T) {
	r := newRig(t, testApp(manifest.Limits{}))
	space := r.open(t, Open{Listener: "main"})
	a, b, c := dial(t, r), dial(t, r), dial(t, r)
	a.hello(space, "A", Participant, "leader.v1")
	b.hello(space, "B", Participant)
	c.hello(space, "C", Observer)
	a.notify("space.send", map[string]any{"to": "all", "channel": 3, "data": map[string]int{"x": 1}})
	for _, other := range []*client{b, c} {
		if p := params(other.expect(method("space.message"))); p["from"] != 1.0 || p["channel"] != 3.0 {
			t.Fatal(p)
		}
	}
	c.notify("space.send", map[string]any{"to": "leader", "channel": 4, "data": "to the leader"})
	if p := params(a.expect(method("space.message"))); p["from"] != 3.0 || p["data"] != "to the leader" {
		t.Fatal(p)
	}
	b.notify("space.send", map[string]any{"to": 3, "channel": 5, "data": true})
	if p := params(c.expect(method("space.message"))); p["from"] != 2.0 || p["channel"] != 5.0 {
		t.Fatal(p)
	}
}

func TestTheBinaryLaneRoutesAndTagsTheSender(t *testing.T) {
	r := newRig(t, testApp(manifest.Limits{}))
	space := r.open(t, Open{Listener: "main", Binary: true})
	a, b, c := dial(t, r, ProtocolBin), dial(t, r, ProtocolBin), dial(t, r, ProtocolJSON)
	a.hello(space, "A", Participant, "bin.v1", "leader.v1")
	b.hello(space, "B", Participant, "bin.v1")
	c.hello(space, "C", Participant, "bin.v1") // asked for, but its connection has no binary lane
	frame := appendMessage([]byte{0}, 16, peerAll, []byte("hello"), false)
	frame = appendMessage(frame, 17, 2, []byte("only b"), true)
	if err := a.conn.WriteBinary(frame, time.Now().Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		b.mu.Lock()
		got := len(b.binary)
		b.mu.Unlock()
		if got > 0 || time.Now().After(deadline) {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.binary) != 1 {
		t.Fatal("b got", len(b.binary), "frames")
	}
	messages, err := readFrame(b.binary[0], 1<<20)
	if err != nil || len(messages) != 2 || messages[0].peer != 1 || string(messages[0].payload) != "hello" ||
		messages[1].channel != 17 || !messages[1].unreliable {
		t.Fatalf("%+v %v", messages, err)
	}
	if code := sendBinaryOnJSON(t, c); code != ws.CloseUnsupported {
		t.Fatal("a binary frame on the JSON subprotocol closed with", code)
	}
}

func sendBinaryOnJSON(t *testing.T, c *client) int {
	t.Helper()
	_ = c.conn.WriteBinary([]byte{0}, time.Now().Add(time.Second))
	select {
	case <-c.closed:
	case <-time.After(3 * time.Second):
		t.Fatal("still open")
	}
	return c.conn.PeerCloseCode()
}

func TestAnAwayMemberKeepsReliableMessagesForItsReturn(t *testing.T) {
	r := newRig(t, testApp(manifest.Limits{}))
	space := r.open(t, Open{Listener: "main", Binary: true})
	a, b := dial(t, r, ProtocolBin), dial(t, r, ProtocolBin)
	a.hello(space, "A", Participant, "bin.v1")
	welcome := b.hello(space, "B", Participant, "bin.v1")
	b.conn.CloseNow()
	a.expect(func(m map[string]any) bool {
		return m["method"] == "space.members" && strings.Contains(asJSON(m), `"away":true`)
	})
	frame := appendMessage([]byte{0}, 16, 2, []byte("kept"), false)
	frame = appendMessage(frame, 16, 2, []byte("dropped"), true)
	_ = a.conn.WriteBinary(frame, time.Now().Add(time.Second))
	time.Sleep(100 * time.Millisecond)
	back := dial(t, r, ProtocolBin)
	back.request("space.hello", map[string]any{"protocol": 1, "space": space.ID,
		"credential": map[string]any{"resume": welcome["resume"]}, "features": []string{"bin.v1"}})
	back.expect(answer)
	deadline := time.Now().Add(3 * time.Second)
	for {
		back.mu.Lock()
		frames := append([][]byte{}, back.binary...)
		back.mu.Unlock()
		if len(frames) > 0 {
			messages, _ := readFrame(frames[0], 1<<20)
			if len(messages) != 1 || string(messages[0].payload) != "kept" {
				t.Fatalf("%+v", messages)
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("the kept message never came")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestTooManyMessagesClose(t *testing.T) {
	r := newRig(t, testApp(manifest.Limits{MessagesPerSecond: 5}))
	space, err := r.k.Open(testApp(manifest.Limits{MessagesPerSecond: 5}), Open{Rules: sharedState(), Listener: "main"}, "owner")
	if err != nil {
		t.Fatal(err)
	}
	a := dial(t, r)
	a.hello(space, "A", Participant)
	for i := 1; i <= 10; i++ {
		_ = a.conn.Write([]byte(`{"jsonrpc":"2.0","method":"space.act","params":{"seq":`+itoa(i)+`,"action":1}}`), time.Now().Add(time.Second))
	}
	select {
	case <-a.closed:
	case <-time.After(3 * time.Second):
		t.Fatal("still open after too many messages")
	}
	if a.conn.PeerCloseCode() != ClosePolicy {
		t.Fatal(a.conn.PeerCloseCode())
	}
}

func TestOtherOriginsAreRefused(t *testing.T) {
	r := newRig(t, testApp(manifest.Limits{}))
	if _, err := ws.Dial(context.Background(), r.address, "http://127.0.0.1:1", []string{ProtocolJSON}, 1<<20); err == nil {
		t.Fatal("another origin reached the space")
	}
	if _, err := ws.Dial(context.Background(), r.address, "", []string{"chat"}, 1<<20); err == nil {
		t.Fatal("a WebSocket without Spaces' subprotocols was taken")
	}
	conn, err := ws.Dial(context.Background(), r.address, "null", []string{ProtocolJSON}, 1<<20)
	if err != nil {
		t.Fatal("a sandboxed frame's opaque origin was refused:", err)
	}
	conn.CloseNow()
}

func toStrings(value any) []string {
	list, _ := value.([]any)
	out := []string{}
	for _, item := range list {
		if text, ok := item.(string); ok {
			out = append(out, text)
		}
	}
	return out
}

func asJSON(value any) string {
	data, _ := json.Marshal(value)
	return string(data)
}

func itoa(n int) string { data, _ := json.Marshal(n); return string(data) }

func TestJSONMessagesAndBinaryFramesHaveBudgetsOfTheirOwn(t *testing.T) {
	app := testApp(manifest.Limits{MessagesPerSecond: 5})
	r := newRig(t, app)
	space, failure := r.k.Open(app, Open{Listener: "main", Binary: true}, "owner")
	if failure != nil {
		t.Fatal(failure)
	}
	a := dial(t, r, ProtocolBin)
	a.hello(space, "A", Participant, "bin.v1")
	// Far more binary frames than JSON messages a second: the frames count apart.
	for i := 0; i < 100; i++ {
		_ = a.conn.WriteBinary(appendMessage([]byte{0}, 16, 1, []byte{byte(i)}, false), time.Now().Add(time.Second))
	}
	a.request("space.resync", nil)
	a.expect(answer)
	select {
	case <-a.closed:
		t.Fatal("closed by binary frames that are within their own budget:", a.conn.PeerCloseCode())
	case <-time.After(100 * time.Millisecond):
	}
	// Past the binary lane's own budget, the connection closes.
	for i := 0; i < binaryFramesPerSecond; i++ {
		_ = a.conn.WriteBinary([]byte{0}, time.Now().Add(time.Second))
	}
	select {
	case <-a.closed:
	case <-time.After(3 * time.Second):
		t.Fatal("still open past the binary frames' budget")
	}
	if a.conn.PeerCloseCode() != ClosePolicy {
		t.Fatal(a.conn.PeerCloseCode())
	}
}

func TestAMessageToItsOwnSenderReachesIt(t *testing.T) {
	r := newRig(t, testApp(manifest.Limits{}))
	space := r.open(t, Open{Listener: "main", Binary: true})
	a, b := dial(t, r, ProtocolBin), dial(t, r, ProtocolBin)
	a.hello(space, "A", Participant, "bin.v1", "leader.v1")
	b.hello(space, "B", Participant, "bin.v1")
	a.notify("space.send", map[string]any{"to": "leader", "channel": 1, "data": "to the leader, which is a"})
	a.notify("space.send", map[string]any{"to": 1, "channel": 2, "data": "to a's own number"})
	a.notify("space.send", map[string]any{"to": "all", "channel": 3, "data": "to everyone else"})
	for _, channel := range []float64{1, 2} {
		if p := params(a.expect(method("space.message"))); p["from"] != 1.0 || p["channel"] != channel {
			t.Fatal(p)
		}
	}
	if p := params(b.expect(method("space.message"))); p["channel"] != 3.0 {
		t.Fatal(p)
	}
	frame := appendMessage([]byte{0}, 16, peerLeader, []byte("leader"), false)
	frame = appendMessage(frame, 17, 1, []byte("own"), false)
	frame = appendMessage(frame, 18, peerAll, []byte("all"), false)
	_ = a.conn.WriteBinary(frame, time.Now().Add(time.Second))
	for _, c := range []*client{a, b} {
		deadline := time.Now().Add(3 * time.Second)
		for {
			c.mu.Lock()
			frames := append([][]byte{}, c.binary...)
			c.mu.Unlock()
			if len(frames) > 0 {
				messages, err := readFrame(frames[0], 1<<20)
				if err != nil || len(messages) == 0 {
					t.Fatal("not a frame of messages:", err)
				}
				got := []string{}
				for _, m := range messages {
					if m.peer != 1 {
						t.Fatal("not tagged with its sender:", m.peer)
					}
					got = append(got, string(m.payload))
				}
				if want := map[*client]string{a: "leader,own", b: "all"}[c]; strings.Join(got, ",") != want {
					t.Fatalf("%v, want %s", got, want)
				}
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("no frame came")
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
}

func TestAMemberBackHearsItsWelcomeBeforeWhatWaitedForIt(t *testing.T) {
	r := newRig(t, testApp(manifest.Limits{}))
	space := r.open(t, Open{Listener: "main", Binary: true})
	a, b := dial(t, r, ProtocolBin), dial(t, r, ProtocolBin)
	a.hello(space, "A", Participant, "bin.v1")
	welcome := b.hello(space, "B", Participant, "bin.v1")
	b.conn.CloseNow()
	a.expect(func(m map[string]any) bool {
		return m["method"] == "space.members" && strings.Contains(asJSON(m), `"away":true`)
	})
	_ = a.conn.WriteBinary(appendMessage([]byte{0}, 16, 2, []byte("kept"), false), time.Now().Add(time.Second))
	time.Sleep(100 * time.Millisecond)
	back := dial(t, r, ProtocolBin)
	back.request("space.hello", map[string]any{"protocol": 1, "space": space.ID,
		"credential": map[string]any{"resume": welcome["resume"]}, "features": []string{"bin.v1"}})
	deadline := time.Now().Add(3 * time.Second)
	for {
		back.mu.Lock()
		kinds := append([]string{}, back.kinds...)
		back.mu.Unlock()
		if len(kinds) >= 3 {
			if strings.Join(kinds[:3], ",") != "answer,space.state,binary" {
				t.Fatal(kinds)
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatal(kinds)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestAHandoverMovesAMembersPlaceToAnotherPage(t *testing.T) {
	r := newRig(t, testApp(manifest.Limits{}))
	space := r.open(t, Open{Listener: "main"})
	laptop := dial(t, r)
	welcome := laptop.hello(space, "Kari", Participant)
	member, _ := welcome["member"].(map[string]any)
	id, _ := member["id"].(string)
	resume, _ := welcome["resume"].(string)
	ticket, err := space.Handover(id, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	// The TV takes the place over: the same member, its number and name.
	tv := dial(t, r)
	tv.request("space.hello", map[string]any{"protocol": 1, "space": space.ID, "credential": map[string]any{"ticket": ticket},
		"features": []string{}})
	reply := tv.expect(answer)
	result, _ := reply["result"].(map[string]any)
	took, _ := result["member"].(map[string]any)
	if took["id"] != id || took["n"] != member["n"] || took["name"] != "Kari" || result["resume"] == resume {
		t.Fatalf("the TV got %v, with resume %v", took, result["resume"])
	}
	select {
	case <-laptop.closed:
	case <-time.After(3 * time.Second):
		t.Fatal("the laptop's page kept the place")
	}
	if code := laptop.conn.PeerCloseCode(); code != CloseReplaced {
		t.Fatal("the laptop's page closed with", code)
	}
	space.mu.Lock()
	members := len(space.members)
	space.mu.Unlock()
	if members != 1 {
		t.Fatal("a hand-over took a place of its own:", members)
	}
	// The laptop's resume token is gone with the place, and the ticket was for once.
	again := dial(t, r)
	again.request("space.hello", map[string]any{"protocol": 1, "space": space.ID, "credential": map[string]any{"resume": resume},
		"features": []string{}})
	if refused := again.expect(answer); refused["error"] == nil {
		t.Fatal("the old resume token took the place back:", refused)
	}
	if _, err := space.Handover("nobody", time.Minute); err == nil {
		t.Fatal("a hand-over for no member")
	}
}
