package device

import (
	"os"
	"runtime"
	"testing"
)

// The test's own process says what it is: a user's, unless the tests run as root.
func TestPrivilegedSaysWhatThisProcessIs(t *testing.T) {
	got := Privileged()
	if runtime.GOOS != "windows" && (got != "") != (os.Geteuid() == 0) {
		t.Fatalf("Privileged() = %q with effective user %d", got, os.Geteuid())
	}
}
