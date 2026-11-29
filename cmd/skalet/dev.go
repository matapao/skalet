package main

// skalet dev <folder>: an app while it is made, in the Skalet that runs on this data folder. Apps run only inside a
// Skalet, so this is how one runs during its development: the folder is installed over the version there (its data
// kept, as an update keeps it), the app started, and installed again whenever a file in the folder changes, until the
// command is stopped. A change that doesn't install (a manifest that doesn't parse) says why and is waited past.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"skalet.app/skalet/internal/apps"
	"skalet.app/skalet/internal/paths"
)

const (
	// devPoll is how often the folder is looked at: soon after a save, and light on the disk.
	devPoll = 500 * time.Millisecond
	// devQuiet is how long the folder stays as it is before it is installed again: one save, one install, even when an
	// editor or a build writes several files.
	devQuiet = 300 * time.Millisecond
)

// devSkipped are folders whose changes don't install the app again: what a package manager or git keeps beside it.
var devSkipped = map[string]bool{"node_modules": true, ".git": true}

func devCommand(args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("dev", flag.ContinueOnError)
	flags.SetOutput(stderr)
	data := flags.String("data", "", "the data folder (default SKALET_DATA or ~/.skalet)")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 1 {
		return errors.New("skalet dev takes the app's folder; see skalet help")
	}
	dir, err := paths.DataDir(*data)
	if err != nil {
		return err
	}
	source, err := filepath.Abs(flags.Arg(0))
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	address, ok := running(ctx, paths.Data(dir))
	if !ok {
		return errors.New("no Skalet runs on this data folder: open Skalet's desktop app, or run skalet serve")
	}
	return develop(ctx, address, source, devPoll, devQuiet, stdout)
}

// develop installs the app from source through the launcher at address, starts it, and installs it again after each
// change, until ctx ends.
func develop(ctx context.Context, address, source string, poll, quiet time.Duration, stdout io.Writer) error {
	install := func() (apps.View, error) {
		body, _ := json.Marshal(map[string]any{"source": source, "force": true})
		var view apps.View
		err := call(ctx, http.MethodPost, address+"/api/apps", body, "application/json", &view)
		return view, err
	}
	// The folder as it was before the install: a change made while it installs is a change, and installs it again.
	last := fingerprint(source)
	view, err := install()
	if err != nil {
		return err
	}
	if !view.Static {
		if err := call(ctx, http.MethodPost, address+"/api/apps/"+view.ID+"/start", nil, "", nil); err != nil {
			return err
		}
	}
	_, _ = fmt.Fprintf(stdout, "%s %s runs from %s: open it in Skalet. A change installs it again; Ctrl-C ends this.\n",
		view.Name, view.Version, source)
	for {
		if !wait(ctx, poll) {
			return nil
		}
		now := fingerprint(source)
		if now == last {
			continue
		}
		for {
			if !wait(ctx, quiet) {
				return nil
			}
			again := fingerprint(source)
			if again == now {
				break
			}
			now = again
		}
		last = now
		view, err := install()
		select {
		case <-ctx.Done():
			return nil // stopped while it installed
		default:
		}
		if err != nil {
			_, _ = fmt.Fprintf(stdout, "Not installed again: %v\n", err)
		} else {
			_, _ = fmt.Fprintf(stdout, "Installed %s %s again.\n", view.Name, view.Version)
		}
	}
}

// wait waits for d, or until ctx ends: whether it waited all of it.
func wait(ctx context.Context, d time.Duration) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

// fingerprint is the folder as it is now: each file's path, size and time, but in the folders devSkipped names. A
// folder that can't be read (gone, or a file gone while it was read) says so, and a later look sees it as it is then.
func fingerprint(root string) string {
	sum := sha256.New()
	err := filepath.WalkDir(root, func(file string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() && file != root && devSkipped[entry.Name()] {
			return filepath.SkipDir
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, file)
		_, _ = fmt.Fprintf(sum, "%s\x00%d\x00%d\n", rel, info.Size(), info.ModTime().UnixNano())
		return nil
	})
	if err != nil {
		return "unreadable: " + err.Error()
	}
	return hex.EncodeToString(sum.Sum(nil))
}

// addressCommand prints the launcher's address of the Skalet that runs on the data folder: what Skalet's desktop app
// asks a Skalet on another computer, over SSH, before it reaches that launcher through the same connection.
func addressCommand(args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("address", flag.ContinueOnError)
	flags.SetOutput(stderr)
	data := flags.String("data", "", "the data folder (default SKALET_DATA or ~/.skalet)")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return errors.New("skalet address takes no argument; see skalet help")
	}
	dir, err := paths.DataDir(*data)
	if err != nil {
		return err
	}
	address, ok := running(context.Background(), paths.Data(dir))
	if !ok {
		return errors.New("no Skalet runs on this data folder: start one with skalet serve")
	}
	_, _ = fmt.Fprintln(stdout, address)
	return nil
}
