package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/user"
	"path/filepath"
	"runtime"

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
)

// lookHere is what this computer has now, found by read-only means.
func lookHere(l system.Layout) system.State {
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
			return system.FindPerson(runtime.GOOS, os.Getenv, homeOf, currentUser)
		},
	})
}

const systemUsage = "skalet system install|uninstall|status [--dry-run] [--purge]: Skalet as a service of its own " +
	"OS user, started at boot"

// systemCommand is skalet system: install and uninstall need an administrator, and say every step before they take
// it; --dry-run prints them and changes nothing; status needs no one's rights.
func systemCommand(args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		return errors.New(systemUsage)
	}
	action := args[0]
	flags := flag.NewFlagSet("system "+action, flag.ContinueOnError)
	flags.SetOutput(stderr)
	dryRun := flags.Bool("dry-run", false, "print every step and every file it would write, and change nothing")
	purge := flags.Bool("purge", false, "uninstall: remove Skalet's folders too, with the apps' data and sign-ins")
	if err := flags.Parse(args[1:]); err != nil {
		return err
	}
	if flags.NArg() > 0 || (*purge && action != "uninstall") {
		return errors.New(systemUsage)
	}
	layout := systemLayout()
	state := systemLook(layout)
	var plan system.Plan
	var err error
	switch action {
	case "status":
		system.ReadStatus(layout, state, systemRead, systemHealth).Print(stdout)
		return nil
	case "install":
		plan, err = system.InstallPlan(layout, state)
	case "uninstall":
		plan, err = system.UninstallPlan(layout, state, *purge)
	default:
		return errors.New(systemUsage)
	}
	if err != nil {
		return err
	}
	if *dryRun {
		system.Print(plan, stdout)
		return nil
	}
	if privileged() == "" {
		return fmt.Errorf("skalet system %s changes this computer's users and services: run it as an administrator "+
			"(sudo skalet system %s; on Windows, from a terminal run as administrator). --dry-run shows each step first",
			action, action)
	}
	return system.Apply(plan, systemHost, stdout)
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
