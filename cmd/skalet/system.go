package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/user"
	"path/filepath"
	"runtime"
	"strings"

	"skalet.app/skalet/internal/server"
	"skalet.app/skalet/internal/system"
	"skalet.app/skalet/internal/version"
	"skalet.app/skalet/internal/web"
)

// What skalet system works on: this computer, or a test's stand-ins.
var (
	systemLayout              = func() system.Layout { return system.LayoutFor(runtime.GOOS, os.Getenv) }
	systemLook                = lookHere
	systemHost    system.Host = system.Machine{}
	systemRead                = os.ReadFile
	systemHealth              = system.Health
	systemRegular             = regularFile
)

// lookHere is what this computer has now, found by read-only means; asked is who the owner is, where install was told.
func lookHere(l system.Layout, asked system.Asked) system.State {
	executable, err := os.Executable()
	if err == nil {
		if real, err := filepath.EvalSymlinks(executable); err == nil {
			executable = real
		}
	}
	return system.Look(l, executable, system.Lookups{
		Run: system.Machine{}.Run,
		Exists: func(path string) bool {
			_, err := os.Stat(path)
			return err == nil
		},
		Read: os.ReadFile,
		User: func(name string) (string, bool) {
			u, err := user.Lookup(name)
			if err != nil {
				return "", false
			}
			return u.Uid, true
		},
		Group: func(name string) (string, bool) {
			g, err := user.LookupGroup(name)
			if err != nil {
				return "", false
			}
			return g.Gid, true
		},
		Person: func() (system.Person, error) {
			return system.FindPerson(runtime.GOOS, asked, os.Getenv,
				system.Accounts{IDs: idsOf, Name: nameOf, Home: homeOf, Current: currentUser})
		},
	})
}

// regularFile is whether a program is there: a regular file, following links.
func regularFile(path string) bool {
	info, err := os.Stat(path)
	if err != nil {
		return false
	}
	return info.Mode().IsRegular()
}

const systemUsage = "skalet system install|uninstall|status [--dry-run] [--purge] [--owner NAME] [--owner-local DIR] " +
	"[--node PATH] [--node-electron] [--keep-log]: Skalet as a service of its own OS user, started at boot"

// systemFlags are skalet system's flags.
type systemFlags struct {
	dryRun, purge, keepLog, electron bool
	asked                            system.Asked
	node                             string
}

// systemCommand is skalet system: install and uninstall need an administrator, and say every step before they take
// it; --dry-run prints them and changes nothing; status needs no one's rights. With --keep-log, what install or
// uninstall says goes to Skalet's setup log too, whole, its last line the failure where there is one, for the desktop
// app that ran it through the system's own prompt to say why.
func systemCommand(args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		return errors.New(systemUsage)
	}
	action := args[0]
	f, err := systemFlagsOf(action, args[1:], stderr)
	if err != nil {
		return err
	}
	layout := systemLayout()
	if action == "status" {
		system.ReadStatus(layout, systemLook(layout, f.asked), systemRead, systemHealth).Print(stdout)
		return nil
	}
	if !f.keepLog || f.dryRun || privileged() == "" {
		return systemChange(action, f, layout, stdout)
	}
	var said bytes.Buffer
	err = systemChange(action, f, layout, io.MultiWriter(stdout, &said))
	if err != nil {
		_, _ = fmt.Fprintf(&said, "failed: %s\n", strings.ReplaceAll(err.Error(), "\n", " "))
	}
	if kept := system.KeepLog(layout, said.Bytes()); kept != nil {
		_, _ = fmt.Fprintln(stderr, "skalet: the setup log wasn't kept:", kept)
	}
	return err
}

// systemFlagsOf reads an action's flags: --purge for uninstall alone, --node and --node-electron for install alone.
func systemFlagsOf(action string, args []string, stderr io.Writer) (systemFlags, error) {
	flags := flag.NewFlagSet("system "+action, flag.ContinueOnError)
	flags.SetOutput(stderr)
	var f systemFlags
	flags.BoolVar(&f.dryRun, "dry-run", false, "print every step and every file it would write, and change nothing")
	flags.BoolVar(&f.purge, "purge", false, "uninstall: remove Skalet's folders too, with the apps' data and sign-ins")
	flags.StringVar(&f.asked.Name, "owner", "", "the person who gets the owner's token, by login name (by default "+
		"who ran sudo or pkexec, else you)")
	flags.StringVar(&f.asked.Local, "owner-local", "", "on Windows, with --owner: that person's LOCALAPPDATA")
	flags.StringVar(&f.node, "node", "", "install: the Node Skalet runs its engine and Node apps on, outside every "+
		"home folder (by default the node on its PATH)")
	flags.BoolVar(&f.electron, "node-electron", false, "install: --node is Electron, run as Node")
	flags.BoolVar(&f.keepLog, "keep-log", false, "install and uninstall: keep what this says in Skalet's setup log "+
		"too, for the desktop app")
	if err := flags.Parse(args); err != nil {
		return f, err
	}
	known := action == "install" || action == "uninstall" || action == "status"
	if flags.NArg() > 0 || !known || (f.purge && action != "uninstall") ||
		((f.node != "" || f.electron) && action != "install") {
		return f, errors.New(systemUsage)
	}
	return f, nil
}

// systemChange is install or uninstall: its plan, printed with --dry-run, else taken by an administrator.
func systemChange(action string, f systemFlags, layout system.Layout, out io.Writer) error {
	state := systemLook(layout, f.asked)
	var plan system.Plan
	var err error
	if action == "install" {
		if state.Node, err = system.CheckNode(layout.OS, f.node, f.electron, state.Person, systemRegular); err != nil {
			return err
		}
		plan, err = system.InstallPlan(layout, state)
	} else {
		plan, err = system.UninstallPlan(layout, state, f.purge)
	}
	if err != nil {
		return err
	}
	if f.dryRun {
		system.Print(plan, out)
		return nil
	}
	if privileged() == "" {
		return fmt.Errorf("skalet system %s changes this computer's users and services: run it as an administrator "+
			"(sudo skalet system %s; on Windows, from a terminal run as administrator). --dry-run shows each step first",
			action, action)
	}
	return system.Apply(plan, systemHost, out)
}

// announce writes the launcher's address where --announce says, once it listens, as the record of a Skalet that
// already runs (schemas/start.schema.json): the file the person's desktop app reads to reach Skalet's service.
func announce(path string, stderr io.Writer) func(*server.Server) {
	if path == "" {
		return nil
	}
	return func(s *server.Server) { writeLauncher(path, s.LauncherPort(), stderr) }
}

// writeLauncher writes the record of this Skalet, its launcher on port, to path, for anyone here to read.
func writeLauncher(path string, port int, stderr io.Writer) {
	line, _ := json.Marshal(server.Existing{Existing: true, Skalet: version.Version, Launcher: web.Loopback(port),
		PID: os.Getpid()})
	if err := system.WriteShared(path, append(line, '\n')); err != nil {
		_, _ = fmt.Fprintln(stderr, "skalet: the launcher's address wasn't written to", path+":", err)
	}
}
