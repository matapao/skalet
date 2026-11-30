package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"text/tabwriter"
	"time"

	"skalet.app/skalet/internal/apps"
	"skalet.app/skalet/internal/launcher"
	"skalet.app/skalet/internal/lock"
	"skalet.app/skalet/internal/owner"
	"skalet.app/skalet/internal/paths"
	"skalet.app/skalet/internal/server"
	"skalet.app/skalet/internal/version"
	"skalet.app/skalet/internal/web"
)

// appID is an app id, as manifests write it.
var appID = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)

// appCommand runs one of the commands that manage apps: through the owner API of the Skalet that owns the data
// folder, or, when none runs, on the folder itself, claimed for the change.
func appCommand(command string, args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet(command, flag.ContinueOnError)
	flags.SetOutput(stderr)
	data := flags.String("data", "", "the data folder (default SKALET_DATA or ~/.skalet)")
	force := flags.Bool("force", false, "install even when the version is not newer (install, update)")
	purge := flags.Bool("purge", false, "remove the app's data too (remove)")
	if err := flags.Parse(args); err != nil {
		return err
	}
	want := map[string]int{"list": 0, "install": 1, "update": 1, "remove": 1, "start": 1, "stop": 1, "restart": 1, "logs": 1}
	if flags.NArg() != want[command] {
		return fmt.Errorf("skalet %s takes %d argument(s); see skalet help", command, want[command])
	}
	dir, err := paths.DataDir(*data)
	if err != nil {
		return err
	}
	ctx := context.Background()
	if address, ok := running(ctx, paths.Data(dir)); ok {
		return remote(ctx, address, command, flags.Arg(0), *force, *purge, stdout)
	}
	return offline(ctx, paths.Data(dir), command, flags.Arg(0), *force, *purge, stdout)
}

// running finds the Skalet that owns the folder and answers as its owner: its launcher's address. Where none runs on
// the person's default data folder, Skalet's service may: the one skalet system install set up, whose data folder is
// its own user's, found by the launcher's address it announces for anyone here to read.
func running(ctx context.Context, data paths.Data) (string, bool) {
	claimed, err := lock.Read(data.Claim())
	if err != nil || claimed.Port == 0 {
		return announced(ctx, data)
	}
	address := web.Loopback(claimed.Port)
	if answer, err := health(ctx, address); err != nil || answer.Boot != claimed.Boot {
		return "", false
	}
	return address, true
}

// announced is the launcher of Skalet's service, when data is the person's default folder (no --data, no SKALET_DATA:
// a folder named means that folder) and the service answers there.
func announced(ctx context.Context, data paths.Data) (string, bool) {
	if os.Getenv("SKALET_DATA") != "" {
		return "", false
	}
	if usual, err := paths.DataDir(""); err != nil || usual != string(data) {
		return "", false
	}
	line, err := systemRead(systemLayout().Launcher)
	if err != nil {
		return "", false
	}
	var record server.Existing
	if json.Unmarshal(line, &record) != nil || !record.Existing || !strings.HasPrefix(record.Launcher, "http://127.0.0.1:") {
		return "", false
	}
	if _, err := health(ctx, record.Launcher); err != nil {
		return "", false
	}
	return record.Launcher, true
}

// health is a launcher's health, asked as anyone may: with no owner's token, which a Skalet not yet proven never gets.
func health(ctx context.Context, address string) (launcher.Health, error) {
	var answer launcher.Health
	err := send(ctx, http.MethodGet, address+"/api/health", nil, "", &answer, false)
	return answer, err
}

// call is a request to an owner surface of the launcher: the owner's token goes with it once the Skalet there proves
// it holds the token's hash (owner.Client); Skalet's service asks for it, and one run as the person doesn't.
func call(ctx context.Context, method, url string, body []byte, kind string, out any) error {
	return send(ctx, method, url, body, kind, out, true)
}

func send(ctx context.Context, method, url string, body []byte, kind string, out any, credential bool) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	// url is the launcher of this user's own Skalet on loopback, from the data folder's claim.
	request, err := http.NewRequestWithContext(ctx, method, url, bytes.NewReader(body)) // #nosec G704 -- loopback only
	if err != nil {
		return err
	}
	if kind != "" {
		request.Header.Set("content-type", kind)
	}
	token := ownerToken()
	response, err := owner.NewClient(token).Do(request, credential)
	if err != nil {
		return err
	}
	defer func() { _ = response.Body.Close() }()
	data, _ := io.ReadAll(io.LimitReader(response.Body, 8<<20))
	if response.StatusCode == http.StatusUnauthorized {
		return unauthorized(token)
	}
	if response.StatusCode >= 300 {
		var failure struct{ Error string }
		if json.Unmarshal(data, &failure) == nil && failure.Error != "" {
			return errors.New(failure.Error)
		}
		return fmt.Errorf("the Skalet here answered %d", response.StatusCode)
	}
	if text, ok := out.(*string); ok {
		*text = string(data)
		return nil
	}
	if out != nil {
		return json.Unmarshal(data, out)
	}
	return nil
}

// unauthorized is what a Skalet's refusal of the owner's request means: it asks for its owner's token, and this account
// holds none, or holds one whose hash that Skalet couldn't prove it holds, so it wasn't sent.
func unauthorized(token string) error {
	if token == "" {
		return errors.New("the Skalet here asks for its owner's token, and this account holds none: run this as " +
			"the person who ran skalet system install")
	}
	return errors.New("the Skalet here couldn't prove it holds this account's owner's token, so the token wasn't " +
		"sent: it isn't the Skalet skalet system install set up from this account")
}

func remote(ctx context.Context, address, command, arg string, force, purge bool, stdout io.Writer) error {
	switch command {
	case "list":
		var listed struct{ Apps []apps.View }
		if err := call(ctx, http.MethodGet, address+"/api/apps", nil, "", &listed); err != nil {
			return err
		}
		return printApps(stdout, listed.Apps)
	case "install", "update":
		source, err := filepath.Abs(arg)
		if err != nil {
			return err
		}
		body, _ := json.Marshal(map[string]any{"source": source, "force": force})
		var view apps.View
		if err := call(ctx, http.MethodPost, address+"/api/apps", body, "application/json", &view); err != nil {
			return err
		}
		_, _ = fmt.Fprintf(stdout, "Installed %s %s.\n", view.Name, view.Version)
	case "remove":
		url := address + "/api/apps/" + arg
		if purge {
			url += "?purge=true"
		}
		if err := call(ctx, http.MethodDelete, url, nil, "", nil); err != nil {
			return err
		}
		_, _ = fmt.Fprintf(stdout, "Removed %s.\n", arg)
	case "start", "stop", "restart":
		var view apps.View
		if err := call(ctx, http.MethodPost, address+"/api/apps/"+arg+"/"+command, nil, "", &view); err != nil {
			return err
		}
		_, _ = fmt.Fprintf(stdout, "%s is %s.\n", view.Name, view.State)
	case "logs":
		var text string
		if err := call(ctx, http.MethodGet, address+"/api/apps/"+arg+"/log", nil, "", &text); err != nil {
			return err
		}
		_, _ = fmt.Fprint(stdout, text)
	}
	return nil
}

func offline(ctx context.Context, data paths.Data, command, arg string, force, purge bool, stdout io.Writer) error {
	if command == "logs" {
		if !appID.MatchString(arg) {
			return fmt.Errorf("%q is not an app id", arg)
		}
		text, err := os.ReadFile(filepath.Join(data.Logs(), arg+".log")) // #nosec G304 G703 -- logs/<app id>.log, the id checked
		if err != nil {
			return fmt.Errorf("no log for %s", arg)
		}
		_, _ = stdout.Write(text)
		return nil
	}
	if command == "start" || command == "stop" || command == "restart" {
		return errors.New("no Skalet runs on this data folder: start one with skalet serve")
	}
	account, err := paths.AccountDir()
	if err != nil {
		return err
	}
	if err := paths.Private(account); err != nil {
		return err
	}
	claim, err := lock.Take(data.Claim(), lock.Owner{PID: os.Getpid(), Boot: lock.NewBoot(), Skalet: version.Version})
	if err != nil {
		return err
	}
	if !claim.Owned {
		return fmt.Errorf("this data folder is owned by process %d", claim.Current.PID)
	}
	defer claim.Release()
	m, err := apps.Open(ctx, apps.Options{Data: data, Account: paths.Account(account), Version: version.Version,
		Name: func() string { return "" }, Hosts: func() []string { return nil }, Offline: true})
	if err != nil {
		return err
	}
	switch command {
	case "list":
		views := []apps.View{}
		for _, a := range m.List() {
			views = append(views, a.View())
		}
		return printApps(stdout, views)
	case "install", "update":
		source, err := filepath.Abs(arg)
		if err != nil {
			return err
		}
		a, err := m.Install(ctx, source, force)
		if err != nil {
			return err
		}
		_, _ = fmt.Fprintf(stdout, "Installed %s %s.\n", a.Manifest.Name, a.Manifest.Version)
	case "remove":
		if err := m.Remove(ctx, arg, purge); err != nil {
			return err
		}
		_, _ = fmt.Fprintf(stdout, "Removed %s.\n", arg)
	}
	return nil
}

func printApps(stdout io.Writer, views []apps.View) error {
	if len(views) == 0 {
		_, _ = fmt.Fprintln(stdout, "No apps are installed.")
		return nil
	}
	table := tabwriter.NewWriter(stdout, 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(table, "ID\tVERSION\tSTATE\tOPEN")
	for _, view := range views {
		open := ""
		if view.Open != nil {
			open = *view.Open
		}
		_, _ = fmt.Fprintf(table, "%s\t%s\t%s\t%s\n", view.ID, view.Version, view.State, strings.TrimSpace(open))
	}
	return table.Flush()
}
