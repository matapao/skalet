package spaces

// The contract scenarios, test/scenarios/*.json, run against the kernel: every scenario marked "go" twice, its JSON
// members once on skalet.spaces.v1.json and once on skalet.spaces.v1.bin (without bin.v1: the same JSON-RPC either
// way); its "bin" members on the binary lane, its "mcp" members as agents through the MCP door, and its "app" steps
// as the app's own server over the local socket. A file is a scenario (scenario, below), read strictly; scenarioRun
// takes its steps. The browser tests run the same files through the Spaces client (web/spaces/testing/scenarios.ts,
// whose header describes the steps): those marked "browser" against this kernel, which the browser-tests harness
// serves to the test page as an app's front does, and those marked "solo" against the page's local space. Steps the
// browser can't take (agents, the local socket, proofs) are this runner's alone.

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"skalet.app/skalet/internal/manifest"
)

type scenarioSpace struct {
	Rules        *string         `json:"rules"`
	Binary       bool            `json:"binary"`
	Participants int             `json:"participants"`
	Observers    int             `json:"observers"`
	Config       json.RawMessage `json:"config"`
}

type scenario struct {
	About   string                       `json:"about"`
	Runners []string                     `json:"runners"`
	Space   scenarioSpace                `json:"space"`
	Steps   []map[string]json.RawMessage `json:"steps"`
}

// scenarioRunners are the markers a scenario names its runners by: this file's, and the browser tests' two.
var scenarioRunners = []string{"go", "browser", "solo"}

func TestScenarios(t *testing.T) {
	files, err := filepath.Glob("../../test/scenarios/*.json")
	if err != nil || len(files) == 0 {
		t.Fatal("no scenarios in test/scenarios", err)
	}
	for _, file := range files {
		data, err := os.ReadFile(file) // #nosec G304 -- the repository's own scenarios
		if err != nil {
			t.Fatal(err)
		}
		var s scenario
		decoder := json.NewDecoder(bytes.NewReader(data))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&s); err != nil || s.About == "" || len(s.Steps) == 0 {
			t.Fatalf("%s: %v", file, err)
		}
		for _, runner := range s.Runners {
			if !slices.Contains(scenarioRunners, runner) {
				t.Fatalf("%s: no runner %q: a scenario is for %q", file, runner, scenarioRunners)
			}
		}
		if !slices.Contains(s.Runners, "go") {
			continue
		}
		name := strings.TrimSuffix(filepath.Base(file), ".json")
		for _, protocol := range []string{ProtocolJSON, ProtocolBin} {
			t.Run(name+"/"+strings.TrimPrefix(protocol, "skalet.spaces.v1."), func(t *testing.T) {
				t.Parallel()
				(&scenarioRun{t: t, s: s, protocol: protocol, actors: map[string]*actor{}}).run()
			})
		}
	}
}

type scenarioRun struct {
	t        *testing.T
	s        scenario
	protocol string // the JSON members' subprotocol
	r        *rig
	space    *Space
	actors   map[string]*actor
	app      *appServer
	door     *httptest.Server
}

func (r *scenarioRun) run() {
	r.r = newRig(r.t, testApp(manifest.Limits{}))
	o := Open{Rules: r.s.Space.Rules, Config: r.s.Space.Config, Listener: "main", Binary: r.s.Space.Binary}
	if r.s.Space.Participants > 0 || r.s.Space.Observers > 0 {
		o.Members = &OpenMembers{Participants: r.s.Space.Participants, Observers: r.s.Space.Observers}
	}
	r.space = r.r.open(r.t, o)
	for i, step := range r.s.Steps {
		if !r.step(step) {
			r.t.Fatalf("step %d: %s\n%s", i+1, compactJSON(step), r.actor(step["expect"]).describe())
		}
	}
}

func (r *scenarioRun) actor(raw json.RawMessage) *actor {
	key := text(raw)
	a := r.actors[key]
	if a == nil {
		r.t.Fatalf("no member %q joined", key)
	}
	return a
}

// step takes one step; false when an expectation never came true.
func (r *scenarioRun) step(raw map[string]json.RawMessage) bool {
	switch {
	case raw["expect"] != nil: // first: an expectation may name a binary message, as the binary step is named
		return r.expect(r.actor(raw["expect"]), raw)
	case raw["app"] != nil: // and an app's step may name a member's proof
		r.appStep(raw)
	case raw["join"] != nil:
		r.join(raw)
	case raw["act"] != nil:
		r.act(r.actor(raw["act"]), raw["action"])
	case raw["send"] != nil:
		a := r.actor(raw["send"])
		for range max(1, number(raw["times"])) {
			a.write(notification("space.send", map[string]json.RawMessage{"to": raw["to"],
				"channel": raw["channel"], "data": raw["data"]}))
		}
	case raw["binary"] != nil:
		a := r.actor(raw["binary"])
		payload := r.payload(a, raw["data"])
		for range max(1, number(raw["times"])) {
			a.writeBinary(appendMessage([]byte{0}, byte(number(raw["channel"])), peerOf(raw["to"]), payload,
				string(raw["unreliable"]) == "true")) // #nosec G115 -- channels are 0 to 255
		}
	case raw["resync"] != nil:
		a := r.actor(raw["resync"])
		var answer struct {
			Result json.RawMessage `json:"result"`
		}
		_ = json.Unmarshal(a.call("space.resync", nil), &answer)
		a.mu.Lock()
		a.takeState(answer.Result)
		a.mu.Unlock()
	case raw["leave"] != nil:
		a := r.actor(raw["leave"])
		if a.lane == "mcp" {
			a.tool("space_leave", map[string]any{})
			break
		}
		// space.leave, and the connection closes at once behind it, as a page that goes away does.
		a.write(jsonrpcRequest(99, "space.leave"))
		a.drop()
	case raw["handover"] != nil:
		r.handover(r.actor(raw["handover"]), text(raw["to"]))
	case raw["proof"] != nil:
		a := r.actor(raw["proof"])
		var answer struct {
			Result struct {
				Proof string `json:"proof"`
			} `json:"result"`
		}
		_ = json.Unmarshal(a.call("space.proof", nil), &answer)
		a.mu.Lock()
		a.proof = answer.Result.Proof
		a.mu.Unlock()
	case raw["drop"] != nil:
		r.actor(raw["drop"]).drop()
	case raw["resume"] != nil:
		a := r.actor(raw["resume"])
		if refused := a.connect(r.r.address, r.r.origin, map[string]any{"protocol": 1, "space": r.space.ID,
			"credential": map[string]any{"resume": a.resume}, "features": a.features}); refused != "" {
			r.t.Fatalf("%s: the resume was refused: %s", a.key, refused)
		}
	case raw["wait"] != nil:
		time.Sleep(time.Duration(number(raw["wait"])) * time.Millisecond)
	default:
		r.t.Fatalf("a step this runner doesn't know: %s", compactJSON(raw))
	}
	return true
}

func (r *scenarioRun) join(raw map[string]json.RawMessage) {
	key, name, role := text(raw["join"]), text(raw["name"]), text(raw["role"])
	if role == "" {
		role = Participant
	}
	a := &actor{t: r.t, key: key, lane: text(raw["lane"]),
		features: []string{"members.v1", "state.v1", "leader.v1", "time.v1", "handover.v1", "proof.v1"}}
	switch a.lane {
	case "", "json":
		a.lane, a.protocol = "json", r.protocol
	case "bin":
		a.protocol, a.features = ProtocolBin, append(a.features, "bin.v1")
	case "mcp":
		r.joinAgent(a, name, role)
		return
	}
	invite := r.space.invite
	if raw["invite"] != nil {
		invite = text(raw["invite"])
	}
	params := map[string]any{"protocol": 1, "space": r.space.ID, "features": a.features,
		"credential": map[string]any{"invite": invite, "name": name, "role": role},
		"client":     map[string]any{"name": "scenarios", "version": "1"}}
	if raw["rules"] != nil {
		params["expect"] = map[string]any{"rules": text(raw["rules"])}
	}
	refused := a.connect(r.r.address, r.r.origin, params)
	if want := text(raw["refused"]); refused != want {
		r.t.Fatalf("%s: refused %q, want %q", key, refused, want)
	}
	if refused == "" {
		r.actors[key] = a
		r.waitFor(a, 3*time.Second, func() bool { return a.hasState })
	}
}

// handover hands a member's own place to a new page, the member to: the same member, on the same lane.
func (r *scenarioRun) handover(a *actor, to string) {
	var answer struct {
		Result struct {
			Ticket string `json:"ticket"`
		} `json:"result"`
	}
	_ = json.Unmarshal(a.call("space.handover", nil), &answer)
	if answer.Result.Ticket == "" {
		r.t.Fatalf("%s: no hand-over", a.key)
	}
	b := &actor{t: r.t, key: to, lane: a.lane, protocol: a.protocol, features: a.features}
	if refused := b.connect(r.r.address, r.r.origin, map[string]any{"protocol": 1, "space": r.space.ID,
		"credential": map[string]any{"ticket": answer.Result.Ticket}, "features": b.features}); refused != "" {
		r.t.Fatalf("%s: the hand-over was refused: %s", to, refused)
	}
	r.actors[to] = b
	r.waitFor(b, 3*time.Second, func() bool { return b.hasState })
}

func (r *scenarioRun) joinAgent(a *actor, name, role string) {
	if r.door == nil {
		r.door = httptest.NewServer(&MCPDoor{K: r.r.k})
		r.t.Cleanup(r.door.Close)
	}
	a.door, a.grant = r.door, r.r.k.NewGrant(r.space, role, name, time.Hour)
	joined, isError := a.tool("space_join", map[string]any{})
	if isError {
		r.t.Fatalf("%s: space_join: %s", a.key, compactJSON(joined))
	}
	var member Self
	_ = json.Unmarshal(joined["member"], &member)
	a.welcome, a.id = map[string]json.RawMessage{"member": joined["member"]}, member.ID
	a.takeView(joined)
	r.actors[a.key] = a
}

func (r *scenarioRun) act(a *actor, action json.RawMessage) {
	if a.lane == "mcp" {
		reply, isError := a.tool("space_act", map[string]json.RawMessage{"action": action})
		if isError && reply["rejected"] != nil {
			a.mu.Lock()
			a.rejected = append(a.rejected, reply["rejected"])
			a.mu.Unlock()
		}
		return
	}
	a.mu.Lock()
	a.seq++
	seq := a.seq
	a.mu.Unlock()
	a.write(notification("space.act", map[string]json.RawMessage{"seq": json.RawMessage(strconv.FormatInt(seq, 10)),
		"action": action}))
}

// appStep is the app's own server over the local socket: space.send as the space's rules, space.close, or space.member
// with a member's proof, which names a member or is refused.
func (r *scenarioRun) appStep(raw map[string]json.RawMessage) {
	if r.app == nil {
		local, err := r.r.k.Listen(context.Background(), r.t.TempDir(), fakeApps{testApp(manifest.Limits{})},
			func() string { return "" })
		if err != nil {
			r.t.Fatal(err)
		}
		r.t.Cleanup(local.Close)
		r.app = connect(r.t, local)
	}
	params := map[string]json.RawMessage{"space": json.RawMessage(strconv.Quote(r.space.ID))}
	method := "space." + text(raw["app"])
	if method == "space.send" {
		params["to"], params["channel"], params["data"] = raw["to"], raw["channel"], raw["data"]
	}
	if method == "space.member" {
		proof := r.actor(raw["proof"])
		proof.mu.Lock()
		params["proof"] = json.RawMessage(strconv.Quote(proof.proof))
		proof.mu.Unlock()
	}
	reply := r.app.call(method, params)
	if want := text(raw["refused"]); want != "" {
		if reply.Error == nil || reply.Error.Data == nil || reply.Error.Data.Code != want {
			r.t.Fatalf("app %s: %s, where it should be refused as %s", method, reply.Result, want)
		}
		return
	}
	if reply.Error != nil {
		r.t.Fatalf("app %s: %v", method, reply.Error)
	}
	var named struct {
		Member json.RawMessage `json:"member"`
	}
	if raw["member"] != nil && (json.Unmarshal(reply.Result, &named) != nil || !matches(named.Member, r.placeholders(raw["member"]))) {
		r.t.Fatalf("app %s named %s", method, reply.Result)
	}
}

// payload is a binary step's bytes: its text, or {"size": n | "limit" | "limit+1"} bytes.
func (r *scenarioRun) payload(a *actor, raw json.RawMessage) []byte {
	if size, ok := r.size(a, raw); ok {
		return bytes.Repeat([]byte("x"), size)
	}
	return []byte(text(raw))
}

func (r *scenarioRun) size(a *actor, raw json.RawMessage) (int, bool) {
	var sized struct {
		Size json.RawMessage `json:"size"`
	}
	if json.Unmarshal(raw, &sized) != nil || sized.Size == nil {
		return 0, false
	}
	switch text(sized.Size) {
	case "limit":
		return a.limit(), true
	case "limit+1":
		return a.limit() + 1, true
	}
	return number(sized.Size), true
}

// waitFor polls check, with a.mu held, until it holds or within has passed. check must not lock a member.
func (r *scenarioRun) waitFor(a *actor, within time.Duration, check func() bool) bool {
	deadline := time.Now().Add(within)
	for {
		a.refresh()
		a.mu.Lock()
		ok := check()
		a.mu.Unlock()
		if ok {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func peerOf(to json.RawMessage) byte {
	switch text(to) {
	case "all":
		return peerAll
	case "leader":
		return peerLeader
	case "rules":
		return peerRules
	}
	return byte(number(to)) // #nosec G115 -- member numbers are 1 to 253
}

func text(raw json.RawMessage) string {
	var s string
	_ = json.Unmarshal(raw, &s)
	return s
}

func number(raw json.RawMessage) int {
	var n int
	_ = json.Unmarshal(raw, &n)
	return n
}

func notification(method string, params any) []byte {
	data, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "method": method, "params": params})
	return data
}

func jsonrpcRequest(id int, method string) []byte {
	return []byte(`{"jsonrpc":"2.0","id":` + strconv.Itoa(id) + `,"method":"` + method + `"}`)
}

func compactJSON(value any) string {
	data, _ := json.Marshal(value)
	return string(data)
}
