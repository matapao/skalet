package spaces

import (
	"testing"

	"skalet.app/skalet/internal/manifest"
)

// Each method's params are held to that method's shape: another method's, valid there, is invalid here.
func TestEachMethodTakesItsOwnParams(t *testing.T) {
	r := newRig(t, testApp(manifest.Limits{}))
	space := r.open(t, Open{Rules: sharedState(), Listener: "main"})
	a := dial(t, r)
	a.hello(space, "Kari", Participant, "time.v1")
	act := map[string]any{"seq": 1, "action": 1}
	send := map[string]any{"to": "all", "channel": 1, "data": 1}
	clock := map[string]any{"t": 12.5}
	for _, c := range []struct {
		method string
		params map[string]any
	}{{"space.act", send}, {"space.act", clock}, {"space.send", act}, {"space.send", clock}, {"space.time", act},
		{"space.time", send}} {
		a.request(c.method, c.params)
		failure, _ := a.expect(answer)["error"].(map[string]any)
		if failure["code"] != -32602.0 {
			t.Fatalf("%s took %v: %v", c.method, c.params, failure)
		}
	}
	a.request("space.time", clock)
	if result, _ := a.expect(answer)["result"].(map[string]any); result["t"] != 12.5 {
		t.Fatal("space.time with its own params:", result)
	}
	a.notify("space.act", act)
	a.expect(func(m map[string]any) bool { return m["method"] == "space.state" && params(m)["ack"] == 1.0 })
}
