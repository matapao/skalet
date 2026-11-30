package system

import (
	"encoding/json"
	"os"
	"os/user"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

// self is whoever runs the test, as an Owner: changing an owner to anyone else takes an administrator.
func self() Owner {
	if runtime.GOOS == "windows" {
		return Owner{}
	}
	return Owner{User: strconv.Itoa(os.Getuid()), Group: strconv.Itoa(os.Getgid())}
}

// A link someone put where the file goes is replaced, never followed: what it points to stays as it was.
func TestAPlacedFileReplacesALinkAndNeverFollowsIt(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a link here takes an administrator or developer mode on Windows")
	}
	under, elsewhere := t.TempDir(), t.TempDir()
	target := filepath.Join(elsewhere, "shadow")
	if err := os.WriteFile(target, []byte("the system's own\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(under, "owner-token")); err != nil {
		t.Fatal(err)
	}
	if err := placeFile(Placed{Under: under, Path: "owner-token", Owner: self()}, []byte("token\n")); err != nil {
		t.Fatal(err)
	}
	if kept, _ := os.ReadFile(target); string(kept) != "the system's own\n" { // #nosec G304 -- the test's own file
		t.Fatalf("the link was followed: %q", kept)
	}
	info, err := os.Lstat(filepath.Join(under, "owner-token"))
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0o600 {
		t.Fatalf("the placed file: %v %v", info, err)
	}
	if written, _ := os.ReadFile(filepath.Join(under, "owner-token")); string(written) != "token\n" { // #nosec G304 -- as above
		t.Fatalf("written %q", written)
	}
	// Discarding it later takes a link there away as a link, too.
	if err := os.Remove(filepath.Join(under, "owner-token")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(under, "owner-token")); err != nil {
		t.Fatal(err)
	}
	if err := discard(Placed{Under: under, Path: "owner-token"}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(filepath.Join(under, "owner-token")); !os.IsNotExist(err) {
		t.Fatal("the link stayed")
	}
	if _, err := os.Stat(target); err != nil {
		t.Fatal("what the link pointed to was removed")
	}
}

// A folder on the way that is a link, to anywhere, stops the placement: nothing is made or written through it.
func TestAFolderThatIsALinkStopsAPlacement(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a link here takes an administrator or developer mode on Windows")
	}
	under, elsewhere := t.TempDir(), t.TempDir()
	if err := os.Mkdir(filepath.Join(under, ".config"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(elsewhere, filepath.Join(under, ".config", "Skalet")); err != nil {
		t.Fatal(err)
	}
	err := placeFile(Placed{Under: under, Path: ".config/Skalet/owner-token", Owner: self()}, []byte("t\n"))
	if err == nil || !strings.Contains(err.Error(), "isn't a folder") {
		t.Fatalf("through a link: %v", err)
	}
	if entries, _ := os.ReadDir(elsewhere); len(entries) != 0 {
		t.Fatalf("written through the link: %v", entries)
	}
	if err := placeFolder(Placed{Under: under, Path: ".config/Skalet", Owner: self()}); err == nil {
		t.Fatal("a folder placed through a link")
	}
}

// Folders are made where they are missing, each private; one that is there already is made private again.
func TestPlacedFoldersArePrivateAndTheirOwners(t *testing.T) {
	under := t.TempDir()
	if err := os.Mkdir(filepath.Join(under, "data"), 0o750); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"data", "account", "a/b/c"} {
		if err := placeFolder(Placed{Under: under, Path: path, Owner: self()}); err != nil {
			t.Fatal(path, err)
		}
		info, err := os.Lstat(filepath.Join(under, filepath.FromSlash(path)))
		if err != nil || !info.IsDir() {
			t.Fatalf("%s: %v %v", path, info, err)
		}
		if runtime.GOOS != "windows" && info.Mode().Perm() != 0o700 {
			t.Errorf("%s: %v", path, info.Mode())
		}
	}
	// A folder of the person's on the way, as their ~/.config, keeps its own mode: only the placed one is made private.
	if err := placeFolder(Placed{Under: under, Path: "data/Skalet", Owner: self()}); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Lstat(filepath.Join(under, "data")); runtime.GOOS != "windows" &&
		(err != nil || info.Mode().Perm() != 0o700) {
		t.Errorf("the folder on the way: %v %v", info, err)
	}
	// #nosec G302 -- the test's own folder, its mode what is tested
	if err := os.Chmod(filepath.Join(under, "data"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := placeFolder(Placed{Under: under, Path: "data/Skalet", Owner: self()}); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Lstat(filepath.Join(under, "data")); runtime.GOOS != "windows" &&
		(err != nil || info.Mode().Perm() != 0o750) {
		t.Errorf("the folder on the way was changed: %v %v", info, err)
	}
	for _, bad := range []string{"", "../out", "a//b", "/abs", "a/./b", `a\b`} {
		if err := placeFolder(Placed{Under: under, Path: bad}); err == nil {
			t.Errorf("%q placed", bad)
		}
	}
}

// A folder that is someone else's is never written in as an administrator: its owner could change it on the way.
func TestAFolderOfAnotherOwnerIsRefused(t *testing.T) {
	if runtime.GOOS == "windows" || os.Getuid() == 0 {
		t.Skip("owners are Unix's, and the administrator's own folders pass")
	}
	other := Owner{User: strconv.Itoa(os.Getuid() + 1), Group: strconv.Itoa(os.Getgid())}
	err := placeFile(Placed{Under: t.TempDir(), Path: "owner-token", Owner: other}, []byte("t\n"))
	if err == nil || !strings.Contains(err.Error(), "isn't its owner's") {
		t.Fatalf("someone else's folder: %v", err)
	}
	if _, err := lookup(Owner{User: "no-such-user-here", Group: "no-such-group-here"}); err == nil {
		t.Fatal("an owner who isn't here")
	}
}

// The record of the user install made is written whole, with the ids it has as the step runs where it asks.
func TestTheRecordKeepsTheIdsOfWhatInstallMade(t *testing.T) {
	me, err := user.Current()
	if err != nil {
		t.Fatal(err)
	}
	group, err := user.LookupGroupId(me.Gid)
	if err != nil {
		t.Skip("this computer's own group has no name to look up")
	}
	path := filepath.Join(t.TempDir(), madeFile)
	if err := (Machine{}).Record(Record{Path: path, Made: Made{User: me.Username, Group: group.Name},
		Lookup: true}); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path) // #nosec G304 -- the test's own file
	var m Made
	if json.Unmarshal(data, &m) != nil || m.UID != me.Uid || m.GID != me.Gid || readMade(data, nil) == nil {
		t.Fatalf("record %s", data)
	}
}
