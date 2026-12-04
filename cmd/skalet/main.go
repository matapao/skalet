// Command skalet is Skalet: a host for apps. `skalet` (or `skalet serve`) runs it; the other commands manage the
// apps of the Skalet that owns the data folder.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"skalet.app/skalet/internal/device"
	"skalet.app/skalet/internal/server"
	"skalet.app/skalet/internal/tasksandbox"
	"skalet.app/skalet/internal/version"
)

const usage = `Usage: skalet [command] [flags]

Commands:
  serve                  run Skalet (the default)
  list                   the installed apps
  install <folder|.tgz>  install an app, or update it to a newer version (--force: any version): from anywhere you
                         can read, its package's bytes sent to Skalet as Add an app sends them
  update <folder|.tgz>   the same as install
  remove <id>            remove an app; its data moves aside (--purge: removed too)
  grant-https APP NAME METHOD URL   grant one exact GET or POST route until host restart or app update
  share-folder [--write] APP NAME DIR   share the selected directory while this command runs
  revoke-resource APP NAME   revoke a named grant
  open                   authorize and open the workspace in your browser
  open --install-shortcut create Open Skalet in this user's applications menu
  open --ssh user@host   open a remote workspace and keep its SSH connection running
  verify-task-tree       exercise the native desktop sandbox with three generations of test processes
  address                print the running workspace's loopback address
  dev <folder>           an app while it is made: installed from the folder, its data kept, and installed again
                         whenever a file there changes, until Ctrl-C
  spaces --manifest <skalet.json> [--url listener=http://host:port]
                         Spaces for an app that hosts itself: prints its start line, serves until stopped
                         (SKALET_EXIT_WITH_STDIN=1: until stdin closes)
  system install|uninstall|status [--dry-run] [--purge] [--owner NAME] [--owner-local DIR]
                [--keep-log]
                         Skalet as a service of its own OS user, started at boot: install and uninstall ask for an
                         administrator and say every step first; --dry-run prints them and changes nothing
  mcp                    Skalet's own MCP server, over stdio: for an agent, here or over SSH, that manages it
  logs [-f] [-n LINES]   Skalet's log, its last lines (-f: followed until Ctrl-C): its service's where skalet system
                         install set one up, else, or with --data, the log Skalet keeps in the data folder
  version                print Skalet's version

Every command takes --data DIR (default SKALET_DATA or ~/.skalet).

Flags of serve:
`

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	command := "serve"
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		command, args = args[0], args[1:]
	}
	var err error
	switch command {
	case "serve":
		err = serve(args, stdout, stderr)
	case "list", "install", "update", "remove":
		err = appCommand(command, args, stdout, stderr)
	case "grant-https", "share-folder", "revoke-resource":
		err = resourceCommand(command, args, stdout, stderr)
	case "dev":
		err = devCommand(args, stdout, stderr)
	case "open":
		err = openCommand(args, stdout, stderr)
	case "browser-link":
		err = browserLinkCommand(args, stdout)
	case "address":
		err = addressCommand(args, stdout, stderr)
	case "mcp":
		err = mcpCommand(args, os.Stdin, stdout, stderr)
	case "logs":
		err = logsCommand(args, stdout, stderr)
	case "spaces":
		err = spacesCommand(args, stdout, stderr)
	case "system":
		err = systemCommand(args, stdout, stderr)
	case "verify-task-tree":
		if len(args) != 0 {
			err = errors.New("verify-task-tree takes no arguments")
			break
		}
		report := tasksandbox.Verify(context.Background(), "")
		err = json.NewEncoder(stdout).Encode(report)
		if err == nil && !report.Passed {
			err = errors.New(report.Problem)
		}
	case "task-boundary-probe":
		err = tasksandbox.Probe(context.Background(), args, stderr)
	case "version":
		// The version alone on its first line, as programs read it; then which variant of the build this is.
		_, _ = fmt.Fprintln(stdout, version.Version)
		_, _ = fmt.Fprintln(stdout, "variant: "+server.Variant)
	case "help":
		_, _ = fmt.Fprint(stdout, usage)
	default:
		err = fmt.Errorf("unknown command %q; see skalet help", command)
	}
	if errors.Is(err, flag.ErrHelp) {
		return 0
	}
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "skalet:", err)
		return 1
	}
	return 0
}

// privileged says why this process has the system's own rights, or "": device.Privileged, or a test's stand-in.
var privileged = device.Privileged

// refusePrivileged stops a Skalet that would serve with the system's own rights: it runs as a standard user, never
// as root or an elevated administrator, wherever it runs. A container gives it a user of its own.
func refusePrivileged() error {
	if why := privileged(); why != "" {
		return fmt.Errorf("won't run as %s: run Skalet as a standard user, never with an administrator's rights "+
			"(in a container, as a user of its own: Skalet's image runs as 65532)", why)
	}
	return nil
}

func serve(args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("serve", flag.ContinueOnError)
	flags.SetOutput(stderr)
	o := server.Options{Out: stdout}
	flags.StringVar(&o.Data, "data", "", "the data folder (default SKALET_DATA or ~/.skalet)")
	flags.IntVar(&o.Port, "port", server.DefaultPort, "the launcher's port on 127.0.0.1")
	// The parts this build carries add their own flags.
	o.Parts = server.Parts()
	for _, p := range o.Parts {
		if p.Flags != nil {
			p.Flags(flags)
		}
	}
	openPage := flags.Bool("open", false, "authorize and open the launcher in a browser")
	announceTo := flags.String("announce", "", "write the launcher's address to this file, for anyone here to read")
	asMe := flags.Bool("as-me", false, "run the launcher and apps under your login, with native agents disabled "+
		"(also SKALET_AS_ME=1)")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() > 0 {
		return fmt.Errorf("unknown argument %q; see skalet help", flags.Arg(0))
	}
	if *openPage {
		o.Open = openLocalAddress
	}
	if err := refusePrivileged(); err != nil {
		return err
	}
	if err := ownUser(&o, asMeAsked(*asMe), stderr); err != nil {
		return err
	}
	flags.Visit(func(f *flag.Flag) { o.PortSet = o.PortSet || f.Name == "port" })
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	err := server.Run(ctx, o, announce(*announceTo, stderr))
	if errors.Is(err, server.ErrRestart) {
		// The owner asked for a restart (POST /api/owner/restart): everything is stopped and the folder released, and
		// Skalet starts again from its program, which the owner may have just updated.
		return restartSelf()
	}
	return err
}
