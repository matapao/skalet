// Package sharedstate is shared-state-v1: each participant owns one JSON value, and every member sees all of them. It
// is Zirbel's sharedState: the value is bounded JSON, its compact text within the space's stateChars, and the state is
// one object by member id in join order, each value with its sender's key order. It publishes on the next tick.
package sharedstate

import (
	"bytes"
	"encoding/json"
	"errors"
	"math"
	"slices"
	"strconv"
	"time"
	"unicode/utf16"

	"skalet.app/skalet/internal/jsonschema"
	"skalet.app/skalet/internal/spaces/rules"
)

// ID is the rules' id.
const ID = "shared-state-v1"

// Bounds on one member's value, as Zirbel's boundedJson has them.
const (
	maxDepth     = 8
	maxValues    = 256
	maxString    = 2048
	maxKey       = 128
	defaultChars = 4096
	maxChars     = 65536
)

type config struct {
	StateChars int `json:"stateChars"`
}

type state struct {
	limit   int
	order   []string
	values  map[string]json.RawMessage
	changed bool
}

// New makes the rules from {"stateChars": n}, or {} for Zirbel's 4,096.
func New(raw json.RawMessage) (rules.Rules, error) {
	c := config{StateChars: defaultChars}
	if len(raw) > 0 && string(raw) != "null" {
		decoder := json.NewDecoder(bytes.NewReader(raw))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&c); err != nil {
			return nil, errors.New("shared-state-v1 takes {\"stateChars\": n}")
		}
	}
	if c.StateChars < 1 || c.StateChars > maxChars {
		return nil, errors.New("shared-state-v1's stateChars is 1 to " + strconv.Itoa(maxChars))
	}
	return &state{limit: c.StateChars, values: map[string]json.RawMessage{}}, nil
}

// Join gives a participant its place in the state's order, which its value takes once it sends one.
func (s *state) Join(m rules.Member) {
	if !slices.Contains(s.order, m.ID) {
		s.order = append(s.order, m.ID)
	}
}

func (s *state) Away(string) {}
func (s *state) Back(string) {}

func (s *state) Leave(id string) {
	s.order = slices.DeleteFunc(s.order, func(member string) bool { return member == id })
	if _, ok := s.values[id]; ok {
		delete(s.values, id)
		s.changed = true
	}
}

func (s *state) Act(id string, action json.RawMessage) rules.Outcome {
	value, ok := s.compact(action)
	if !ok {
		return rules.Outcome{Reject: &rules.Rejection{Code: "invalid-action", Message: "Send a compact JSON state."}}
	}
	if !slices.Contains(s.order, id) { // a participant the rules never heard join: last
		s.order = append(s.order, id)
	}
	s.values[id] = value
	s.changed = true
	return rules.Outcome{}
}

func (s *state) Tick(time.Duration) bool {
	changed := s.changed
	s.changed = false
	return changed
}

// Snapshot is one object by member id, in join order: the participants that have sent a value.
func (s *state) Snapshot() json.RawMessage {
	var out bytes.Buffer
	out.WriteByte('{')
	first := true
	for _, id := range s.order {
		value, ok := s.values[id]
		if !ok {
			continue
		}
		if !first {
			out.WriteByte(',')
		}
		first = false
		name, _ := json.Marshal(id)
		out.Write(name)
		out.WriteByte(':')
		out.Write(value)
	}
	out.WriteByte('}')
	return out.Bytes()
}

// compact checks a value and returns its compact JSON, keeping the sender's key order.
func (s *state) compact(raw json.RawMessage) (json.RawMessage, bool) {
	value, err := jsonschema.Decode(raw)
	remaining := maxValues
	if err != nil || !bounded(value, 0, &remaining) {
		return nil, false
	}
	var out bytes.Buffer
	if json.Compact(&out, raw) != nil || length(out.String()) > s.limit {
		return nil, false
	}
	return out.Bytes(), true
}

// length counts as a JavaScript string's length does: UTF-16 units.
func length(text string) int {
	n := 0
	for _, r := range text {
		n += utf16.RuneLen(r)
	}
	return n
}

func bounded(value any, depth int, remaining *int) bool {
	if depth > maxDepth {
		return false
	}
	*remaining--
	if *remaining < 0 {
		return false
	}
	switch v := value.(type) {
	case string:
		return length(v) <= maxString
	case nil, bool:
		return true
	case json.Number:
		f, err := v.Float64()
		return err == nil && !math.IsInf(f, 0) && !math.IsNaN(f)
	case []any:
		if len(v) > *remaining {
			return false
		}
		for _, item := range v {
			if !bounded(item, depth+1, remaining) {
				return false
			}
		}
		return true
	case map[string]any:
		for key, item := range v {
			if length(key) > maxKey || !bounded(item, depth+1, remaining) {
				return false
			}
		}
		return true
	}
	return false
}
