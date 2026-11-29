package paths

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestPrivateMakesAFolderOnlyThisUserMayUse(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "a", "b")
	if err := Private(dir); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o700 {
		t.Fatalf("mode %v", info.Mode().Perm())
	}
}

func TestPrivateRefusesOpenFoldersLinksAndFiles(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows folders are private by their ACLs")
	}
	root := t.TempDir()
	open := filepath.Join(root, "open")
	if err := os.Mkdir(open, 0o755); err != nil { // #nosec G301 -- the test needs a folder open to others
		t.Fatal(err)
	}
	if err := os.Chmod(open, 0o755); err != nil { // #nosec G302 -- the test needs a folder open to others
		t.Fatal(err)
	}
	link := filepath.Join(root, "link")
	if err := os.Symlink(t.TempDir(), link); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(root, "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{open, link} {
		if err := Private(dir); !errors.Is(err, ErrNotPrivate) {
			t.Errorf("%s: %v", dir, err)
		}
	}
	if err := Private(file); err == nil {
		t.Error("a file passed as a folder")
	}
}

func TestApartRefusesNestedFolders(t *testing.T) {
	root := t.TempDir()
	cases := []struct {
		data, account string
		ok            bool
	}{
		{filepath.Join(root, "data"), filepath.Join(root, "account"), true},
		{filepath.Join(root, "data"), filepath.Join(root, "data", "account"), false},
		{filepath.Join(root, "account", "data"), filepath.Join(root, "account"), false},
		{filepath.Join(root, "same"), filepath.Join(root, "same"), false},
	}
	for _, c := range cases {
		if err := Apart(c.data, c.account); (err == nil) != c.ok {
			t.Errorf("%s and %s: ok %v, got %v", c.data, c.account, c.ok, err)
		}
	}
}

func TestApartSeesThroughLinks(t *testing.T) {
	root := t.TempDir()
	data := filepath.Join(root, "data")
	if err := os.Mkdir(data, 0o700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "link")
	if err := os.Symlink(data, link); err != nil {
		t.Skip("no symbolic links here")
	}
	if err := Apart(data, filepath.Join(link, "account")); err == nil {
		t.Fatal("an account folder inside the data folder through a link passed")
	}
}

func TestFoldersFromTheEnvironment(t *testing.T) {
	t.Setenv("SKALET_DATA", filepath.Join(t.TempDir(), "d"))
	got, err := DataDir("")
	if err != nil || got != os.Getenv("SKALET_DATA") {
		t.Fatalf("%q %v", got, err)
	}
	flag := t.TempDir()
	if got, _ := DataDir(flag); got != flag {
		t.Fatalf("the flag lost to the environment: %q", got)
	}
	t.Setenv("SKALET_ACCOUNT_DIR", "relative/place")
	if _, err := AccountDir(); err == nil {
		t.Fatal("a relative account folder passed")
	}
	account := t.TempDir()
	t.Setenv("SKALET_ACCOUNT_DIR", account)
	if got, err := AccountDir(); err != nil || got != account {
		t.Fatalf("%q %v", got, err)
	}
}
