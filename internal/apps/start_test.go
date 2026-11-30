package apps

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
)

// Stopping an app whose start is under way ends that start: once Stop returns, the start is over and nothing of it
// runs, or starts after.
func TestStopEndsAStartUnderWay(t *testing.T) {
	m, _ := manager(t)
	marker := filepath.Join(t.TempDir(), "started")
	a, err := m.Install(context.Background(), scriptApp(t, "slow", "touch '"+marker+"'\nexec sleep 300\n"), false)
	if err != nil {
		t.Fatal(err)
	}
	entered, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	m.o.Env = func(*App) map[string]string { // the start, held before its process starts
		once.Do(func() { close(entered) })
		<-release
		return nil
	}
	started := make(chan error, 1)
	go func() { started <- a.Start(context.Background()) }()
	<-entered
	stopped := make(chan error, 1)
	go func() { stopped <- a.Stop(context.Background()) }()
	for state, _ := a.State(); state == Starting; state, _ = a.State() {
		runtime.Gosched() // until Stop has the app
	}
	close(release)
	if err := <-stopped; err != nil {
		t.Fatal(err)
	}
	a.mu.Lock()
	ready, proc, state := a.ready, a.proc, a.state
	a.mu.Unlock()
	select {
	case <-ready:
	default:
		t.Fatal("Stop returned while the start went on")
	}
	if proc != nil || state != Stopped {
		t.Fatalf("after Stop, the app is %s with a process=%v", state, proc != nil)
	}
	if err := <-started; err == nil {
		t.Fatal("the start that was stopped says it started")
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("the service started after it was stopped")
	}
	a.mu.Lock() // and a stop is no crash, which would restart it
	crashes := len(a.crashes)
	a.mu.Unlock()
	if crashes != 0 {
		t.Fatal("a stop counted as a crash")
	}
}
