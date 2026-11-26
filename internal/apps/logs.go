package apps

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// logLimit is how large a log grows before it moves aside to <name>.1.log, replacing the one there.
const logLimit = 1 << 20

// logFile is an app's log: its output, and Skalet's own lines about it. Skalet writes no environment, token or
// sign-in into it.
type logFile struct {
	mu   sync.Mutex
	path string
	file *os.File
	size int64
}

func openLog(dir, name string) (*logFile, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	l := &logFile{path: filepath.Join(dir, name+".log")}
	err := l.open()
	return l, err
}

func (l *logFile) open() error {
	file, err := os.OpenFile(l.path, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600) // #nosec G304 -- logs/<app id>.log
	if err != nil {
		return err
	}
	info, err := file.Stat()
	if err != nil {
		_ = file.Close()
		return err
	}
	l.file, l.size = file, info.Size()
	return nil
}

func (l *logFile) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.file == nil {
		return len(p), nil
	}
	if l.size+int64(len(p)) > logLimit {
		_ = l.file.Close()
		_ = os.Rename(l.path, l.path[:len(l.path)-len(".log")]+".1.log")
		if err := l.open(); err != nil {
			l.file = nil
			return len(p), nil //nolint:nilerr // a log that can't be written never stops the app
		}
	}
	n, err := l.file.Write(p)
	l.size += int64(n)
	return n, err
}

// note writes one of Skalet's own lines about the app.
func (l *logFile) note(format string, args ...any) {
	_, _ = fmt.Fprintf(l, "[skalet %s] %s\n", time.Now().Format(time.RFC3339), fmt.Sprintf(format, args...))
}

// tail is the end of the log, at most max bytes.
func (l *logFile) tail(max int64) ([]byte, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	data, err := os.ReadFile(l.path) // #nosec G304 -- logs/<app id>.log
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > max {
		data = data[int64(len(data))-max:]
	}
	return data, nil
}

func (l *logFile) close() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.file != nil {
		_ = l.file.Close()
		l.file = nil
	}
}
