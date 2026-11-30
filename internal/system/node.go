package system

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf16"
)

// Node is the Node Skalet's service runs its engine and its Node apps on, as install gives it: --node, and
// --node-electron for the desktop app's own Electron run as Node. Skalet's own user reaches no person's Node, in their
// home, and launchd gives it no PATH to Homebrew's; the service definition passes it to serve in its arguments, so
// Windows' task needs no environment. Program "" gives none: the service looks for node on its PATH.
type Node struct {
	Program  string
	Electron bool
}

// args are serve's arguments that give it n.
func (n Node) args() []string {
	if n.Program == "" {
		return nil
	}
	if n.Electron {
		return []string{"--node", n.Program, "--node-electron"}
	}
	return []string{"--node", n.Program}
}

// said is n in a step's sentence: which Node the definition gives Skalet, and that Skalet's own user must reach it.
func (n Node) said() string {
	if n.Program == "" {
		return ", with no Node of its own: it runs the node on its PATH"
	}
	electron := ""
	if n.Electron {
		electron = " (Electron, run as Node)"
	}
	return ", which gives Skalet the Node at " + n.Program + electron + ", which Skalet's own user must reach"
}

// homeFolders are where systems keep people's homes, which Skalet's own user can't read: a Node there is refused.
var homeFolders = []string{"/Users/", "/home/", "/root/", "/var/root/"}

// CheckNode is the Node install gives the service, or why it can't: an absolute path to a program that is there
// (regular says so, following links), outside every home folder, where Skalet's own user reaches it: the desktop app's
// own, as /Applications/Skalet.app holds it. person's home is refused too, wherever it is.
func CheckNode(goos, program string, electron bool, person Person, regular func(string) bool) (Node, error) {
	if program == "" {
		if electron {
			return Node{}, fmt.Errorf("--node-electron says the Node --node names is Electron: give --node too")
		}
		return Node{}, nil
	}
	windows := goos == "windows"
	if strings.IndexFunc(program, unicode.IsControl) >= 0 || (windows && strings.ContainsAny(program, `"<>|*?`)) {
		return Node{}, fmt.Errorf("--node %q isn't a path Skalet can give its service", program)
	}
	unixPath := strings.HasPrefix(program, "/")
	if !absolute(program) || windows == unixPath {
		return Node{}, fmt.Errorf("--node %s isn't an absolute path", program)
	}
	if slices.Contains(strings.FieldsFunc(program, func(r rune) bool { return r == '/' || r == '\\' }), "..") {
		return Node{}, fmt.Errorf("--node %s goes up a folder: give its path as it is", program)
	}
	if inHome(goos, program, person) {
		return Node{}, fmt.Errorf("--node %s is in a person's home folder, which Skalet's own user can't open: give "+
			"it a Node outside every home, such as the desktop app's own in the Applications folder", program)
	}
	if !regular(program) {
		return Node{}, fmt.Errorf("--node %s isn't a program that is there", program)
	}
	return Node{Program: program, Electron: electron}, nil
}

// inHome is whether a path is in a person's home folder: a system's place for homes, or person's own.
func inHome(goos, path string, person Person) bool {
	if goos == "windows" {
		lower := strings.ToLower(path)
		if len(lower) > 2 && strings.HasPrefix(lower[2:], `\users\`) {
			return true
		}
		return person.Home != "" && strings.HasPrefix(lower, strings.ToLower(strings.TrimRight(person.Home, `\`))+`\`)
	}
	for _, home := range homeFolders {
		if strings.HasPrefix(path, home) {
			return true
		}
	}
	return person.Home != "" && strings.HasPrefix(path, strings.TrimRight(person.Home, "/")+"/")
}

// xmlText is a value as text in a plist's or a task's XML.
func xmlText(value string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;", "'", "&apos;").Replace(value)
}

// fromXML is xmlText's text as it was.
func fromXML(text string) string {
	return strings.NewReplacer("&lt;", "<", "&gt;", ">", "&quot;", `"`, "&apos;", "'", "&amp;", "&").Replace(text)
}

// systemdArg is one argument of a unit's ExecStart: as it is where it holds nothing systemd reads, else double-quoted,
// with its backslashes and quotes escaped, and $ and % doubled, as systemd expands both.
func systemdArg(value string) string {
	if value != "" && strings.Trim(value, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789/._+-:@,=") == "" {
		return value
	}
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`, "$", "$$", "%", "%%").Replace(value) + `"`
}

// fromSystemd is a quoted systemdArg as it was.
func fromSystemd(quoted string) string {
	if !strings.HasPrefix(quoted, `"`) {
		return quoted
	}
	inner := strings.TrimSuffix(strings.TrimPrefix(quoted, `"`), `"`)
	return strings.NewReplacer(`\\`, `\`, `\"`, `"`, "$$", "$", "%%", "%").Replace(inner)
}

// The Node a service definition gives Skalet, as each system's definition writes it.
var (
	plistNode = regexp.MustCompile(`<string>--node</string>\s*<string>([^<]*)</string>`)
	taskNode  = regexp.MustCompile(`--node "([^"]*)"`)
	unitNode  = regexp.MustCompile(`--node ("(?:[^"\\]|\\.)*"|\S+)`)
)

// NodeOf is the Node a service definition gives Skalet: the plist, the unit, or the task's XML in UTF-16.
func NodeOf(definition []byte) Node {
	text := string(definition)
	if len(definition) >= 2 && definition[0] == 0xff && definition[1] == 0xfe {
		units := make([]uint16, 0, len(definition)/2)
		for i := 2; i+1 < len(definition); i += 2 {
			units = append(units, uint16(definition[i])|uint16(definition[i+1])<<8)
		}
		text = string(utf16.Decode(units))
	}
	electron := strings.Contains(text, "--node-electron")
	var m []string
	switch {
	case strings.Contains(text, "<plist"):
		if m = plistNode.FindStringSubmatch(text); m != nil {
			return Node{Program: fromXML(m[1]), Electron: electron}
		}
	case strings.Contains(text, "<Task"):
		if m = taskNode.FindStringSubmatch(text); m != nil {
			return Node{Program: fromXML(m[1]), Electron: electron}
		}
	default:
		if m = unitNode.FindStringSubmatch(text); m != nil {
			return Node{Program: fromSystemd(m[1]), Electron: electron}
		}
	}
	return Node{}
}
