package system

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"strings"
	"time"
)

// password stands in a command for a random password, made once as a plan is applied and used by every step that
// names it: Windows' net user sets it for Skalet's user, and Task Scheduler takes it with the task, which it keeps in
// Windows' protected store (LSA) to start the task as that user. Skalet keeps it nowhere: it is printed as what it is,
// and never written to a file or a log.
const password = "\x00password"

// Step is one change a plan makes, taken in order: a command, a file written, a folder made, or a path removed.
// Folders and files in a folder another account controls are placed (Placed), never changed by path.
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
	// Gone is a fixed program and its arguments that finds what must be gone before the next step, run as Command is
	// until it fails, that is finds nothing, goneTries times at most (a service the system takes away a moment after
	// saying it has).
	Gone []string
	// MayFail marks a step whose failure means there was nothing to do (a service that wasn't running).
	MayFail bool
	// Refused says how to take the step where the system refuses it to this program, as macOS may.
	Refused string
	// Owner makes the owner's token (internal/owner): the token itself is made as the step runs, and printed nowhere.
	Owner *OwnerToken
	// Folder is a folder placed below one another account controls, its owner's and private (0700).
	Folder *Placed
	// Discard is a placed file taken away.
	Discard *Placed
	// Record is Skalet's record of the user and group install made (Made).
	Record *Record
	// Shared is the folder of Skalet's program and the program in it, given to the owner (Shared).
	Shared *Shared
	// Claim makes a folder anyone may have made first an administrator's alone, before anything goes in it (Claim).
	Claim *Claim
	// Batch gives a Windows user the right to log on as a batch job, or takes it away (BatchLogon).
	Batch *BatchLogon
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
	// Warnings are what the plan stops, said before its first step: installed apps this program can't read.
	Warnings []string
	Steps    []Step
	Notes    []string // what the plan leaves, and why (the data uninstall keeps)
}

// Host carries out a plan's steps: the system itself, or a stand-in in tests.
type Host interface {
	Run(command []string) (output string, err error)
	Write(w Write) error
	MakeDir(path string) error
	Remove(path string) error
	// Password is a new random password, asked for once as a plan is applied.
	Password() (string, error)
	// OwnerToken makes the owner's token and writes it, and its hash, where the step says.
	OwnerToken(t OwnerToken) error
	// Folder places a folder, Discard takes a placed file away, and Record writes Skalet's record of its accounts.
	Folder(p Placed) error
	Discard(p Placed) error
	Record(r Record) error
	// Shared places Skalet's program and its folder, the owner's; Claim makes a folder an administrator's alone.
	Shared(s Shared) error
	Claim(c Claim) error
	// BatchLogon gives a Windows user the right to log on as a batch job, or takes it away.
	BatchLogon(b BatchLogon) error
}

// shown is a command as the person reads it: each argument quoted where it needs to be, and the password as what it is.
func shown(command []string) string {
	parts := make([]string, len(command))
	for i, arg := range command {
		switch {
		case arg == password:
			parts[i] = "<a random password made for this run, which only Windows keeps>"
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
	warn(p, out)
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
		case step.Gone != nil:
			_, _ = fmt.Fprintf(out, "     wait until %s finds nothing, %s at most\n", shown(step.Gone), goneEvery*goneTries)
		case step.Owner != nil:
			_, _ = fmt.Fprintf(out, "     write a new random token to %s (0600), and its SHA-256 to %s (0600), each "+
				"its owner's, from the folder above it as it is\n", step.Owner.Token.Full(), step.Owner.Hash.Full())
		case step.Folder != nil:
			_, _ = fmt.Fprintf(out, "     make %s (0700), %s, from %s as it is, never through a link\n",
				step.Folder.Full(), ownedBy(step.Folder.Owner), step.Folder.Under)
		case step.Discard != nil:
			_, _ = fmt.Fprintf(out, "     remove %s, from %s as it is\n", step.Discard.Full(), step.Discard.Under)
		case step.Record != nil:
			_, _ = fmt.Fprintf(out, "     write %s (0644): the user %s and the group %s, with their ids\n",
				step.Record.Path, step.Record.Made.User, orNone(step.Record.Made.Group))
		case step.Shared != nil:
			printShared(*step.Shared, out)
		case step.Claim != nil:
			_, _ = fmt.Fprintf(out, "     make %s, and all in it, the administrators' alone, whoever made it: refused if "+
				"it or anything in it is a link; its owner Administrators; its rights SYSTEM and Administrators full, "+
				"Users read, none inherited (icacls)\n", step.Claim.Path)
		case step.Batch != nil:
			printBatch(*step.Batch, out)
		}
		if step.MayFail {
			_, _ = fmt.Fprintln(out, "     (a failure here means there was nothing to do)")
		}
	}
	for _, note := range p.Notes {
		_, _ = fmt.Fprintf(out, "Note: %s\n", note)
	}
}

// warn says the plan's warnings, ahead of its steps.
func warn(p Plan, out io.Writer) {
	for _, warning := range p.Warnings {
		_, _ = fmt.Fprintf(out, "Warning: %s\n", warning)
	}
}

// Apply takes the plan's steps in order, saying each as it goes, and stops at the first that fails, saying which and
// how to take it where the system refused it.
func Apply(p Plan, host Host, out io.Writer) error {
	// One password for the whole run: the user is given it, and the task registered with it.
	made := ""
	secret := func() (string, error) {
		if made == "" {
			s, err := host.Password()
			if err != nil {
				return "", err
			}
			made = s
		}
		return made, nil
	}
	warn(p, out)
	for i, step := range p.Steps {
		_, _ = fmt.Fprintf(out, "%3d. %s\n", i+1, step.What)
		err := take(step, host, secret)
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

func take(step Step, host Host, secret func() (string, error)) error {
	switch {
	case step.Command != nil:
		command := step.Command
		for i, arg := range command {
			if arg != password {
				continue
			}
			value, err := secret()
			if err != nil {
				return err
			}
			command = append([]string(nil), command...)
			command[i] = value
		}
		output, err := host.Run(command)
		if err != nil {
			// What the program said, on its last lines; a password never appears in what net user or schtasks prints.
			return fmt.Errorf("%s: %w%s", shown(step.Command), err, said(output))
		}
		return nil
	case step.Write != nil:
		return host.Write(*step.Write)
	case step.MakeDir != "":
		return host.MakeDir(step.MakeDir)
	case step.Remove != "":
		return host.Remove(step.Remove)
	case step.Gone != nil:
		return gone(step.Gone, host)
	case step.Owner != nil:
		return host.OwnerToken(*step.Owner)
	case step.Folder != nil:
		return host.Folder(*step.Folder)
	case step.Discard != nil:
		return host.Discard(*step.Discard)
	case step.Record != nil:
		return host.Record(*step.Record)
	case step.Shared != nil:
		return host.Shared(*step.Shared)
	case step.Claim != nil:
		return host.Claim(*step.Claim)
	case step.Batch != nil:
		return host.BatchLogon(*step.Batch)
	}
	return errors.New("a step with nothing to do")
}

// printBatch says how the batch logon right is given or taken, as --dry-run prints it.
func printBatch(b BatchLogon, out io.Writer) {
	if b.Grant {
		_, _ = fmt.Fprintf(out, "     give %s the right to log on as a batch job (%s), which a task registered with its "+
			"password needs to start: %s\\secedit.exe exports the user rights, that line alone gets %s's SID, and "+
			"secedit configures them again; its files in a private temporary folder, removed after\n",
			b.User, batchRight, b.System32, b.User)
		return
	}
	_, _ = fmt.Fprintf(out, "     take %s's SID out of the right to log on as a batch job (%s), the same way through "+
		"%s\\secedit.exe; a right it doesn't have is nothing to do\n", b.User, batchRight, b.System32)
}

// printShared says how the program and its folder are placed, as --dry-run prints it.
func printShared(s Shared, out io.Writer) {
	folder := join(s.Under, s.Name)
	if s.From == "" {
		_, _ = fmt.Fprintf(out, "     give %s (0755) and its folder %s (0755) to %s, from %s as it is, never through "+
			"a link\n", join(folder, s.File), folder, ownerName(s.Owner), s.Under)
		return
	}
	_, _ = fmt.Fprintf(out, "     copy %s to %s (0755), its folder %s (0755), both %s, from %s as it is, never "+
		"through a link\n", s.From, join(folder, s.File), folder, ownerName(s.Owner), s.Under)
}

// ownerName is an owner as --dry-run prints it.
func ownerName(o Owner) string { return o.User + ":" + o.Group + "'s" }

// ownedBy says whose a placed folder is, as --dry-run prints it.
func ownedBy(o Owner) string {
	if o.User == "" {
		return "with the rights of the folder above it"
	}
	return o.User + ":" + o.Group + "'s"
}

func orNone(name string) string {
	if name == "" {
		return "(none)"
	}
	return name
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

// A Gone step's command is run every goneEvery, goneTries times at most: launchd takes a service it has booted out
// away while its process ends, which takes it a second or two; ten seconds is more than it takes, and short to wait.
const goneTries = 40

var goneEvery = 250 * time.Millisecond // a test's own, shorter

// gone runs command until it finds nothing, or says what it finds is still there.
func gone(command []string, host Host) error {
	for range goneTries {
		if !finds(command, host) {
			return nil
		}
		time.Sleep(goneEvery)
	}
	return fmt.Errorf("%s still finds it after %s", shown(command), goneEvery*goneTries)
}

// finds says whether command, which fails where it finds nothing, found something.
func finds(command []string, host Host) bool {
	_, err := host.Run(command)
	return err == nil
}
