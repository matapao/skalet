package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	"skalet.app/skalet/internal/manifest"
	"skalet.app/skalet/internal/standalone"
)

// urls are --url listener=http://host:port flags, as many as given.
type urls map[string]string

func (u urls) String() string { return fmt.Sprint(map[string]string(u)) }

func (u urls) Set(value string) error {
	name, address, ok := strings.Cut(value, "=")
	if !ok || name == "" || (!strings.HasPrefix(address, "http://") && !strings.HasPrefix(address, "https://")) {
		return errors.New("a --url is listener=http://host:port")
	}
	u[name] = address
	return nil
}

// spacesCommand runs Spaces for an app that hosts itself (internal/standalone).
func spacesCommand(args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("spaces", flag.ContinueOnError)
	flags.SetOutput(stderr)
	path := flags.String("manifest", "", "the app's skalet.json, whose spaces block and listeners Spaces serves")
	addresses := urls{}
	flags.Var(addresses, "url", "a listener's public address, listener=http://host:port, for links before a request came by it")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *path == "" || flags.NArg() > 0 {
		return errors.New("skalet spaces --manifest <skalet.json> [--url listener=http://host:port]")
	}
	if err := refusePrivileged(); err != nil {
		return err
	}
	data, err := os.ReadFile(*path)
	if err != nil {
		return err
	}
	m, err := manifest.Parse(data)
	if err != nil {
		return err
	}
	for name := range addresses {
		if _, ok := m.Listeners[name]; !ok {
			return fmt.Errorf("--url names %s, which isn't one of the app's listeners", name)
		}
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	if os.Getenv("SKALET_EXIT_WITH_STDIN") == "1" {
		// The app that started it ends it by closing its stdin, even when the app was killed and could say nothing.
		go func() {
			_, _ = io.Copy(io.Discard, os.Stdin)
			stop()
		}()
	}
	return standalone.Run(ctx, standalone.Options{Manifest: m, URLs: addresses, Out: stdout,
		Root: os.DirFS(filepath.Dir(*path))})
}
