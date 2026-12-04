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

	"skalet.app/skalet/internal/apps"
	"skalet.app/skalet/internal/paths"
	"skalet.app/skalet/internal/server"
	"skalet.app/skalet/internal/system"
	"skalet.app/skalet/internal/version"
	"skalet.app/skalet/internal/web"
)

// What skalet system works on: this computer, or a test's stand-ins.
var (
	systemLayout             = func() system.Layout { return system.LayoutFor(runtime.GOOS, os.Getenv) }
	systemLook               = lookHere
	systemHost   system.Host = system.Machine{}
	systemRead               = os.ReadFile
	systemHealth             = system.Health
	systemApps               = apps.Unreadable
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

const systemUsage = "skalet system install|uninstall|status [--dry-run] [--purge] [--owner NAME] [--owner-local DIR] " +
	"[--keep-log]: Skalet as a service of its own OS user, started at boot"

// systemFlags are skalet system's flags.
type systemFlags struct {
	dryRun, purge, keepLog bool
	asked                  system.Asked
}

// systemCommand is skalet system: install and uninstall need an administrator, and say every step before they take
// it; --dry-run prints them and changes nothing; status needs no one's rights. With --keep-log, what install or
// uninstall says goes to Skalet's setup log too, including the failure when a step stops, for the owner to read why
// the installer that ran it failed.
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

// systemFlagsOf reads the service action flags. Only uninstall accepts --purge.
func systemFlagsOf(action string, args []string, stderr io.Writer) (systemFlags, error) {
	flags := flag.NewFlagSet("system "+action, flag.ContinueOnError)
	flags.SetOutput(stderr)
	var f systemFlags
	flags.BoolVar(&f.dryRun, "dry-run", false, "print every step and every file it would write, and change nothing")
	flags.BoolVar(&f.purge, "purge", false, "uninstall: remove Skalet's folders too, with the apps' data and sign-ins")
	flags.StringVar(&f.asked.Name, "owner", "", "the person who gets the owner's token, by login name (by default "+
		"who ran sudo or pkexec, else you)")
	flags.StringVar(&f.asked.Local, "owner-local", "", "on Windows, with --owner: that person's LOCALAPPDATA")
	flags.BoolVar(&f.keepLog, "keep-log", false, "install and uninstall: keep what this says in Skalet's setup log "+
		"too, for diagnostics")
	if err := flags.Parse(args); err != nil {
		return f, err
	}
	known := action == "install" || action == "uninstall" || action == "status"
	if flags.NArg() > 0 || !known || (f.purge && action != "uninstall") {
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
		// The apps the Skalet in place installed, which this one may not read: said before anything changes.
		var problem error
		if state.Unreadable, problem = systemApps(paths.Data(layout.Data)); problem != nil {
			state.AppsProblem = problem.Error()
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
	if err := system.Apply(plan, systemHost, out); err != nil {
		return err
	}
	if action == "install" {
		_, _ = fmt.Fprintln(out, "Skalet is installed as a local background service. Use Open Skalet from your applications or run skalet open from your login to authorize your browser.")
		status := system.ReadStatus(layout, state, systemRead, systemHealth)
		if status.Answers {
			_, _ = fmt.Fprintln(out, "Workspace address:", status.Launcher)
		} else {
			_, _ = fmt.Fprintf(out, "The usual localhost address is %s. Open Skalet finds the active port. Use skalet address to print it.\n", web.Loopback(server.DefaultPort))
		}
		_, _ = fmt.Fprintln(out, "Bookmark the workspace to use a tab, or install it from your browser for a separate app window. Both use the same service.")
	}
	return nil
}

// announce writes the launcher's address where --announce says, once it listens, as the record of a Skalet that
// already runs (schemas/start.schema.json): the file the CLI reads to reach Skalet's service.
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
