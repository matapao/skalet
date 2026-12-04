package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// browserTests bundles the test cases as a browser page. Only the browser executes them, on a page that reaches the Go
// Spaces kernel as an app's page reaches Skalet (browserSpaces).
func browserTests(manual bool) error {
	bundler, err := browserCompiler()
	if err != nil {
		return err
	}
	tmp, err := os.MkdirTemp("", "skalet-browser-test-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(tmp) }()
	var entry strings.Builder
	err = filepath.WalkDir("web", func(path string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.HasSuffix(path, ".test.ts") {
			fmt.Fprintf(&entry, "import %q;\n", "./"+filepath.ToSlash(path))
		}
		return err
	})
	if err != nil {
		return err
	}
	entry.WriteString(`import {run} from "./web/testing/runner.ts";
const report = fetch.bind(globalThis), endpoint = location.href;
const result = JSON.stringify(await run()); document.body.textContent = result;
await report(endpoint,{method:"POST",body:result});`)
	cmd := exec.CommandContext(context.Background(), bundler, "--bundle", "--format=esm", "--target=es2022", "--platform=browser", "--log-level=warning", "--outfile="+filepath.Join(tmp, "suite.js")) // #nosec G204 G702 -- developer-selected native build or browser test tool, invoked without a shell.
	cmd.Stdin = strings.NewReader(entry.String())
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		return err
	}
	script, err := os.ReadFile(filepath.Join(tmp, "suite.js")) // #nosec G304 -- repository build input or privately staged output.
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	ln, err := (&net.ListenConfig{}).Listen(ctx, "tcp4", "127.0.0.1:0")
	if err != nil {
		return err
	}
	addr := "http://" + ln.Addr().String()
	page := "/" + rand.Text() + "/"
	results := make(chan []byte, 1)
	tcp, _ := ln.Addr().(*net.TCPAddr)
	kernel, err := newBrowserSpaces(tcp, filepath.Join("test", "scenarios"))
	if err != nil {
		_ = ln.Close()
		return err
	}
	defer kernel.close()
	mux := http.NewServeMux()
	kernel.routes(mux, page)
	mux.HandleFunc("GET "+page+"{$}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = io.WriteString(w, `<!doctype html><title>Skalet browser tests</title><body>Running browser tests<script type="module" src="suite.js"></script></body>`)
	})
	mux.HandleFunc("GET "+page+"suite.js", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/javascript")
		_, _ = w.Write(script)
	})
	mux.HandleFunc("POST "+page+"{$}", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Origin") != addr {
			http.Error(w, "Invalid origin", http.StatusForbidden)
			return
		}
		data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
		if err != nil {
			http.Error(w, "Invalid result", http.StatusBadRequest)
			return
		}
		select {
		case results <- data:
		default:
		}
		w.WriteHeader(http.StatusNoContent)
	})
	server := http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	defer func() { _ = server.Close(); _ = ln.Close() }()
	go func() { _ = server.Serve(ln) }()
	fmt.Println(addr + page)
	if !manual {
		chrome := os.Getenv("CHROME")
		if chrome == "" {
			chrome = "chromium"
		}
		browser := exec.CommandContext(ctx, chrome, "--headless", "--disable-gpu", "--user-data-dir="+filepath.Join(tmp, "profile"), addr+page) // #nosec G204 G702 -- developer-selected native build or browser test tool, invoked without a shell.
		browser.Stderr = os.Stderr
		if err := browser.Start(); err != nil {
			return err
		}
		exited := make(chan error, 1)
		go func() { exited <- browser.Wait() }()
		defer cancel()
		select {
		case raw := <-results:
			cancel()
			if err := <-exited; err != nil && !errors.Is(ctx.Err(), context.Canceled) {
				return err
			}
			return testResult(raw)
		case err := <-exited:
			return errors.Join(errors.New("browser exited before reporting results"), err)
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	select {
	case raw := <-results:
		return testResult(raw)
	case <-ctx.Done():
		return ctx.Err()
	}
}
func testResult(raw []byte) error {
	var r struct {
		Tests    int
		Failures []string
	}
	if json.NewDecoder(bytes.NewReader(raw)).Decode(&r) != nil || r.Tests < 1 || r.Failures == nil {
		return errors.New("invalid browser test report")
	}
	fmt.Printf("%d browser tests, %d failed\n", r.Tests, len(r.Failures))
	if len(r.Failures) > 0 {
		return errors.New(strings.Join(r.Failures, "\n"))
	}
	return nil
}
