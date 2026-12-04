package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"skalet.app/skalet/internal/system"
)

// onSystem makes this computer, for one test, one whose Skalet is laid out as l, with the paths there says are there,
// and journalctl a stand-in that prints what it was asked; ran is each command it was given.
func onSystem(t *testing.T, l system.Layout, there ...string) (ran *[][]string) {
	t.Helper()
	layout, exists, runs := systemLayout, logExists, logRun
	t.Cleanup(func() { systemLayout, logExists, logRun = layout, exists, runs })
	systemLayout = func() system.Layout { return l }
	logExists = func(path string) bool { return slices.Contains(there, path) }
	ran = &[][]string{}
	logRun = func(_ context.Context, command []string, stdout, _ io.Writer) error {
		*ran = append(*ran, command)
		_, _ = fmt.Fprintln(stdout, "the journal's lines")
		return nil
	}
	return ran
}

// writeLog writes a log of lines numbered from 1 to n at file, with or without the last line's newline.
func writeLog(t *testing.T, file string, n int, last string) {
	t.Helper()
	var text strings.Builder
	for i := 1; i <= n; i++ {
		_, _ = fmt.Fprintf(&text, "line %d\n", i)
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(text.String()+last), 0o600); err != nil {
		t.Fatal(err)
	}
}

// With a data folder named, skalet logs shows the last lines of the log Skalet keeps there, 100 unless -n says, and
// says when there is none.
func TestLogsShowsTheLastLinesOfSkaletsOwnLog(t *testing.T) {
	onSystem(t, system.LayoutFor("linux", os.Getenv), "/etc/systemd/system/skalet.service", "/usr/bin/journalctl")
	data := t.TempDir()
	writeLog(t, filepath.Join(data, "logs", skaletLog), 150, "")
	var out, errs bytes.Buffer
	if code := run([]string{"logs", "--data", data}, &out, &errs); code != 0 ||
		!strings.HasPrefix(out.String(), "line 51\n") || !strings.HasSuffix(out.String(), "line 150\n") ||
		strings.Count(out.String(), "\n") != 100 {
		t.Fatalf("exit %d: %q %q", code, out.String(), errs.String())
	}
	out.Reset()
	if code := run([]string{"logs", "--data", data, "-n", "3"}, &out, &errs); code != 0 ||
		out.String() != "line 148\nline 149\nline 150\n" {
		t.Fatalf("-n 3: exit %d: %q", code, out.String())
	}
	writeLog(t, filepath.Join(data, "logs", skaletLog), 2, "half a line")
	out.Reset()
	if code := run([]string{"logs", "--data", data, "-n", "2"}, &out, &errs); code != 0 ||
		out.String() != "line 2\nhalf a line" {
		t.Fatalf("a last line with no newline: %q", out.String())
	}
	out.Reset()
	if code := run([]string{"logs", "--data", data, "-n", "10"}, &out, &errs); code != 0 ||
		out.String() != "line 1\nline 2\nhalf a line" {
		t.Fatalf("fewer lines than asked: %q", out.String())
	}
	for _, args := range [][]string{{"logs", "--data", t.TempDir()}, {"logs", "-n", "0"}, {"logs", "extra"}} {
		errs.Reset()
		if code := run(args, &out, &errs); code != 1 {
			t.Fatalf("%v: exit %d", args, code)
		}
	}
	errs.Reset()
	run([]string{"logs", "--data", t.TempDir()}, &out, &errs)
	if !strings.Contains(errs.String(), "no log at ") || !strings.Contains(errs.String(), "skalet serve --as-me") {
		t.Fatalf("no log: %q", errs.String())
	}
}

// A log far longer than logTail shows its last lines all the same, from the first whole line it reads.
func TestLogsReadsOnlyTheEndOfALongLog(t *testing.T) {
	file := filepath.Join(t.TempDir(), "long.log")
	line := strings.Repeat("x", 1000) + "\n"
	if err := os.WriteFile(file, []byte(strings.Repeat(line, 2*logTail/len(line))+"the end\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := showLog(t.Context(), logPlace{file: file}, logTail, false, time.Millisecond, &out); err != nil {
		t.Fatal(err)
	}
	if out.Len() > logTail || !strings.HasPrefix(out.String(), line) || !strings.HasSuffix(out.String(), line+"the end\n") {
		t.Fatalf("read %d bytes, from %q", out.Len(), out.String()[:min(out.Len(), 20)])
	}
}

// -f follows the log as Skalet writes it, from the new start of a log started anew or cut short, until it is stopped.
func TestLogsFollowsTheLogAsItGrowsAndStartsAnew(t *testing.T) {
	file := filepath.Join(t.TempDir(), "serve.log")
	writeLog(t, file, 3, "")
	ctx, cancel := context.WithCancel(context.Background())
	out := &syncBuffer{}
	done := make(chan error, 1)
	go func() { done <- showLog(ctx, logPlace{file: file}, 1, true, 5*time.Millisecond, out) }()
	said := func(want string) {
		t.Helper()
		for end := time.Now().Add(10 * time.Second); out.String() != want; {
			if time.Now().After(end) {
				t.Fatalf("followed %q, not %q", out.String(), want)
			}
			time.Sleep(5 * time.Millisecond)
		}
	}
	said("line 3\n")
	appended, err := os.OpenFile(file, os.O_WRONLY|os.O_APPEND, 0) // #nosec G304 -- the test's own log
	if err != nil {
		t.Fatal(err)
	}
	_, _ = appended.WriteString("line 4\n")
	_ = appended.Close()
	said("line 3\nline 4\n")
	before := out.String()
	// A new file in its place, as macOS's install makes it (Windows renames nothing over a file open to read).
	if runtime.GOOS != "windows" {
		anew := file + ".new"
		if err := os.WriteFile(anew, []byte("a new install's first line\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(anew, file); err != nil {
			t.Fatal(err)
		}
		before += "a new install's first line\n"
		said(before)
	}
	if err := os.WriteFile(file, []byte("cut\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	said(before + "cut\n")
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Without a data folder named, skalet logs shows Skalet's service's log, where its system keeps it: journalctl's on
// Linux, launchd's file on macOS, which says how to have it and whose it is; none on Windows, which says so.
func TestLogsOfSkaletsServiceAreWhereItsSystemKeepsThem(t *testing.T) {
	t.Setenv("SKALET_DATA", "")
	linux := system.LayoutFor("linux", os.Getenv)
	ran := onSystem(t, linux, linux.Service, "/usr/bin/journalctl")
	var out, errs bytes.Buffer
	if code := run([]string{"logs", "-f", "-n", "5"}, &out, &errs); code != 0 || out.String() != "the journal's lines\n" {
		t.Fatalf("exit %d: %q %q", code, out.String(), errs.String())
	}
	want := [][]string{{"/usr/bin/journalctl", "--unit", "skalet.service", "--no-pager", "--lines", "5", "--follow"}}
	if !reflect.DeepEqual(*ran, want) {
		t.Fatalf("ran %q", *ran)
	}
	data := t.TempDir()
	writeLog(t, filepath.Join(data, "logs", skaletLog), 1, "")
	out.Reset()
	if code := run([]string{"logs", "--data", data}, &out, &errs); code != 0 || out.String() != "line 1\n" || len(*ran) != 1 {
		t.Fatalf("a data folder named: %q, ran %q", out.String(), *ran)
	}
	t.Setenv("SKALET_DATA", data)
	out.Reset()
	if code := run([]string{"logs"}, &out, &errs); code != 0 || out.String() != "line 1\n" || len(*ran) != 1 {
		t.Fatalf("SKALET_DATA: %q, ran %q", out.String(), *ran)
	}
	t.Setenv("SKALET_DATA", "")
	logRun = func(context.Context, []string, io.Writer, io.Writer) error { return errors.New("exit status 1") }
	if code := run([]string{"logs"}, &out, &errs); code != 1 {
		t.Fatal("journalctl failed, and skalet logs didn't")
	}

	mac := system.LayoutFor("darwin", os.Getenv)
	mac.Log = filepath.Join(t.TempDir(), "serve.log")
	onSystem(t, mac, mac.Service)
	errs.Reset()
	if code := run([]string{"logs"}, &out, &errs); code != 1 ||
		!strings.Contains(errs.String(), "no log at "+mac.Log+": Skalet's service writes it there once skalet system install") {
		t.Fatalf("no log yet: %q", errs.String())
	}
	writeLog(t, mac.Log, 2, "")
	out.Reset()
	if code := run([]string{"logs", "-n", "1"}, &out, &errs); code != 0 || out.String() != "line 2\n" {
		t.Fatalf("macOS: %q %q", out.String(), errs.String())
	}
	// Another person than the owner, here a log no one may read, is told whose it is (root reads any file).
	if runtime.GOOS != "windows" && os.Geteuid() != 0 {
		if err := os.Chmod(mac.Log, 0); err != nil {
			t.Fatal(err)
		}
		errs.Reset()
		if code := run([]string{"logs"}, &out, &errs); code != 1 ||
			!strings.Contains(errs.String(), "it is the owner's alone to read: run this as the person who ran skalet system install") {
			t.Fatalf("not the owner: %q", errs.String())
		}
	}

	windows := system.LayoutFor("windows", func(string) string { return "" })
	onSystem(t, windows, windows.Launcher)
	errs.Reset()
	if code := run([]string{"logs"}, &out, &errs); code != 1 || !strings.Contains(errs.String(), "on Windows, Skalet's service keeps no log") {
		t.Fatalf("Windows: %q", errs.String())
	}
}
