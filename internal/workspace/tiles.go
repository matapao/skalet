package workspace

import (
	"errors"
	"slices"
)

func walk(n *Node, visit func(*Node, int), depth int) {
	if n == nil {
		return
	}
	visit(n, depth)
	walk(n.First, visit, depth+1)
	walk(n.Second, visit, depth+1)
}

func (t *Tiles) panes() []*Node {
	var panes []*Node
	walk(t.Root, func(n *Node, _ int) {
		if n.Kind == "pane" {
			panes = append(panes, n)
		}
	}, 0)
	return panes
}
func (t *Tiles) target(id string) *Node {
	ps := t.panes()
	if id == "" && t.Focus != nil {
		id = *t.Focus
	}
	for _, p := range ps {
		if p.ID == id {
			return p
		}
	}
	if len(ps) > 0 {
		return ps[0]
	}
	return nil
}
func (t *Tiles) showing(o string) *Node {
	for _, p := range t.panes() {
		if p.Origin != nil && *p.Origin == o {
			return p
		}
	}
	return nil
}
func (t *Tiles) show(o string) {
	p := t.showing(o)
	if p == nil {
		p = t.target("")
		if p == nil {
			p = &Node{Kind: "pane", ID: "p1"}
			t.Root = p
		}
		p.Origin = new(o)
	}
	t.Focus = new(p.ID)
}
func (t *Tiles) place(p *Node, o string) {
	if p == nil {
		t.show(o)
		return
	}
	if other := t.showing(o); other != nil && other != p {
		other.Origin = p.Origin
	}
	p.Origin = new(o)
	t.Focus = new(p.ID)
}
func (t *Tiles) keep(p *Node, place Place) {
	for _, n := range t.panes() {
		if n.Place != nil && *n.Place == place {
			n.Place = nil
		}
	}
	p.Place = &place
}
func (t *Tiles) close(p *Node) {
	if p == t.Root {
		*t = Tiles{}
		return
	}
	var parent, sibling *Node
	walk(t.Root, func(n *Node, _ int) {
		switch p {
		case n.First:
			parent, sibling = n, n.Second
		case n.Second:
			parent, sibling = n, n.First
		}
	}, 0)
	if parent == nil || sibling == nil {
		return
	}
	*parent = *sibling
	if t.Focus != nil && *t.Focus == p.ID {
		for parent.First != nil {
			parent = parent.First
		}
		t.Focus = new(parent.ID)
	}
}
func (t *Tiles) drop(p *Node) {
	if p.Place != nil {
		p.Origin = nil
		return
	}
	t.close(p)
}
func (t *Tiles) split(side, o, id string) {
	p := t.target(id)
	if p == nil || id != "" && p.ID != id {
		if o != "" {
			t.show(o)
		}
		return
	}
	depth := 0
	walk(t.Root, func(n *Node, d int) {
		if n == p {
			depth = d
		}
	}, 0)
	if depth >= 6 || len(t.panes()) >= 16 {
		return
	}
	if shown := t.showing(o); shown != nil {
		if shown == p || shown.Place != nil {
			shown.Origin = nil
		} else {
			targetID := p.ID
			t.close(shown)
			p = t.target(targetID)
		}
	}
	if p == nil {
		return
	}
	var ids []string
	walk(t.Root, func(n *Node, _ int) { ids = append(ids, n.ID) }, 0)
	extra := &Node{Kind: "pane", ID: nextID(ids, "p", 999999)}
	if o != "" {
		extra.Origin = new(o)
	}
	cur := *p
	first, second := &cur, extra
	if side == "left" || side == "up" {
		first, second = second, first
	}
	dir := "row"
	if side == "up" || side == "down" {
		dir = "column"
	}
	*p = Node{Kind: "split", ID: nextID(ids, "s", 999999), Dir: dir, Ratio: 0.5, First: first, Second: second}
	t.Focus = new(extra.ID)
}
func (s *State) split(a Action, o string) {
	l := &s.Layout
	from := l.active()
	if from.Kind == "multi" {
		from.Tiles.split(a.Side, o, a.Pane)
		return
	}
	pos := l.index(l.Current)
	var page string
	if p := from.Tiles.target(""); p != nil && p.Origin != nil {
		page = *p.Origin
	}
	for off := 1; off <= len(l.List); off++ {
		w := &l.List[(pos+off)%len(l.List)]
		if w.Kind == "multi" {
			l.Current = w.ID
			break
		}
	}
	if l.active().Kind != "multi" && !l.add("multi") {
		return
	}
	t := &l.active().Tiles
	if t.Root == nil && page != "" && page != o {
		t.show(page)
	}
	t.split(a.Side, o, "")
}
func (s *State) fill() {
	w := s.Layout.active()
	if w.Kind != "multi" {
		return
	}
	t := &w.Tiles
	if t.Root == nil {
		t.Root = &Node{Kind: "pane", ID: "p1"}
		t.Focus = new("p1")
	}
	if t.Root.Kind == "pane" {
		first := t.Root.ID
		t.split("right", "", first)
		t.Focus = new(first)
	}
	free := []string{}
	for _, address := range s.Pages {
		o := pageOrigin(address)
		if t.showing(o) == nil {
			free = append(free, o)
		}
	}
	ps := t.panes()
	for _, p := range ps {
		if p.Origin == nil && p.Place != nil && p.Place.Kind == "app" {
			if i := slices.Index(free, p.Place.Origin); i >= 0 {
				p.Origin = new(free[i])
				free = slices.Delete(free, i, i+1)
			}
		}
	}
	for _, p := range ps {
		if p.Origin == nil && p.Place == nil && len(free) > 0 {
			p.Origin = new(free[0])
			free = free[1:]
		}
	}
}

func (s *State) show(o string) {
	pos := s.Layout.index(s.Layout.Current)
	// A pin in the visible setup wins, then the first pin in setup order.
	order := []int{pos}
	for i := range s.Layout.List {
		if i != pos {
			order = append(order, i)
		}
	}
	for _, i := range order {
		w := &s.Layout.List[i]
		if w.Kind != "multi" {
			continue
		}
		for _, p := range w.Tiles.panes() {
			if p.Place != nil && p.Place.Kind == "app" && p.Place.Origin == o {
				s.Layout.Current = w.ID
				w.Tiles.place(p, o)
				return
			}
		}
	}
	s.Layout.active().Tiles.show(o)
}

func (s *State) edit(a Action, allowed map[string]bool) error {
	o := origin(a.URL, allowed)
	if a.Do == "open" || a.Do == "place" || a.Do == "keep" {
		if o == "" {
			return errAction
		}
		if !slices.ContainsFunc(s.Pages, func(address string) bool { return pageOrigin(address) == o }) {
			if len(s.Pages) >= 64 {
				return errors.New("close a page before opening another")
			}
			s.Pages = append(s.Pages, a.URL)
		}
	}
	if a.Scope == "page" {
		switch a.Do {
		case "open":
			s.show(o)
			s.Visible = true
		case "home":
			s.Visible = false
		case "close":
			s.Pages = slices.DeleteFunc(s.Pages, func(address string) bool { return pageOrigin(address) == a.Origin })
			for i := range s.Layout.List {
				t := &s.Layout.List[i].Tiles
				if p := t.showing(a.Origin); p != nil {
					t.drop(p)
				}
			}
			if len(s.Pages) == 0 && s.Layout.active().Kind == "single" {
				s.Visible = false
			}
		default:
			return errAction
		}
		return nil
	}
	t := &s.Layout.active().Tiles
	p := t.target(a.Pane)
	if p != nil && a.Pane != "" && p.ID != a.Pane {
		p = nil
	}
	if a.Do == "split" || a.Do == "keep" && a.Side != "" {
		if !slices.Contains([]string{"left", "right", "up", "down"}, a.Side) {
			return errAction
		}
	}
	switch a.Do {
	case "split":
		if a.Origin != "" && !slices.ContainsFunc(s.Pages, func(address string) bool { return pageOrigin(address) == a.Origin }) {
			return errAction
		}
		s.split(a, a.Origin)
	case "place":
		t.place(p, o)
	case "keep":
		if s.Layout.active().Kind == "single" {
			t.show(o)
			break
		}
		switch {
		case a.Side != "":
			t.split(a.Side, o, a.Pane)
		case a.Pane != "":
			t.place(p, o)
		default:
			t.show(o)
		}
		if shown := t.showing(o); shown != nil {
			t.keep(shown, Place{Kind: "app", Origin: o})
		}
	case "keep-view":
		if !viewID.MatchString(a.View) {
			return errAction
		}
		if p != nil {
			t.keep(p, Place{Kind: "view", View: a.View})
		}
	case "unkeep":
		if p != nil {
			p.Place = nil
		}
	case "focus":
		if p != nil {
			t.Focus = new(p.ID)
		}
	case "close":
		if p != nil {
			t.close(p)
		}
	case "even", "resize":
		walk(t.Root, func(n *Node, _ int) {
			if n.ID == a.Split && n.Kind == "split" {
				n.Ratio = min(.99, max(.01, a.Ratio))
				if a.Do == "even" {
					n.Ratio = .5
				}
			}
		}, 0)
	default:
		return errAction
	}
	s.Visible = true
	return nil
}
