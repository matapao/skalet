package server

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// No command line holds the address Skalet opens, as another user of the computer could read one: macOS's opener
// reads it, and elsewhere the opener gets a page only the person may read, which sends the browser on. Pages earlier
// openings left go once their ticket can't open anything, and an address that could break out of the page opens
// nothing.
func TestTheOpenedAddressIsOnNoCommandLine(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	t.Setenv("LocalAppData", filepath.Join(home, "AppData"))
	const target = "http://127.0.0.1:4100/#ticket=ONE-USE-TICKET"
	program, args, stdin, err := opener("darwin", target)
	if err != nil || program != "osascript" || strings.Contains(strings.Join(args, " "), "TICKET") ||
		stdin != `open location "`+target+`"` {
		t.Fatal(program, args, stdin, err)
	}
	cache, err := os.UserCacheDir()
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(cache, "Skalet", "open")
	if err := os.MkdirAll(dir, 0o755); err != nil { // #nosec G301 -- a folder others may read, made private by the opening
		t.Fatal(err)
	}
	left := filepath.Join(dir, "open-left.html")
	if err := os.WriteFile(left, []byte("an old ticket"), 0o600); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-2 * leftoverOpening)
	if err := os.Chtimes(left, old, old); err != nil {
		t.Fatal(err)
	}
	for _, goos := range []string{"linux", "windows"} {
		program, args, stdin, err := opener(goos, target)
		if err != nil || stdin != "" || strings.Contains(program+strings.Join(args, " "), "TICKET") {
			t.Fatal(goos, program, args, err)
		}
		page := args[len(args)-1]
		data, err := os.ReadFile(page) // #nosec G304 -- the page the test's opening wrote
		if err != nil || !strings.Contains(string(data), `content="0;url=`+target+`"`) || filepath.Dir(page) != dir {
			t.Fatal(goos, page, string(data), err)
		}
		if runtime.GOOS != "windows" {
			for path, mode := range map[string]os.FileMode{page: 0o600, dir: 0o700} {
				if info, err := os.Stat(path); err != nil || info.Mode().Perm() != mode {
					t.Fatal("not private to the person:", path, info.Mode(), err)
				}
			}
		}
	}
	if _, err := os.Stat(left); err == nil {
		t.Error("a page an earlier opening left is still there")
	}
	for _, bad := range []string{`http://127.0.0.1:4100/" & do shell script "id`, "http://127.0.0.1:4100/\"><script>", `http://127.0.0.1:4100/\`} {
		for _, goos := range []string{"darwin", "linux"} {
			if _, _, _, err := opener(goos, bad); err == nil {
				t.Errorf("%s opened %q", goos, bad)
			}
		}
	}
}
