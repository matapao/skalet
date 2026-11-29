package system

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"strings"
)

// password stands in a command for a random password made when the step runs: Windows' net user takes one for a new
// user, which then signs in by S4U and never with it. It is printed as what it is and never written anywhere.
const password = "\x00password"

// Step is one change a plan makes, taken in order: a command, a file written, a folder made, or a path removed.
type Step struct {
	What string // what the step does, in a sentence
	// Command is a fixed program by absolute path, then its arguments: run as they are, never through a shell.
	Command []string
	// Write is a file the step writes: its text (Data) or a copy of a file (From), with its mode.
	Write *Write
	// MakeDir is a folder the step makes with the system's default rights (Windows; elsewhere install -d does it).
	MakeDir string
	// Remove is a path the step removes, with everything in it.
	Remove string
	// MayFail marks a step whose failure means there was nothing to do (a service that wasn't running).
	MayFail bool
	// Refused says how to take the step where the system refuses it to this program, as macOS may.
	Refused string
	// Owner makes the owner's token (internal/owner): the token itself is made as the step runs, and printed nowhere.
	Owner *OwnerToken
}

// Write is a file a step writes.
type Write struct {
	Path string
	Mode fs.FileMode
	Data []byte // the file's text, printed by --dry-run
	From string // or the file it copies (this skalet), printed by its path
	// UTF16 writes Data as UTF-16 with a byte order mark, as Windows' Task Scheduler reads XML.
	UTF16 bool
}

// Plan is what install or uninstall does on one system, in order.
type Plan struct {
	Action string // install or uninstall
	Layout Layout
	Steps  []Step
	Notes  []string // what the plan leaves, and why (the data uninstall keeps)
}

// Host carries out a plan's steps: the system itself, or a stand-in in tests.
type Host interface {
	Run(command []string) (output string, err error)
	Write(w Write) error
	MakeDir(path string) error
	Remove(path string) error
	// Password is a new random password for one step.
	Password() (string, error)
	// OwnerToken makes the owner's token and writes it, and its hash, where the step says.
	OwnerToken(t OwnerToken) error
}

// shown is a command as the person reads it: each argument quoted where it needs to be, and the password as what it is.
func shown(command []string) string {
	parts := make([]string, len(command))
	for i, arg := range command {
		switch {
		case arg == password:
			parts[i] = "<a random password, used once and kept nowhere>"
		case strings.Contains(arg, `"`):
			parts[i] = fmt.Sprintf("%q", arg)
		case arg == "" || strings.ContainsAny(arg, " \t'$`*?;&|<>()"):
			parts[i] = `"` + arg + `"` // a Windows path keeps its backslashes as they are
		default:
			parts[i] = arg
		}
	}
	return strings.Join(parts, " ")
}

// Print writes the plan as --dry-run shows it: every step, every command and every file with its text.
func Print(p Plan, out io.Writer) {
	_, _ = fmt.Fprintf(out, "skalet system %s, on %s, as an administrator:\n", p.Action, p.Layout.OS)
	if len(p.Steps) == 0 {
		_, _ = fmt.Fprintln(out, "  nothing to do")
	}
	for i, step := range p.Steps {
		_, _ = fmt.Fprintf(out, "%3d. %s\n", i+1, step.What)
		switch {
		case step.Command != nil:
			_, _ = fmt.Fprintf(out, "     %s\n", shown(step.Command))
		case step.Write != nil && step.Write.From != "":
			_, _ = fmt.Fprintf(out, "     copy %s to %s (%04o)\n", step.Write.From, step.Write.Path, step.Write.Mode)
		case step.Write != nil:
			_, _ = fmt.Fprintf(out, "     write %s (%04o):\n", step.Write.Path, step.Write.Mode)
			for line := range strings.SplitSeq(strings.TrimRight(string(step.Write.Data), "\n"), "\n") {
				_, _ = fmt.Fprintf(out, "       | %s\n", line)
			}
		case step.MakeDir != "":
			_, _ = fmt.Fprintf(out, "     make %s\n", step.MakeDir)
		case step.Remove != "":
			_, _ = fmt.Fprintf(out, "     remove %s\n", step.Remove)
		case step.Owner != nil:
			_, _ = fmt.Fprintf(out, "     write a new random token to %s (0600), and its SHA-256 to %s\n", step.Owner.Token,
				step.Owner.Hash)
		}
		if step.MayFail {
			_, _ = fmt.Fprintln(out, "     (a failure here means there was nothing to do)")
		}
	}
	for _, note := range p.Notes {
		_, _ = fmt.Fprintf(out, "Note: %s\n", note)
	}
}

// Apply takes the plan's steps in order, saying each as it goes, and stops at the first that fails, saying which and
// how to take it where the system refused it.
func Apply(p Plan, host Host, out io.Writer) error {
	for i, step := range p.Steps {
		_, _ = fmt.Fprintf(out, "%3d. %s\n", i+1, step.What)
		err := take(step, host)
		if err != nil && step.MayFail {
			_, _ = fmt.Fprintln(out, "     nothing to do")
			continue
		}
		if err != nil {
			message := fmt.Sprintf("step %d (%s) failed: %v", i+1, step.What, err)
			if step.Refused != "" {
				message += "\n" + step.Refused
			}
			return errors.New(message)
		}
	}
	for _, note := range p.Notes {
		_, _ = fmt.Fprintf(out, "Note: %s\n", note)
	}
	return nil
}

func take(step Step, host Host) error {
	switch {
	case step.Command != nil:
		command := step.Command
		for i, arg := range command {
			if arg != password {
				continue
			}
			secret, err := host.Password()
			if err != nil {
				return err
			}
			command = append([]string(nil), command...)
			command[i] = secret
		}
		output, err := host.Run(command)
		if err != nil {
			// What the program said, on its last lines; a password never appears in what net user prints.
			return fmt.Errorf("%s: %w%s", shown(step.Command), err, said(output))
		}
		return nil
	case step.Write != nil:
		return host.Write(*step.Write)
	case step.MakeDir != "":
		return host.MakeDir(step.MakeDir)
	case step.Remove != "":
		return host.Remove(step.Remove)
	case step.Owner != nil:
		return host.OwnerToken(*step.Owner)
	}
	return errors.New("a step with nothing to do")
}

// saidLines is how much of a failed program's output an error keeps: enough for its reason, not a whole log.
const saidLines = 4

func said(output string) string {
	lines := strings.Split(strings.TrimSpace(output), "\n")
	if len(lines) == 1 && lines[0] == "" {
		return ""
	}
	if len(lines) > saidLines {
		lines = lines[len(lines)-saidLines:]
	}
	return ": " + strings.Join(lines, " / ")
}
