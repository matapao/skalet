package lock

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func claimFile(t *testing.T) string { return filepath.Join(t.TempDir(), "service.json") }

func self() Owner { return Owner{PID: os.Getpid(), Boot: NewBoot(), Skalet: "0.1.0"} }

func write(t *testing.T, file string, owner any) {
	t.Helper()
	data, err := json.Marshal(owner)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

// deadPID is the PID of a process that has exited.
func deadPID(t *testing.T) int {
	t.Helper()
	name, args := "true", []string{}
	if runtime.GOOS == "windows" {
		name, args = "cmd", []string{"/c", "exit"}
	}
	command := exec.CommandContext(context.Background(), name, args...) // #nosec G204 -- a fixed program
	if err := command.Run(); err != nil {
		t.Fatal(err)
	}
	return command.Process.Pid
}

func TestTakeAndRelease(t *testing.T) {
	file := claimFile(t)
	me := self()
	claim, err := Take(file, me)
	if err != nil || !claim.Owned {
		t.Fatalf("%+v %v", claim, err)
	}
	me.Port = 4100
	if err := claim.Record(me); err != nil {
		t.Fatal(err)
	}
	current, err := read(file)
	if err != nil || current.Port != 4100 {
		t.Fatalf("%+v %v", current, err)
	}
	claim.Release()
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatal("the claim stayed after release")
	}
}

func TestALiveOwnerKeepsTheFolder(t *testing.T) {
	file := claimFile(t)
	other := Owner{PID: os.Getppid(), Port: 4100, Boot: NewBoot(), Skalet: "0.1.0"}
	write(t, file, other)
	claim, err := Take(file, self())
	if err != nil {
		t.Fatal(err)
	}
	if claim.Owned || claim.Current == nil || claim.Current.Boot != other.Boot || claim.Current.Port != 4100 {
		t.Fatalf("%+v", claim)
	}
	claim.Release() // never removes another owner's claim
	if _, err := os.Stat(file); err != nil {
		t.Fatal("release removed another owner's claim")
	}
}

func TestADeadOwnersClaimIsTaken(t *testing.T) {
	file := claimFile(t)
	write(t, file, Owner{PID: deadPID(t), Boot: NewBoot()})
	claim, err := Take(file, self())
	if err != nil || !claim.Owned {
		t.Fatalf("%+v %v", claim, err)
	}
}

func TestAnUnreadableClaimIsStale(t *testing.T) {
	file := claimFile(t)
	if err := os.WriteFile(file, []byte(`{"pid":`), 0o600); err != nil {
		t.Fatal(err)
	}
	claim, err := Take(file, self())
	if err != nil || !claim.Owned {
		t.Fatalf("%+v %v", claim, err)
	}
}

func TestOurOwnPIDWithAnotherBootIsStale(t *testing.T) {
	file := claimFile(t)
	write(t, file, Owner{PID: os.Getpid(), Boot: NewBoot()})
	claim, err := Take(file, self())
	if err != nil || !claim.Owned {
		t.Fatalf("%+v %v", claim, err)
	}
}

func TestAnAbandonedRecoveryExpires(t *testing.T) {
	file := claimFile(t)
	dead := Owner{PID: deadPID(t), Boot: NewBoot()}
	write(t, file, dead)
	recovery := filepath.Join(filepath.Dir(file), "recover-"+dead.Boot+".json")
	write(t, recovery, dead)
	if _, err := Take(file, self()); err == nil {
		t.Fatal("took the folder while another process was recovering it")
	}
	old := time.Now().Add(-time.Minute)
	if err := os.Chtimes(recovery, old, old); err != nil {
		t.Fatal(err)
	}
	claim, err := Take(file, self())
	if err != nil || !claim.Owned {
		t.Fatalf("%+v %v", claim, err)
	}
}
