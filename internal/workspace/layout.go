// Package workspace applies owner workspace edits to the saved layout under its revision lock.
package workspace

import (
	"encoding/json"
	"errors"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf16"
)

type State struct {
	Layout  Setups   `json:"layout"`
	Pages   []string `json:"pages"`
	Visible bool     `json:"visible"`
}
type Setups struct {
	List    []Setup `json:"list"`
	Current string  `json:"current"`
	Start   string  `json:"start"`
	Bar     string  `json:"bar"`
}
type Setup struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Kind  string `json:"kind"`
	Tiles Tiles  `json:"tiles"`
}
type Tiles struct {
	Root  *Node   `json:"root"`
	Focus *string `json:"focus"`
}
type Node struct {
	Kind   string  `json:"kind"`
	ID     string  `json:"id"`
	Origin *string `json:"origin"`
	Place  *Place  `json:"place,omitempty"`
	Dir    string  `json:"dir,omitempty"`
	Ratio  float64 `json:"ratio,omitempty"`
	First  *Node   `json:"first,omitempty"`
	Second *Node   `json:"second,omitempty"`
}

// Place is what a pane shows: an app, by its origin, or one of Skalet's views. A layout saved when a view's place also
// named its connector ("skalet") loads as it was, that field ignored.
type Place struct {
	Kind   string `json:"kind"`
	Origin string `json:"origin,omitempty"`
	View   string `json:"view,omitempty"`
}
type Action struct {
	Scope, Do, Setup, Kind, Start, At, Name string
	Pane, Split, Side, URL, Origin, View    string
	To, By                                  int
	Ratio                                   float64
}

var (
	setupID   = regexp.MustCompile(`^w[1-9][0-9]{0,2}$`)
	nodeID    = regexp.MustCompile(`^[ps][1-9][0-9]{0,5}$`)
	viewID    = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)
	errAction = errors.New("invalid workspace action")
)

func initial() Setups {
	return Setups{List: []Setup{{ID: "w1", Name: "Single", Kind: "single"}, {ID: "w2", Name: "Multi", Kind: "multi"}}, Current: "w1", Start: "last", Bar: "top"}
}
func (s *Setups) index(id string) int {
	return slices.IndexFunc(s.List, func(w Setup) bool { return w.ID == id })
}
func (s *Setups) active() *Setup { return &s.List[s.index(s.Current)] }
func pageOrigin(address string) string {
	if len(address) > 4096 || strings.ContainsAny(address, "\\\r\n\t") {
		return ""
	}
	u, err := url.Parse(address)
	if err != nil || u.User != nil || u.Host == "" {
		return ""
	}
	return u.Scheme + "://" + u.Host
}
func origin(address string, allowed map[string]bool) string {
	o := pageOrigin(address)
	if !allowed[o] {
		return ""
	}
	return o
}
func cleanName(name string) string {
	name = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, name)
	return strings.Join(strings.Fields(name), " ")
}
func validTree(n *Node, depth int, ids, origins map[string]bool, places map[Place]bool) bool {
	if n == nil || depth > 6 || !nodeID.MatchString(n.ID) || ids[n.ID] {
		return false
	}
	ids[n.ID] = true
	if n.Kind == "split" {
		return n.ID[0] == 's' && (n.Dir == "row" || n.Dir == "column") && n.Ratio > 0 && n.Ratio < 1 && n.Place == nil && n.Origin == nil && validTree(n.First, depth+1, ids, origins, places) && validTree(n.Second, depth+1, ids, origins, places)
	}
	if n.Kind != "pane" || n.ID[0] != 'p' || n.First != nil || n.Second != nil {
		return false
	}
	if n.Origin != nil {
		if *n.Origin == "" || origins[*n.Origin] {
			return false
		}
		origins[*n.Origin] = true
	}
	if p := n.Place; p != nil {
		app := p.Kind == "app" && p.Origin != "" && p.View == ""
		view := p.Kind == "view" && p.Origin == "" && viewID.MatchString(p.View)
		if places[*p] || !app && !view {
			return false
		}
		places[*p] = true
	}
	return len(ids) <= 31
}
func (s *Setups) valid() bool {
	if len(s.List) < 1 || len(s.List) > 9 {
		return false
	}
	seen := map[string]bool{}
	for i := range s.List {
		w := &s.List[i]
		if seen[w.ID] || !setupID.MatchString(w.ID) || w.Kind != "single" && w.Kind != "multi" {
			return false
		}
		seen[w.ID] = true
		w.Name = cleanName(w.Name)
		if w.Name == "" || len(utf16.Encode([]rune(w.Name))) > 32 {
			return false
		}
		t := &w.Tiles
		if t.Root == nil {
			t.Focus = nil
			continue
		}
		if !validTree(t.Root, 0, map[string]bool{}, map[string]bool{}, map[Place]bool{}) || w.Kind == "single" && t.Root.Kind != "pane" {
			return false
		}
		if p := t.target(""); p != nil {
			t.Focus = new(p.ID)
		}
	}
	if !seen[s.Current] {
		s.Current = s.List[0].ID
	}
	if !seen[s.Start] {
		s.Start = "last"
	}
	if s.Bar != "bottom" {
		s.Bar = "top"
	}
	return true
}

func (s *Setups) add(kind string) bool {
	if len(s.List) >= 9 {
		return false
	}
	ids := []string{}
	names := map[string]bool{}
	for _, w := range s.List {
		ids = append(ids, w.ID)
		names[w.Name] = true
	}
	base := "Single"
	if kind == "multi" {
		base = "Multi"
	}
	name := base
	for i := 2; names[name]; i++ {
		name = base + " " + strconv.Itoa(i)
	}
	id := nextID(ids, "w", 999)
	s.List = append(s.List, Setup{ID: id, Name: name, Kind: kind})
	s.Current = id
	return true
}

func nextID(ids []string, prefix string, limit int) string {
	maxID := 0
	for _, id := range ids {
		if s, ok := strings.CutPrefix(id, prefix); ok {
			n, _ := strconv.Atoi(s)
			maxID = max(maxID, n)
		}
	}
	n := maxID + 1
	if n > limit {
		n = 1
		for slices.Contains(ids, prefix+strconv.Itoa(n)) {
			n++
		}
	}
	return prefix + strconv.Itoa(n)
}

func (s *State) setup(a Action) error {
	l := &s.Layout
	i := l.index(a.Setup)
	switch a.Do {
	case "add":
		if a.Kind != "single" && a.Kind != "multi" {
			return errAction
		}
		l.add(a.Kind)
		s.Visible = true
	case "show":
		if i >= 0 {
			l.Current = a.Setup
		}
		s.Visible = true
	case "step":
		if a.By != 1 && a.By != -1 {
			return errAction
		}
		j := l.index(l.Current) + a.By
		if j >= 0 && j < len(l.List) {
			l.Current = l.List[j].ID
		}
		s.Visible = true
	case "rename":
		name := cleanName(a.Name)
		if name == "" || len(utf16.Encode([]rune(name))) > 32 {
			return errAction
		}
		if i >= 0 {
			l.List[i].Name = name
		}
	case "move":
		if i >= 0 && a.To >= 0 && a.To < len(l.List) {
			w := l.List[i]
			l.List = slices.Delete(l.List, i, i+1)
			l.List = slices.Insert(l.List, a.To, w)
		}
	case "remove":
		if i >= 0 && len(l.List) > 1 {
			l.List = slices.Delete(l.List, i, i+1)
			if l.Current == a.Setup {
				l.Current = l.List[min(i, len(l.List)-1)].ID
			}
			if l.Start == a.Setup {
				l.Start = "last"
			}
		}
	case "start":
		if a.Start == "last" || l.index(a.Start) >= 0 {
			l.Start = a.Start
		}
	case "bar":
		if a.At != "top" && a.At != "bottom" {
			return errAction
		}
		l.Bar = a.At
	default:
		return errAction
	}
	return nil
}

// Apply tolerates older saved layouts. Only installed owner listeners can supply pages or app pins.
func Apply(raw json.RawMessage, a Action, allowed map[string]bool) (State, error) {
	var s State
	if err := json.Unmarshal(raw, &s); err != nil || !s.Layout.valid() {
		s.Layout = initial()
	}
	pages := []string{}
	open := map[string]bool{}
	for _, address := range s.Pages {
		if o := origin(address, allowed); o != "" && !open[o] && len(pages) < 64 {
			pages = append(pages, address)
			open[o] = true
		}
	}
	s.Pages = pages
	for i := range s.Layout.List {
		t := &s.Layout.List[i].Tiles
		for _, previous := range t.panes() {
			p := t.target(previous.ID)
			if p == nil || p.ID != previous.ID {
				continue
			}
			if p.Place != nil && p.Place.Kind == "app" && !allowed[p.Place.Origin] {
				p.Place = nil
			}
			if p.Origin != nil && !open[*p.Origin] {
				t.drop(p)
			}
		}
	}
	switch a.Scope {
	case "workspace":
		switch a.Do {
		case "boot":
			if s.Layout.Start != "last" {
				s.Layout.Current = s.Layout.Start
			}
		case "sync":
		default:
			return State{}, errAction
		}
	case "setup":
		if err := s.setup(a); err != nil {
			return State{}, err
		}
	case "page", "tile":
		if err := s.edit(a, allowed); err != nil {
			return State{}, err
		}
	default:
		return State{}, errAction
	}
	s.fill()
	return s, nil
}
