//go:build !windows

package tasksandbox

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// A turn is given regular files of its own named folder only, by clean paths below it that go through no link, within
// its limits: the same root a page's folderFiles reaches, by paths as it names them.
func TestATurnIsGivenFilesOfItsFolderOnly(t *testing.T) {
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	r := Runner{home: home}
	w, err := r.OpenWorkspace(t.Context(), "notes", "codex", "report:7", "")
	if err != nil {
		t.Fatal(err)
	}
	folder := filepath.Join(home, "tasks", w.Folder)
	w.Close()
	secret := filepath.Join(home, "secret.pdf")
	for _, name := range []string{filepath.Join(folder, "kept", "mail.pdf"), secret} {
		if err := os.MkdirAll(filepath.Dir(name), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, []byte("%PDF"), 0o600); err != nil { // #nosec G703 -- a synthetic file in the test's own folders.
			t.Fatal(err)
		}
	}
	for link, target := range map[string]string{"escape.pdf": secret, "inside.pdf": filepath.Join(folder, "kept", "mail.pdf"), "linked": filepath.Join(folder, "kept")} {
		if err := os.Symlink(target, filepath.Join(folder, link)); err != nil {
			t.Fatal(err)
		}
	}
	root, err := r.OpenFolder("notes", "report:7")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	given := File{Path: "kept/mail.pdf", Name: "Mail from the bank.pdf", Type: "application/pdf"}
	if err := CheckFiles(root, []File{given, {Path: "kept/mail.pdf"}}); err != nil {
		t.Fatal(err)
	}
	if err := CheckFiles(root, slices.Repeat([]File{given}, MaxFiles)); err != nil {
		t.Fatal("files at their limit:", err)
	}
	for name, c := range map[string]struct {
		file File
		why  string
	}{
		"outside":                  {File{Path: "../secret.pdf"}, "isn't a clean path below"},
		"rooted":                   {File{Path: secret}, "isn't a clean path below"},
		"by a path not clean":      {File{Path: "kept/../kept/mail.pdf"}, "isn't a clean path below"},
		"with a backslash":         {File{Path: `kept\mail.pdf`}, "isn't a clean path below"},
		"with a colon":             {File{Path: "C:/kept/mail.pdf"}, "isn't a clean path below"},
		"a link out":               {File{Path: "escape.pdf"}, "is a link"},
		"a link in":                {File{Path: "inside.pdf"}, "is a link"},
		"through a link":           {File{Path: "linked/mail.pdf"}, "reached through a link"},
		"a folder":                 {File{Path: "kept"}, "isn't a regular file"},
		"the folder":               {File{Path: "."}, "isn't a regular file"},
		"not there":                {File{Path: "kept/none.pdf"}, "isn't in the turn's folder"},
		"no path":                  {File{Name: "Mail"}, "path is from 1 byte"},
		"a path over its limit":    {File{Path: strings.Repeat("p", MaxFilePathBytes+1)}, "path is from 1 byte"},
		"a name over its limit":    {File{Path: given.Path, Name: strings.Repeat("n", MaxFileNameBytes+1)}, "name is at most"},
		"a name with a line break": {File{Path: given.Path, Name: "Mail\n[x](file:///etc/passwd)"}, "no control characters"},
		"a type over its limit":    {File{Path: given.Path, Type: "image/" + strings.Repeat("t", MaxFileTypeBytes)}, "type is at most"},
	} {
		if err := CheckFiles(root, []File{given, c.file}); err == nil || !strings.Contains(err.Error(), c.why) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if err := CheckFiles(root, slices.Repeat([]File{given}, MaxFiles+1)); err == nil {
		t.Error("too many files were given")
	}
}

// On a session's first turn its runtime is told its files after the person's words and a blank line, each a Markdown
// link to the file, a line each, its name and path escaped; Codex has an app's instructions ahead. A resumed turn is
// told none, and a turn with none is told the words alone.
func TestAFirstTurnIsToldItsFilesAndAResumedOneNone(t *testing.T) {
	task := "/srv/skalet home/tasks/" + standInTask
	at := "file:///srv/skalet%20home/tasks/" + standInTask + "/"
	files := []File{
		{Path: "kept/mail from the bank.pdf", Name: "Mail from the bank.pdf", Type: "application/pdf"},
		{Path: "scans/Receipt (2) #4 50%.png", Type: "image/png"},
		{Path: "notes/ø?.md", Name: "a [draft] `x` <b> \\ end"},
	}
	links := "[Mail from the bank.pdf](" + at + "kept/mail%20from%20the%20bank.pdf)\n" +
		"[Receipt (2) #4 50%.png](" + at + "scans/Receipt%20%282%29%20%234%2050%25.png)\n" +
		"[a \\[draft\\] \\`x\\` \\<b\\> \\\\ end](" + at + "notes/%C3%B8%3F.md)"
	first := Turn{Runtime: "claude-code", Prompt: "Pay the bill.", Files: files}
	if got := input(first, task); got != "Pay the bill.\n\n"+links {
		t.Fatalf("Claude Code's first turn:\n%s", got)
	}
	first.Runtime, first.Instructions = "codex", []string{"Answer as the unit."}
	if got := input(first, task); got != "Answer as the unit.\n\nPay the bill.\n\n"+links {
		t.Fatalf("Codex's first turn:\n%s", got)
	}
	for _, runtime := range []string{"claude-code", "codex"} {
		if got := input(Turn{Runtime: runtime, Prompt: "Pay it.", Files: files, Resume: true, Session: "s"}, task); got != "Pay it." {
			t.Errorf("%s's resumed turn was told its files: %q", runtime, got)
		}
		if got := input(Turn{Runtime: runtime, Prompt: "Pay it."}, task); got != "Pay it." {
			t.Errorf("%s's turn without files: %q", runtime, got)
		}
	}
}

// Codex also takes the pictures of a session's first turn as images, each by its own --image with its value attached,
// ahead of the prompt's "-": only a picture's type, never on a resumed turn, and never one whose path a comma would
// split. Claude Code gets the links alone.
func TestCodexTakesAFirstTurnsPicturesAsImages(t *testing.T) {
	task := filepath.Join(t.TempDir(), "tasks", standInTask)
	files := []File{
		{Path: "a.png", Type: "image/png"}, {Path: "kept/b.jpg", Type: "IMAGE/JPEG"}, {Path: "c.gif", Type: "image/gif"},
		{Path: "d d.webp", Type: "image/webp"}, {Path: "e.pdf", Type: "application/pdf"}, {Path: "f.svg", Type: "image/svg+xml"},
		{Path: "g, h.png", Type: "image/png"}, {Path: "i.png"},
	}
	args := func(runtime string, resume bool) []string {
		l := launch{task: task, port: 4100}
		if err := l.configure(Turn{Runtime: runtime, Session: "s", Resume: resume, Files: files}, Model{Name: "m"}, "token"); err != nil {
			t.Fatal(err)
		}
		return l.args
	}
	var images []string
	for _, arg := range args("codex", false) {
		if strings.HasPrefix(arg, "--image") || strings.HasPrefix(arg, "-i") {
			images = append(images, arg)
		}
	}
	want := []string{"--image=" + filepath.Join(task, "a.png"), "--image=" + filepath.Join(task, "kept", "b.jpg"),
		"--image=" + filepath.Join(task, "c.gif"), "--image=" + filepath.Join(task, "d d.webp")}
	codex := args("codex", false)
	if !slices.Equal(images, want) || codex[len(codex)-1] != "-" || !slices.Equal(codex[len(codex)-1-len(want):len(codex)-1], want) {
		t.Fatalf("Codex's arguments: %q", codex)
	}
	for _, c := range []struct {
		runtime string
		resume  bool
	}{{"codex", true}, {"claude-code", false}, {"claude-code", true}} {
		if got := strings.Join(args(c.runtime, c.resume), " "); strings.Contains(got, "--image") || strings.Contains(got, task) {
			t.Errorf("%s (resumed %t) got pictures: %s", c.runtime, c.resume, got)
		}
	}
}

// Run gives a turn no file it can't, and starts nothing.
func TestRunGivesNoFileOutsideItsTask(t *testing.T) {
	r, program := standIn(t)
	turn := Turn{Runtime: "claude-code", Folder: standInTask, Session: "session-1", Prompt: "Work.", Files: []File{{Path: "../secret.pdf"}}}
	err := r.Run(t.Context(), turn, program, Model{Name: "opus"}, strings.Repeat("t", 32), 4100, func(Event) error { return nil })
	if err == nil || !strings.Contains(err.Error(), "isn't a clean path below the turn's folder") {
		t.Fatal(err)
	}
}
