package system

import (
	"reflect"
	"strings"
	"testing"
)

// The service's log is where each system keeps it: launchd's file on macOS, outside Skalet's private home, which the
// plist names for what Skalet says; systemd's journal on Linux, through journalctl where the distribution keeps it;
// nowhere on Windows, which says so.
func TestTheServicesLogIsWhereItsSystemKeepsIt(t *testing.T) {
	mac := layout("darwin")
	file, command, err := ServiceLog(mac, func(string) bool { return true }, 100, true)
	if err != nil || file != "/Library/Application Support/Skalet/serve.log" || command != nil {
		t.Fatalf("macOS: %q %q %v", file, command, err)
	}
	if strings.HasPrefix(file, mac.Home+"/") {
		t.Fatal("the log is in Skalet's private home, where the owner can't read it")
	}
	plist := string(MacPlist(mac))
	for _, key := range []string{"StandardOutPath", "StandardErrorPath"} {
		if !strings.Contains(plist, "<key>"+key+"</key>\n\t<string>"+mac.Log+"</string>") {
			t.Errorf("the plist sends no %s to the log", key)
		}
	}
	linux := layout("linux")
	only := func(path string) func(string) bool { return func(p string) bool { return p == path } }
	_, command, err = ServiceLog(linux, only("/bin/journalctl"), 20, false)
	if want := []string{"/bin/journalctl", "--unit", "skalet.service", "--no-pager", "--lines", "20"}; err != nil ||
		!reflect.DeepEqual(command, want) {
		t.Fatalf("Linux: %q %v", command, err)
	}
	_, command, err = ServiceLog(linux, only("/usr/bin/journalctl"), 5, true)
	if want := []string{"/usr/bin/journalctl", "--unit", "skalet.service", "--no-pager", "--lines", "5", "--follow"}; err != nil ||
		!reflect.DeepEqual(command, want) {
		t.Fatalf("Linux, followed: %q %v", command, err)
	}
	if _, _, err := ServiceLog(linux, only(""), 5, false); err == nil || !strings.Contains(err.Error(), "no journalctl") {
		t.Fatalf("Linux with no journalctl: %v", err)
	}
	if _, _, err := ServiceLog(layout("windows"), only(""), 5, false); err == nil ||
		!strings.Contains(err.Error(), "on Windows, Skalet's service keeps no log") {
		t.Fatalf("Windows: %v", err)
	}
}
