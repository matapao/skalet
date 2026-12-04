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
	"os/signal"
	"regexp"
	"syscall"
	"time"

	"skalet.app/skalet/internal/owner"
	"skalet.app/skalet/internal/paths"
	"skalet.app/skalet/internal/resource"
)

func resourceCommand(command string, args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet(command, flag.ContinueOnError)
	flags.SetOutput(stderr)
	dir := flags.String("data", "", "Skalet data directory")
	var write bool
	if command == "share-folder" {
		flags.BoolVar(&write, "write", false, "allow writing files and creating directories")
	}
	if err := flags.Parse(args); err != nil {
		return err
	}
	count := map[string]int{"grant-https": 4, "share-folder": 3, "revoke-resource": 2}[command]
	if flags.NArg() != count || !appID.MatchString(flags.Arg(0)) || !regexp.MustCompile(`^[a-z][a-z0-9-]{0,62}$`).MatchString(flags.Arg(1)) {
		return errors.New("invalid arguments; see skalet help")
	}
	data, err := paths.DataDir(*dir)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	address, ok := running(ctx, paths.Data(data))
	if !ok {
		return errors.New("start the dedicated Skalet service first")
	}
	target := address + "/api/resource-grants/" + flags.Arg(0) + "/" + flags.Arg(1)
	client := owner.NewClient(ownerToken())
	if command == "revoke-resource" {
		_, err := resourceChange(ctx, client, target, nil, "")
		return err
	}
	var spec any
	if command == "grant-https" {
		if !resource.HTTPS(flags.Arg(2), flags.Arg(3)) {
			return errors.New("choose GET or POST and an exact https URL")
		}
		spec = map[string]string{"method": flags.Arg(2), "url": flags.Arg(3)}
	} else {
		b, closeBroker, err := resource.ListenFolder(ctx, flags.Arg(2), write)
		if err != nil {
			return err
		}
		defer closeBroker()
		spec = map[string]any{"folder": b}
	}
	body, err := json.Marshal(spec)
	if err != nil {
		return err
	}
	revision, err := resourceChange(ctx, client, target, body, "")
	if err != nil {
		return err
	}
	_, _ = fmt.Fprintf(stdout, "Granted %s to %s.\n", flags.Arg(1), flags.Arg(0))
	if command == "share-folder" {
		_, _ = fmt.Fprintln(stdout, "Press Ctrl-C to close the folder share.")
		<-ctx.Done()
		// Conditional removal protects a replacement grant that reused the same name.
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
		defer cancel()
		_, _ = resourceChange(cleanup, client, target, nil, revision)
	}
	return nil
}

func resourceChange(ctx context.Context, client *owner.Client, target string, body []byte, revision string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	method := "PUT"
	if body == nil {
		method = "DELETE"
	}
	req, err := http.NewRequestWithContext(ctx, method, target, bytes.NewReader(body)) // #nosec G704 -- DoVerified requires literal loopback and authenticates the launcher first.
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	if revision != "" {
		req.Header.Set("If-Match", revision)
	}
	res, err := client.DoVerified(req)
	if err != nil {
		return "", err
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return "", fmt.Errorf("resource grant refused (HTTP %d)", res.StatusCode)
	}
	if method == "DELETE" {
		return "", nil
	}
	var reply struct{ Revision string }
	if json.NewDecoder(io.LimitReader(res.Body, 2048)).Decode(&reply) != nil || reply.Revision == "" {
		return "", errors.New("missing resource grant receipt")
	}
	return reply.Revision, nil
}
