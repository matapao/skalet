// Command skalet is Skalet: a host for apps. `skalet` (or `skalet serve`) runs it; the other commands manage the
// apps of the Skalet that owns the data folder.
package main

import (
	"context"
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
	"skalet.app/skalet/internal/version"
)

const usage = `Usage: skalet [command] [flags]

Commands:
  serve                  run Skalet (the default)
  list                   the installed apps
  install <folder|.tgz>  install an app, or update it to a newer version (--force: any version)
  update <folder|.tgz>   the same as install
  remove <id>            remove an app; its data moves aside (--purge: removed too)
  start|stop|restart <id>
  logs <id>              an app's log
  address                the launcher's address of the Skalet that runs on this data folder: what the desktop app
                         asks a Skalet on another computer, over SSH, before it reaches it
  owner-token            the owner's token in this account, for the desktop app over SSH: to a program, never a
                         terminal; the app sends it only to a launcher that proves it holds its hash
  dev <folder>           an app while it is made: installed from the folder, its data kept, started, and installed
                         again whenever a file there changes, until Ctrl-C
  spaces --manifest <skalet.json> [--url listener=http://host:port]
                         Spaces for an app that hosts itself: prints its start line, serves until stopped
                         (SKALET_EXIT_WITH_STDIN=1: until stdin closes)
  system install|uninstall|status [--dry-run] [--purge] [--owner NAME] [--owner-local DIR] [--node PATH]
                [--node-electron] [--keep-log]
                         Skalet as a service of its own OS user, started at boot: install and uninstall ask for an
                         administrator and say every step first; --dry-run prints them and changes nothing
  mcp                    Skalet's own MCP server, over stdio: for an agent, here or over SSH, that manages it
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
	case "list", "install", "update", "remove", "start", "stop", "restart", "logs":
		err = appCommand(command, args, stdout, stderr)
	case "dev":
		err = devCommand(args, stdout, stderr)
	case "address":
		err = addressCommand(args, stdout, stderr)
	case "owner-token":
		err = ownerTokenCommand(args, stdout)
	case "mcp":
		err = mcpCommand(args, os.Stdin, stdout, stderr)
	case "spaces":
		err = spacesCommand(args, stdout, stderr)
	case "system":
		err = systemCommand(args, stdout, stderr)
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
	flags.BoolVar(&o.Open, "open", false, "open the launcher in a browser")
	announceTo := flags.String("announce", "", "write the launcher's address to this file, for anyone here to read")
	asMe := flags.Bool("as-me", false, "run as you rather than Skalet's own user: your choice, logged at every start "+
		"(also SKALET_AS_ME=1)")
	nodeProgram := flags.String("node", "", "the Node the engine and Node apps run on (also SKALET_NODE; this wins)")
	nodeElectron := flags.Bool("node-electron", false, "--node is Electron, run as Node (also SKALET_NODE_ELECTRON=1)")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() > 0 {
		return fmt.Errorf("unknown argument %q; see skalet help", flags.Arg(0))
	}
	if err := giveNode(*nodeProgram, *nodeElectron); err != nil {
		return err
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
	if os.Getenv("SKALET_EXIT_WITH_STDIN") == "1" {
		// The program that started Skalet ends it by closing its stdin, even when it was killed and could say nothing.
		go func() {
			_, _ = io.Copy(io.Discard, os.Stdin)
			stop()
		}()
	}
	err := server.Run(ctx, o, announce(*announceTo, stderr))
	if errors.Is(err, server.ErrRestart) {
		// The owner asked for a restart (POST /api/owner/restart): everything is stopped and the folder released, and
		// Skalet starts again from its program, which their desktop app may have just replaced.
		return restartSelf()
	}
	return err
}
