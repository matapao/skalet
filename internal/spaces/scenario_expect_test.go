package spaces

// A scenario's expectations, as the Go runner checks them: each polls what its member heard until it holds or its
// time is up. JSON is compared in the order its keys came, as the state's member order and each value's own key order
// are part of the contract; "@b" in an expectation is member b's id.

import (
	"bytes"
	"encoding/json"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"
)

func (r *scenarioRun) expect(a *actor, raw map[string]json.RawMessage) bool {
	within := 3 * time.Second
	if raw["within"] != nil {
		within = time.Duration(number(raw["within"])) * time.Millisecond
	}
	switch {
	case raw["state"] != nil:
		want := r.placeholders(raw["state"])
		return r.waitFor(a, within, func() bool { return a.hasState && same(canonical(a.state), canonical(want)) })
	case raw["members"] != nil:
		want := r.placeholders(raw["members"])
		return r.waitFor(a, within, func() bool { return matchesList(a.members, want) })
	case raw["leader"] != nil:
		want := number(raw["leader"]) // null: 0, none
		return r.waitFor(a, within, func() bool { return a.leader == want })
	case raw["ack"] != nil:
		return r.waitFor(a, within, func() bool { return a.ack == int64(number(raw["ack"])) })
	case raw["member"] != nil:
		want := r.placeholders(raw["member"])
		return r.waitFor(a, within, func() bool { return matches(a.welcome["member"], want) })
	case raw["features"] != nil:
		var want, got []string
		_ = json.Unmarshal(raw["features"], &want)
		a.mu.Lock()
		_ = json.Unmarshal(a.welcome["features"], &got)
		a.mu.Unlock()
		for _, feature := range want {
			if !slices.Contains(got, feature) {
				return false
			}
		}
		return true
	case raw["message"] != nil:
		want := r.placeholders(raw["message"])
		return r.waitFor(a, within, func() bool { return take(&a.messages, want) })
	case raw["rejected"] != nil:
		return r.waitFor(a, within, func() bool { return take(&a.rejected, raw["rejected"]) })
	case raw["binary"] != nil:
		want := r.binaryWanted(a, raw["binary"])
		return r.waitFor(a, within, func() bool { return want.take(a) })
	case raw["closed"] != nil:
		var want struct {
			Code   int    `json:"code"`
			Reason string `json:"reason"`
		}
		if json.Unmarshal(raw["closed"], &want) != nil {
			want.Code = number(raw["closed"])
		}
		return r.waitFor(a, within, func() bool {
			select {
			case <-a.done:
				return a.closeCode == want.Code && (want.Reason == "" || a.reason == want.Reason)
			default:
				return false
			}
		})
	case raw["open"] != nil:
		time.Sleep(200 * time.Millisecond)
		select {
		case <-a.done:
			return false
		default:
			return true
		}
	case raw["time"] != nil:
		var answer struct {
			Result struct {
				Time int64 `json:"time"`
			} `json:"result"`
		}
		_ = json.Unmarshal(a.call("space.time", map[string]any{"t": 12.5}), &answer)
		return time.Since(time.UnixMilli(answer.Result.Time)).Abs() < 5*time.Second
	case raw["nothing"] != nil:
		if raw["within"] == nil {
			within = 200 * time.Millisecond
		}
		time.Sleep(within)
		var kinds []string
		_ = json.Unmarshal(raw["nothing"], &kinds)
		a.refresh()
		a.mu.Lock()
		defer a.mu.Unlock()
		left := map[string]int{"message": len(a.messages), "binary": len(a.binaries), "rejected": len(a.rejected)}
		for _, kind := range kinds {
			if left[kind] > 0 {
				r.t.Errorf("%s: %d unexpected %s", a.key, left[kind], kind)
				return false
			}
		}
		return true
	}
	r.t.Fatalf("an expectation this runner doesn't know: %s", compactJSON(raw))
	return false
}

// binaryWanted is a binary message an expectation names: {from, channel, data, reliable}, data as text or a size.
type binaryWanted struct {
	from, channel int
	text          string
	size          int // -1: the text
	reliable      *bool
}

func (r *scenarioRun) binaryWanted(a *actor, raw json.RawMessage) binaryWanted {
	var want struct {
		From     int             `json:"from"`
		Channel  int             `json:"channel"`
		Data     json.RawMessage `json:"data"`
		Reliable *bool           `json:"reliable"`
	}
	_ = json.Unmarshal(raw, &want)
	w := binaryWanted{from: want.From, channel: want.Channel, text: text(want.Data), size: -1, reliable: want.Reliable}
	if size, sized := r.size(a, want.Data); sized {
		w.size = size
	}
	return w
}

// take takes the first binary message that matches; a.mu is held.
func (w binaryWanted) take(a *actor) bool {
	for i, m := range a.binaries {
		ok := int(m.peer) == w.from && int(m.channel) == w.channel && (w.reliable == nil || *w.reliable == !m.unreliable)
		if w.size >= 0 {
			ok = ok && len(m.payload) == w.size
		} else {
			ok = ok && string(m.payload) == w.text
		}
		if ok {
			a.binaries = slices.Delete(a.binaries, i, i+1)
			return true
		}
	}
	return false
}

// placeholders puts members' ids where an expectation says "@b".
func (r *scenarioRun) placeholders(raw json.RawMessage) json.RawMessage {
	out := string(raw)
	for key, a := range r.actors {
		a.mu.Lock()
		out = strings.ReplaceAll(out, `"@`+key+`"`, strconv.Quote(a.id))
		a.mu.Unlock()
	}
	return json.RawMessage(out)
}

// take takes the first message from list whose fields match want's.
func take(list *[]json.RawMessage, want json.RawMessage) bool {
	for i, message := range *list {
		if matches(message, want) {
			*list = slices.Delete(*list, i, i+1)
			return true
		}
	}
	return false
}

// matches reports whether every field of want is the same in got.
func matches(got, want json.RawMessage) bool {
	var g, w map[string]json.RawMessage
	if json.Unmarshal(got, &g) != nil || json.Unmarshal(want, &w) != nil {
		return false
	}
	for key, value := range w {
		if g[key] == nil || !same(canonical(g[key]), canonical(value)) {
			return false
		}
	}
	return true
}

// matchesList reports whether got is a list as long as want, each entry matching want's.
func matchesList(got, want json.RawMessage) bool {
	var g, w []json.RawMessage
	if json.Unmarshal(got, &g) != nil || json.Unmarshal(want, &w) != nil || len(g) != len(w) {
		return false
	}
	for i := range w {
		if !matches(g[i], w[i]) {
			return false
		}
	}
	return true
}

// canonical is a JSON value's compact text, its object keys in the order they came and its numbers as numbers.
func canonical(raw json.RawMessage) string {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var out strings.Builder
	if writeCanonical(decoder, &out) != nil {
		return "invalid: " + string(raw)
	}
	return out.String()
}

func writeCanonical(decoder *json.Decoder, out *strings.Builder) error {
	token, err := decoder.Token()
	if err != nil {
		return err
	}
	switch value := token.(type) {
	case json.Delim:
		closing := map[json.Delim]string{'{': "}", '[': "]"}[value]
		out.WriteString(value.String())
		for first := true; decoder.More(); first = false {
			if !first {
				out.WriteByte(',')
			}
			if value == '{' {
				key, err := decoder.Token()
				if err != nil {
					return err
				}
				name, _ := json.Marshal(key)
				out.Write(name)
				out.WriteByte(':')
			}
			if err := writeCanonical(decoder, out); err != nil {
				return err
			}
		}
		if _, err := decoder.Token(); err != nil && err != io.EOF {
			return err
		}
		out.WriteString(closing)
	case json.Number:
		f, err := value.Float64()
		if err != nil {
			return err
		}
		out.WriteString(strconv.FormatFloat(f, 'g', -1, 64))
	default:
		data, _ := json.Marshal(value)
		out.Write(data)
	}
	return nil
}
