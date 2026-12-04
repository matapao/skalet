package main

// skalet logs: Skalet's log, where it is kept. Skalet's service's, when skalet system install set one up here and no
// data folder is named: on macOS the file launchd writes, which only the owner reads, and on Linux systemd's journal,
// through journalctl; Windows' Task Scheduler keeps none. Otherwise the log Skalet keeps in the data folder as it runs
// as the person. -f follows it until Ctrl-C. It reads and sends no credential, and a log holds none: Skalet logs none.

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"skalet.app/skalet/internal/paths"
	"skalet.app/skalet/internal/system"
)

const (
	// logLines is how much of the log shows unless -n says: its recent lines, a screen or two.
	logLines = 100
	// logTail is how far back from its end a log file is read for its last lines: far more than logLines take as
	// Skalet writes them, and never the whole of a log that has grown for months.
	logTail = 1 << 20
	// logPoll is how often a followed log file is looked at: soon after Skalet writes, and light on the disk.
	logPoll = 500 * time.Millisecond
)

// What skalet logs reads: whether a path is there, and the system's program that shows a log, its output this
// command's; this computer's, or a test's stand-ins.
var (
	logExists = func(path string) bool {
		_, err := os.Stat(path)
		return err == nil
	}
	logRun = func(ctx context.Context, command []string, stdout, stderr io.Writer) error {
		program := exec.CommandContext(ctx, command[0], command[1:]...) // #nosec G204 -- journalctl by absolute path, its arguments fixed
		program.Stdout, program.Stderr = stdout, stderr
		return program.Run()
	}
)

// logPlace is where a log is: a file, or the system's program that shows it; and what to say when the file isn't
// there, or isn't this person's to read.
type logPlace struct {
	file             string
	command          []string
	missing, refused string
}

func logsCommand(args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("logs", flag.ContinueOnError)
	flags.SetOutput(stderr)
	data := flags.String("data", "", "the data folder (default SKALET_DATA or ~/.skalet): Skalet's log there")
	follow := flags.Bool("f", false, "follow the log: what Skalet says next, until Ctrl-C")
	lines := flags.Int("n", logLines, "how many of its last lines to show")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return errors.New("skalet logs takes no argument; see skalet help")
	}
	if *lines < 1 {
		return errors.New("-n takes how many lines to show: 1 or more")
	}
	where, err := logOf(*data, *lines, *follow)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	if where.command != nil {
		err := logRun(ctx, where.command, stdout, stderr)
		if ctx.Err() != nil {
			return nil // Ctrl-C ended it
		}
		return err
	}
	return showLog(ctx, where, *lines, *follow, logPoll, stdout)
}

// logOf is where the log to show is: Skalet's service's, when one is set up here and no data folder is named (a
// folder named means that folder), as running finds the service; else Skalet's own in the data folder.
func logOf(dataFlag string, lines int, follow bool) (logPlace, error) {
	l := systemLayout()
	if dataFlag == "" && os.Getenv("SKALET_DATA") == "" && (logExists(l.Service) || logExists(l.Launcher)) {
		file, command, err := system.ServiceLog(l, logExists, lines, follow)
		return logPlace{file: file, command: command,
			missing: "Skalet's service writes it there once skalet system install, from this version, has set it up",
			refused: "it is the owner's alone to read: run this as the person who ran skalet system install"}, err
	}
	dir, err := paths.DataDir(dataFlag)
	if err != nil {
		return logPlace{}, err
	}
	return logPlace{file: filepath.Join(paths.Data(dir).Logs(), skaletLog),
		missing: "Skalet writes it as it runs on this data folder as you (skalet serve --as-me)",
		refused: "it isn't yours to read"}, nil
}

// showLog writes the last lines of the log in where's file and, with follow, what is added to it after, until ctx
// ends; a log started anew (a new install's) or cut short is followed from its new start.
func showLog(ctx context.Context, where logPlace, lines int, follow bool, poll time.Duration, out io.Writer) error {
	handle, err := openLog(where)
	if err != nil {
		return err
	}
	defer func() { _ = handle.Close() }()
	if err := lastLines(handle, lines, out); err != nil || !follow {
		return err
	}
	for wait(ctx, poll) {
		if err := logMoved(where, &handle); err != nil {
			return err
		}
		if _, err := io.Copy(out, handle); err != nil {
			return err
		}
	}
	return nil
}

// logMoved turns a followed log to its new start where it began again: a new file in its place, as a new install
// makes, or the same file cut short. One that isn't there for now is read on as it was.
func logMoved(where logPlace, handle **os.File) error {
	read, err := (*handle).Seek(0, io.SeekCurrent)
	if err != nil {
		return err
	}
	opened, err := (*handle).Stat()
	if err != nil {
		return err
	}
	if now, err := os.Stat(where.file); err == nil {
		switch {
		case !os.SameFile(now, opened):
			if again, err := openLog(where); err == nil {
				_ = (*handle).Close()
				*handle = again
			}
		case now.Size() < read:
			_, err := (*handle).Seek(0, io.SeekStart)
			return err
		}
	}
	return nil
}

// openLog opens where's file to read, or says why it can't.
func openLog(where logPlace) (*os.File, error) {
	handle, err := os.Open(where.file) // #nosec G304 -- Skalet's log, where its system or its data folder keeps it
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil, fmt.Errorf("no log at %s: %s", where.file, where.missing)
	case errors.Is(err, fs.ErrPermission):
		return nil, fmt.Errorf("the log at %s isn't yours to read: %s", where.file, where.refused)
	}
	return handle, err
}

// lastLines writes the last n lines of the file, as far back as logTail reaches, and leaves it read to its end.
func lastLines(handle *os.File, n int, out io.Writer) error {
	info, err := handle.Stat()
	if err != nil {
		return err
	}
	start := max(0, info.Size()-logTail)
	text := make([]byte, info.Size()-start)
	read, err := handle.ReadAt(text, start)
	if err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	text = text[:read]
	if start > 0 {
		// The window began inside a line: from the next one.
		if cut := bytes.IndexByte(text, '\n'); cut >= 0 {
			text = text[cut+1:]
		}
	}
	end := len(text)
	if end > 0 && text[end-1] == '\n' {
		end-- // the last line's own newline
	}
	from := 0
	for seen := 0; ; {
		at := bytes.LastIndexByte(text[:end], '\n')
		if at < 0 {
			break
		}
		if seen++; seen == n {
			from = at + 1
			break
		}
		end = at
	}
	if _, err := out.Write(text[from:]); err != nil {
		return err
	}
	_, err = handle.Seek(info.Size(), io.SeekStart)
	return err
}
