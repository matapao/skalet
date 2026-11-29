package spaces

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"skalet.app/skalet/internal/jsonrpc"
	"skalet.app/skalet/internal/manifest"
)

// ask sends a request and returns its result, failing the test on an error.
func (c *client) ask(method string) map[string]any {
	c.t.Helper()
	c.request(method, nil)
	reply := c.expect(answer)
	result, ok := reply["result"].(map[string]any)
	if !ok {
		c.t.Fatalf("%s failed: %v", method, reply)
	}
	return result
}

// helloWith says hello with a credential alone: a ticket or a resume token.
func (c *client) helloWith(space *Space, credential map[string]any) map[string]any {
	c.t.Helper()
	c.request("space.hello", map[string]any{"protocol": 1, "space": space.ID, "credential": credential,
		"features": []string{}})
	return c.expect(answer)
}

func TestAHandoverMovesAMembersPlaceToAnotherPage(t *testing.T) {
	r := newRig(t, testApp(manifest.Limits{}))
	space := r.open(t, Open{Listener: "main"})
	laptop := dial(t, r)
	welcome := laptop.hello(space, "Kari", Participant)
	member, _ := welcome["member"].(map[string]any)
	id, _ := member["id"].(string)
	resume, _ := welcome["resume"].(string)
	replaced, err := space.Handover(id, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	ticket, err := space.Handover(id, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	// A new hand-over replaces the one before.
	if refused := dial(t, r).helloWith(space, map[string]any{"ticket": replaced}); refused["error"] == nil {
		t.Fatal("a replaced hand-over took the place:", refused)
	}
	// The TV takes the place over: the same member, its number and name.
	tv := dial(t, r)
	result, _ := tv.helloWith(space, map[string]any{"ticket": ticket})["result"].(map[string]any)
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
	if refused := dial(t, r).helloWith(space, map[string]any{"resume": resume}); refused["error"] == nil {
		t.Fatal("the old resume token took the place back:", refused)
	}
	if refused := dial(t, r).helloWith(space, map[string]any{"ticket": ticket}); refused["error"] == nil {
		t.Fatal("a hand-over took the place twice:", refused)
	}
	if _, err := space.Handover("nobody", time.Minute); err == nil {
		t.Fatal("a hand-over for no member")
	}
}

func TestAPageHandsItsOwnPlaceOver(t *testing.T) {
	r := newRig(t, testApp(manifest.Limits{}))
	space := r.open(t, Open{Listener: "main"})
	laptop := dial(t, r)
	welcome := laptop.hello(space, "Kari", Participant, "handover.v1", "proof.v1")
	if features, _ := json.Marshal(welcome["features"]); !strings.Contains(string(features), `"handover.v1","proof.v1"`) {
		t.Fatal("the features:", string(features))
	}
	member, _ := welcome["member"].(map[string]any)
	// Only a member whose hello asked for it hands over.
	other := dial(t, r)
	other.hello(space, "Ola", Participant)
	other.request("space.handover", nil)
	if refused := other.expect(answer); refused["error"] == nil {
		t.Fatal("a hand-over without handover.v1:", refused)
	}
	first, _ := laptop.ask("space.handover")["ticket"].(string)
	handed := laptop.ask("space.handover")
	ticket, _ := handed["ticket"].(string)
	if handed["link"] != "http://127.0.0.1:1/#skalet.space="+space.ID+"&skalet.ticket="+ticket || ticket == first {
		t.Fatal("the hand-over:", handed)
	}
	proof, _ := laptop.ask("space.proof")["proof"].(string)
	if refused := dial(t, r).helloWith(space, map[string]any{"ticket": first}); refused["error"] == nil {
		t.Fatal("the hand-over asked for first still took the place:", refused)
	}
	tv := dial(t, r)
	result, _ := tv.helloWith(space, map[string]any{"ticket": ticket})["result"].(map[string]any)
	if took, _ := result["member"].(map[string]any); took["id"] != member["id"] || took["n"] != member["n"] {
		t.Fatal("the TV got", took)
	}
	select {
	case <-laptop.closed:
	case <-time.After(3 * time.Second):
		t.Fatal("the laptop's page kept the place")
	}
	// What the laptop's page had proves nothing now.
	if _, ok := space.Proven(proof); ok {
		t.Fatal("a proof outlived its page's hand-over")
	}
}

func TestAProofTellsTheAppsServiceWhichMemberAPageIs(t *testing.T) {
	app := testApp(manifest.Limits{})
	r := newRig(t, app)
	local, err := r.k.Listen(context.Background(), t.TempDir(), fakeApps{app}, func() string { return "" })
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(local.Close)
	svc := connect(t, local, "test")
	space := r.open(t, Open{Listener: "main"})
	page := dial(t, r)
	welcome := page.hello(space, "Kari", Participant, "proof.v1")
	self, _ := welcome["member"].(map[string]any)
	check := func(proof string) *jsonrpc.Message {
		return svc.call("space.member", map[string]any{"space": space.ID, "proof": proof})
	}
	proof, _ := page.ask("space.proof")["proof"].(string)
	reply := check(proof)
	var got struct {
		Member MemberInfo `json:"member"`
	}
	if reply.Error != nil || json.Unmarshal(reply.Result, &got) != nil || got.Member.ID != self["id"] ||
		got.Member.Name != "Kari" || got.Member.N != 1 || !got.Member.Connected {
		t.Fatal(reply.Error, string(reply.Result))
	}
	expired := func(reply *jsonrpc.Message) bool { return reply.Error != nil && reply.Error.Data.Code == "expired" }
	if again := check(proof); !expired(again) {
		t.Fatal("a proof proved twice:", string(again.Result))
	}
	if forged := check(secret()); !expired(forged) {
		t.Fatal("a made-up proof proved something")
	}
	// Eight wait at a time: the ninth sends the oldest away.
	proofs := []string{}
	for range proofsPerMember + 1 {
		next, _ := page.ask("space.proof")["proof"].(string)
		proofs = append(proofs, next)
	}
	if oldest := check(proofs[0]); !expired(oldest) {
		t.Fatal("the oldest of nine stayed")
	}
	if newest := check(proofs[proofsPerMember]); newest.Error != nil {
		t.Fatal(newest.Error)
	}
	// One that ran out proves nothing.
	space.mu.Lock()
	for _, m := range space.members {
		for i := range m.proofs {
			m.proofs[i].expires = time.Now().Add(-time.Second)
		}
	}
	space.mu.Unlock()
	if late := check(proofs[1]); !expired(late) {
		t.Fatal("an expired proof proved something")
	}
}

func TestAnAppsServiceChoosesASpacesCode(t *testing.T) {
	app := testApp(manifest.Limits{})
	app.Spaces.Rules = []string{"counter-v1"}
	r := newRig(t, app)
	local, err := r.k.Listen(context.Background(), t.TempDir(), fakeApps{app}, func() string { return "" })
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(local.Close)
	svc := connect(t, local, "test")
	open := func(code any, rules any) (Opened, *jsonrpc.Error) {
		reply := svc.call("space.open", map[string]any{"rules": rules, "listener": "guests", "code": code})
		var opened Opened
		_ = json.Unmarshal(reply.Result, &opened)
		return opened, reply.Error
	}
	opened, failure := open("WXYZ", nil)
	if failure != nil || opened.Code == nil || *opened.Code != "WXYZ" {
		t.Fatal(failure, opened)
	}
	if found, failure := r.k.ByCode("wx-yz", "192.168.1.20"); failure != nil || found.ID != opened.Space {
		t.Fatal("the door didn't find the code:", failure)
	}
	// Another space with the same code is refused: the rules made for it go again.
	if reply := svc.call("rules.provide", map[string]any{"ids": []string{"counter-v1"}}); reply.Error != nil {
		t.Fatal(reply.Error)
	}
	svc.id++
	svc.write(jsonrpc.Request(svc.id, "space.open", map[string]any{"rules": "counter-v1", "listener": "guests", "code": "WXYZ"}))
	create := svc.next(func(m *jsonrpc.Message) bool { return m.Method == "rules.create" })
	svc.write(jsonrpc.Result(create.ID, map[string]any{}))
	svc.next(func(m *jsonrpc.Message) bool { return m.Method == "rules.dispose" })
	if refused := svc.next(func(m *jsonrpc.Message) bool { return m.Method == "" }); refused.Error == nil ||
		refused.Error.Code != -32017 || refused.Error.Data.Code != "taken" {
		t.Fatal("a second space took a code in use:", refused.Error)
	}
	if _, failure := open("WXY0", nil); failure == nil {
		t.Fatal("a code with a 0 in it")
	}
	if picked, failure := open(true, nil); failure != nil || picked.Code == nil || len(*picked.Code) != 4 {
		t.Fatal("no code was picked:", failure)
	}
	// A page doesn't choose a code: only the app's service does.
	if _, failure := r.k.Open(app, Open{Listener: "main", Code: OpenCode{Chosen: "ABCD"}}, "owner"); failure == nil ||
		failure.Data.Code != "forbidden" {
		t.Fatal("a page chose a code:", failure)
	}
	var code Open
	if json.Unmarshal([]byte(`{"rules":null,"listener":"main","code":true}`), &code) != nil || !code.Code.Picked {
		t.Fatal("code: true", code.Code)
	}
}
