package server

import (
	"context"
	"errors"
	"html"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// leftoverOpening is how long a page OpenBrowser leaves behind is kept: past the minute its one-use ticket lives
// (owner.Browsers), it opens nothing, and the next opening removes it.
const leftoverOpening = 2 * time.Minute

// OpenBrowser opens Skalet's own loopback address with the system's opener. The address may carry a one-use ticket in
// its fragment, and no command line holds it, as another user of the computer could read one: macOS's opener takes the
// address on its standard input, and elsewhere the opener gets a page private to the person, which sends the browser
// on.
func OpenBrowser(ctx context.Context, target string) error {
	program, args, stdin, err := opener(runtime.GOOS, target)
	if err != nil {
		return err
	}
	// The program is one of the fixed openers; its arguments hold no part of target but a private file's name.
	// nosemgrep: go.lang.security.audit.dangerous-exec-command.dangerous-exec-command -- fixed openers, Skalet's own address
	cmd := exec.CommandContext(context.WithoutCancel(ctx), program, args...) // #nosec G204 -- fixed programs, no part of the address
	cmd.Stdin = strings.NewReader(stdin)
	if runtime.GOOS == "darwin" {
		// Finder launches have no terminal. Let the shortcut report a failed browser handoff.
		return cmd.Run()
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}

// opener is how the system on goos opens target: the program, its arguments and what it reads.
func opener(goos, target string) (program string, args []string, stdin string, err error) {
	if strings.ContainsAny(target, "\"\\\n<>") {
		return "", nil, "", errors.New("not an address Skalet opens")
	}
	if goos == "darwin" {
		return "osascript", []string{"-"}, `open location "` + target + `"`, nil
	}
	page, err := openingPage(target)
	if err != nil {
		return "", nil, "", err
	}
	if goos == "windows" {
		return "rundll32.exe", []string{"url.dll,FileProtocolHandler", page}, "", nil
	}
	return "xdg-open", []string{page}, "", nil
}

// openingPage writes a page that sends the browser on to target, in a folder of the person's own that only they may
// read, and gives its name; it removes the pages earlier openings left.
func openingPage(target string) (string, error) {
	cache, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(cache, "Skalet", "open")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	if err := os.Chmod(dir, 0o700); err != nil { // #nosec G302 -- a folder, private to the person
		return "", err
	}
	if entries, err := os.ReadDir(dir); err == nil {
		for _, entry := range entries {
			if info, err := entry.Info(); err == nil && time.Since(info.ModTime()) > leftoverOpening {
				_ = os.Remove(filepath.Join(dir, entry.Name()))
			}
		}
	}
	f, err := os.CreateTemp(dir, "open-*.html") // created 0600
	if err != nil {
		return "", err
	}
	address := html.EscapeString(target)
	_, err = f.WriteString(`<!doctype html><meta charset="utf-8"><meta http-equiv="refresh" content="0;url=` + address +
		`"><title>Skalet</title><a href="` + address + `">Open Skalet</a>`)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		_ = os.Remove(f.Name())
		return "", err
	}
	return f.Name(), nil
}
