package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"regexp"
	"skalet.app/skalet/internal/apps"
	"skalet.app/skalet/internal/launcher"
	"skalet.app/skalet/internal/paths"
	"skalet.app/skalet/internal/server"
	"skalet.app/skalet/internal/web"
	"slices"
	"strconv"
	"strings"
	"syscall"
)

// This record travels only over the owner's SSH channel. The OS owner token never leaves the remote machine.
type browserLink struct {
	Launcher string `json:"launcher"`
	Ports    []int  `json:"ports,omitempty"`
	Ticket   string `json:"ticket,omitempty"`
	// tab: the browser keeps its grant in the tab it opens alone, as it does for a workspace reached over SSH, whose
	// ports are free on this computer whenever the connection is down.
	tab bool
}

func loopbackPort(address string) (int, error) {
	u, err := url.Parse(address)
	if err == nil && u.Scheme == "http" && u.Hostname() == "127.0.0.1" && u.User == nil && u.RawQuery == "" && u.Fragment == "" && (u.Path == "" || u.Path == "/") {
		port, e := strconv.Atoi(u.Port())
		if e == nil && port > 0 && port <= 65535 {
			return port, nil
		}
	}
	return 0, errors.New("invalid loopback launcher address")
}

func localBrowser(ctx context.Context, data string, ports, issue bool) (browserLink, error) {
	dir, err := paths.DataDir(data)
	if err != nil {
		return browserLink{}, err
	}
	address, ok := running(ctx, paths.Data(dir))
	if !ok {
		return browserLink{}, errors.New("no running workspace found: Skalet runs as a service, which skalet system install sets up")
	}
	link := browserLink{Launcher: address}
	if ports {
		port, err := loopbackPort(address)
		if err != nil {
			return link, err
		}
		link.Ports = []int{port}
		var listing struct{ Apps []apps.View }
		if err := call(ctx, http.MethodGet, address+"/api/apps", nil, "", &listing); err != nil {
			return link, err
		}
		for _, app := range listing.Apps {
			for _, listener := range app.Listeners {
				if listener.Audience == "owner" && listener.URL != nil {
					p, err := loopbackPort(*listener.URL)
					if err != nil {
						return link, err
					}
					link.Ports = append(link.Ports, p)
				}
			}
		}
		slices.Sort(link.Ports)
		link.Ports = slices.Compact(link.Ports)
	}
	if issue {
		link.Ticket, err = browserTicket(ctx, address)
		if err != nil {
			return link, err
		}
	}

	return link, nil
}

func browserTicket(ctx context.Context, address string) (string, error) {
	var reply struct{ Ticket string }
	err := call(ctx, http.MethodPost, address+launcher.BrowserTicketPath, nil, "", &reply)
	return reply.Ticket, err
}
func openLocalAddress(ctx context.Context, address string) error {
	ticket, err := browserTicket(ctx, address)
	if err != nil {
		return err
	}
	return (browserLink{Launcher: address, Ticket: ticket}).open(ctx)
}

func (link browserLink) open(ctx context.Context) error {
	address, err := link.address()
	if err != nil {
		return err
	}
	return server.OpenBrowser(ctx, address)
}

// address is the launcher's address the browser opens, its ticket in the fragment.
func (link browserLink) address() (string, error) {
	if _, err := loopbackPort(link.Launcher); err != nil {
		return "", err
	}
	address := strings.TrimSuffix(link.Launcher, "/") + "/"
	if link.Ticket != "" {
		fragment := url.Values{"ticket": {link.Ticket}}
		if link.tab {
			fragment.Set("tab", "1")
		}
		address += "#" + fragment.Encode()
	}
	return address, nil
}

func openCommand(args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("open", flag.ContinueOnError)
	flags.SetOutput(stderr)
	data := flags.String("data", "", "workspace data folder")
	ssh := flags.String("ssh", "", "open a workspace over SSH, using a user@host or SSH configuration alias")
	pair := flags.Bool("pair", false, "print a one-time code for this browser or installed app")
	shortcut := flags.Bool("install-shortcut", false, "install Open Skalet for the current OS user")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return errors.New("unexpected argument to skalet open")
	}
	if *shortcut {
		if *ssh != "" || *data != "" || *pair {
			return errors.New("install the shortcut for the default local workspace")
		}
		return installBrowserShortcut(stdout)
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stop()
	if *ssh != "" {
		if *pair {
			return errors.New("run skalet open --pair on the remote workspace over SSH")
		}
		if *data != "" {
			return errors.New("select the remote data folder using SKALET_DATA on the SSH host")
		}
		return sshBrowser(ctx, *ssh, stderr)
	}
	link, err := localBrowser(ctx, *data, false, true)
	if err != nil {
		return err
	}
	if *pair {
		if link.Ticket == "" {
			_, err = fmt.Fprintln(stdout, "This workspace already opens directly as you.")
		} else {
			_, err = fmt.Fprintln(stdout, link.Ticket)
		}
		return err
	}
	return link.open(ctx)
}

// SSH requests the exposed listener ports, then obtains a single-use ticket after it has bound those forwards.
func browserLinkCommand(args []string, stdout io.Writer) error {
	if len(args) != 1 || (args[0] != "ports" && args[0] != "open") {
		return errors.New("browser-link expects ports or open")
	}
	if file, ok := stdout.(*os.File); ok {
		if info, err := file.Stat(); err == nil && info.Mode()&os.ModeCharDevice != 0 {
			return errors.New("browser-link requires a private pipe")
		}
	}
	issue := args[0] == "open"
	link, err := localBrowser(context.Background(), "", true, issue)
	if err != nil {
		return err
	}
	if err := json.NewEncoder(stdout).Encode(link); err != nil {
		return err
	}
	if issue {
		_, err = io.Copy(io.Discard, os.Stdin)
	}
	return err
}

var sshTarget = regexp.MustCompile(`^([A-Za-z0-9_][A-Za-z0-9_.-]*@)?([A-Za-z0-9][A-Za-z0-9_.-]*|\[[0-9a-fA-F:]+\])(:[1-9][0-9]{0,4})?$`)

func sshDestination(raw string) ([]string, string, error) {
	if !sshTarget.MatchString(raw) {
		return nil, "", errors.New("use an SSH hostname, user@host, or user@host:port")
	}
	args := []string{"-T", "-o", "ExitOnForwardFailure=yes"}
	if i := strings.LastIndex(raw, ":"); i > strings.LastIndex(raw, "]") && i >= 0 {
		port, err := strconv.Atoi(raw[i+1:])
		if err != nil || port > 65535 {
			return nil, "", errors.New("invalid SSH port")
		}
		args = append(args, "-p", strconv.Itoa(port))
		raw = raw[:i]
	}
	return args, raw, nil
}

func sshBrowser(ctx context.Context, destination string, stderr io.Writer) (result error) {
	options, target, err := sshDestination(destination)
	if err != nil {
		return err
	}
	args := append(slices.Clone(options), "--", target, "skalet", "browser-link", "ports")
	lookup := exec.CommandContext(ctx, "ssh", args...) // #nosec G204 -- fixed OpenSSH command and validated destination
	lookup.Stderr = stderr
	data, err := lookup.Output()
	if err != nil {
		return fmt.Errorf("discover the remote Skalet: %w", err)
	}
	var link browserLink
	if err := json.Unmarshal(data, &link); err != nil {
		return errors.New("the remote Skalet returned an invalid workspace")
	}
	launcherPort, err := loopbackPort(link.Launcher)
	if err != nil || !slices.Contains(link.Ports, launcherPort) || len(link.Ports) > 1024 {
		return errors.New("invalid remote workspace ports")
	}
	for _, p := range link.Ports {
		if p < 1 || p > 65535 {
			return errors.New("invalid app port")
		}
		addr := "127.0.0.1:" + strconv.Itoa(p)
		options = append(options, "-L", addr+":"+addr)
	}
	args = append(slices.Clone(options), "--", target, "skalet", "browser-link", "open")
	tunnelCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	tunnel := exec.CommandContext(tunnelCtx, "ssh", args...) // #nosec G204 -- fixed OpenSSH commands, loopback forwards only
	tunnel.Stderr = stderr
	in, err := tunnel.StdinPipe()
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	out, err := tunnel.StdoutPipe()
	if err != nil {
		return err
	}
	_, _ = fmt.Fprintln(stderr, "Opening the remote workspace. Keep this SSH connection running while you use it. Press Ctrl+C to close it.")
	if err := tunnel.Start(); err != nil {
		return err
	}
	defer func() {
		if result != nil {
			cancel()
		}
		if waitErr := tunnel.Wait(); result == nil {
			result = waitErr
		}
	}()
	var ready browserLink
	if err := json.NewDecoder(bufio.NewReader(io.LimitReader(out, 65536))).Decode(&ready); err != nil {
		return errors.New("SSH could not open the remote workspace; check the connection and that its loopback ports are available locally")
	}
	if ready.Launcher != web.Loopback(launcherPort) || !slices.Equal(ready.Ports, link.Ports) {
		return errors.New("remote listeners changed while connecting; reopen the workspace")
	}
	ready.tab = true
	if err := ready.open(ctx); err != nil {
		return err
	}
	_, err = io.Copy(io.Discard, out)
	return err
}
