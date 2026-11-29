package runtimes

import (
	"net/url"
	"strings"
	"testing"
	"unicode/utf8"
)

// FuzzSignInOutput holds the readers of what a runtime prints while it signs in to their contracts, whatever it
// prints: a page is an https address from the output, without a user or a password, and whole; the code is one the
// output gave; the last line is one line, at most 300 bytes, and UTF-8 when the output was; and none of them panics.
func FuzzSignInOutput(f *testing.F) {
	for _, seed := range []string{
		"Visit \x1b]8;;https://claude.ai/oauth?code=1\x07https://claude.ai/oauth?code=1\x1b]8;;\x07 to sign in\n",
		"Open https://user:secret@example.com/ or https://auth.openai.com/codex/device\nEnter this one-time code\n  WXYZ-98765\n",
		"https://still.on/its-way",
		"first\n\x1b[31mError: it went wrong\x1b[0m\n\n",
		"a" + strings.Repeat("æ", 200) + "\n", // cut at 300 bytes, inside an æ
		`{"loggedIn":true}`,
	} {
		f.Add([]byte(seed))
	}
	f.Fuzz(func(t *testing.T, said []byte) {
		text := string(said)
		if page := pageIn(text); page != "" {
			u, err := url.Parse(page)
			if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || !strings.Contains(text, page) {
				t.Fatalf("took %q as a page from %q", page, text)
			}
			if strings.IndexFunc(page, endsPage) >= 0 {
				t.Fatalf("the page %q runs past its end", page)
			}
		}
		if m := Codex.userCode.FindStringSubmatch(stripVT(text)); len(m) > 1 && !strings.Contains(stripVT(text), m[1]) {
			t.Fatalf("a code %q the output didn't give", m[1])
		}
		line := lastLine(said)
		if strings.Contains(line, "\n") || len(line) > 300 || (utf8.Valid(said) && !utf8.Valid([]byte(line))) {
			t.Fatalf("the last line of %q is %q", text, line)
		}
		_ = loggedIn(said, nil)
	})
}
