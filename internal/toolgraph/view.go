package toolgraph

import (
	"strings"
	"unicode/utf8"
)

// Outline is what the agent at c's entry is told before any tool, in the app's own words alone: its node on the first
// line, then what it exports, each node by its title and description with its own nested under it, each tool by its
// name and title, each resource by its address, once, cut at a whole line within OutlineChars. A node with neither title nor description is no line
// of its own: what it holds is told at its place. A node that answers on its own is a tool's line, by its tool's name
// and its words, with nothing under it.
func (c *Compiled) Outline() string {
	root := c.nodes[c.entry]
	lines := []string{}
	if said := titled(root.Title, root.Description); said != "" {
		lines = append(lines, said)
	}
	told := map[string]bool{c.entry: true}
	var tell func(node string, depth int)
	tell = func(node string, depth int) {
		for _, link := range c.nodes[node].Exports {
			if told[link] {
				continue
			}
			told[link] = true
			item := strings.Repeat("  ", depth) + "- "
			if c.readable[link] != "" {
				lines = append(lines, item+link)
				continue
			}
			if t := c.tools[link]; t != nil {
				if t.title == link {
					lines = append(lines, item+link)
				} else {
					lines = append(lines, item+link+": "+t.title)
				}
				continue
			}
			said := titled(c.nodes[link].Title, c.nodes[link].Description)
			switch {
			case c.nodes[link].Run != nil:
				lines = append(lines, item+c.prefix+link+": "+said)
			case said == "":
				tell(link, depth)
			default:
				lines = append(lines, item+said)
				tell(link, depth+1)
			}
		}
	}
	tell(c.entry, 0)
	text := ""
	for _, line := range lines {
		if utf8.RuneCountInString(text)+utf8.RuneCountInString(line)+1 > OutlineChars {
			break
		}
		text += line + "\n"
	}
	return strings.TrimRight(text, "\n")
}

func titled(title, description string) string {
	said := strings.Join(strings.Fields(description), " ")
	switch {
	case said == "":
		return title
	case title == "":
		return said
	}
	return title + ": " + said
}

// Menu is what the agent at c's entry may call now, of listed, the turn's tools it may call now: every one it sees, and
// the tool of every node it sees that answers on its own, in the graph's order. How it finds among them is its
// runtime's.
func (c *Compiled) Menu(listed []map[string]any) []map[string]any {
	byName := map[string]map[string]any{}
	for _, spec := range listed {
		name, _ := spec["name"].(string)
		byName[name] = spec
	}
	menu := []map[string]any{}
	for _, id := range c.order {
		if _, answers := c.Answers(id); answers {
			menu = append(menu, c.Tool(id))
		} else if spec := byName[id]; spec != nil && c.tools[id] != nil {
			menu = append(menu, spec)
		}
	}
	return menu
}

// QuestionInput is the input of a node that answers on its own and declares none: a question.
var QuestionInput = map[string]any{"type": "object", "additionalProperties": false, "required": []string{"question"}, "properties": map[string]any{
	"question": map[string]any{"type": "string", "minLength": 1, "maxLength": QuestionChars, "pattern": `\S`},
}}
