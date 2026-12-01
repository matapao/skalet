package system

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"os/user"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode/utf16"
)

// BatchLogon gives a Windows user the right to log on as a batch job (SeBatchLogonRight), or takes it away. A task
// registered with its user's password starts only with that right, which Windows gives standard users nowhere by
// default (only Administrators, Backup Operators and two service groups have it). Windows' own secedit exports the
// user rights, that one line alone gets the user's SID or loses it, and secedit configures the rights again; its files
// go in a private temporary folder, removed after. The SID is looked up as the step runs: install makes the user first.
type BatchLogon struct {
	User     string // the user, by name
	Grant    bool   // give the right; else take it away, which for a user without it is nothing to do
	System32 string // where secedit is
}

// batchRight is the user right's name, as secedit's files write it.
const batchRight = "SeBatchLogonRight"

// rightsBytes is the most of secedit's export read: every user right on a computer with many accounts is a few
// kilobytes, so a megabyte is far past any real one and keeps a strange file from being read whole.
const rightsBytes = 1 << 20

// windowsSID is a SID as secedit writes it after the star: S-1, its authority, and its parts.
var windowsSID = regexp.MustCompile(`^S-1-[0-9]+(-[0-9]+)+$`)

// BatchLogon gives b's user the right, or takes it away, through secedit by absolute path (batchLogon).
func (m Machine) BatchLogon(b BatchLogon) error { return batchLogon(b, m.Run, userSID) }

// userSID is a user's SID: os/user's Uid on Windows.
func userSID(name string) (string, error) {
	found, err := user.Lookup(name)
	if err != nil {
		return "", err
	}
	return found.Uid, nil
}

func batchLogon(b BatchLogon, run func(command []string) (string, error), sidOf func(string) (string, error)) error {
	sid, err := sidOf(b.User)
	if err != nil {
		if !b.Grant {
			return nil // no such user, so no right of its to take away
		}
		return fmt.Errorf("the user %s isn't there to give the right: %w", b.User, err)
	}
	if !windowsSID.MatchString(sid) {
		return fmt.Errorf("%s's SID, %q, isn't one secedit writes", b.User, sid)
	}
	folder, err := os.MkdirTemp("", "skalet-rights-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(folder) }()
	secedit := b.System32 + `\secedit.exe`
	exported, edited := filepath.Join(folder, "rights.inf"), filepath.Join(folder, "batch.inf")
	step := func(args ...string) error {
		command := append([]string{secedit}, args...)
		if out, err := run(command); err != nil {
			return fmt.Errorf("%s: %w%s", shown(command), err, said(out))
		}
		return nil
	}
	if err := step("/export", "/cfg", exported, "/areas", "USER_RIGHTS"); err != nil {
		return err
	}
	inf, err := readBounded(exported, rightsBytes)
	if err != nil {
		return err
	}
	changed, again, err := withBatchRight(inf, sid, b.Grant)
	if err != nil || !again {
		return err
	}
	if err := os.WriteFile(edited, changed, 0o600); err != nil {
		return err
	}
	return step("/configure", "/db", filepath.Join(folder, "rights.sdb"), "/cfg", edited, "/areas", "USER_RIGHTS")
}

// readBounded is a file's bytes, refused when longer than most.
func readBounded(path string, most int64) ([]byte, error) {
	f, err := os.Open(path) // #nosec G304 -- secedit's export, in the step's own private folder
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(io.LimitReader(f, most+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > most {
		return nil, fmt.Errorf("secedit's export of the user rights is longer than %d bytes", most)
	}
	return data, nil
}

// withBatchRight is secedit's export of the user rights with sid given the batch logon right (grant) or taken out of
// it, and whether that changed it: only that line, every other line as it was, the file in UTF-16 with a byte order
// mark and its own line ends, as secedit writes and reads it. A SID already there, or not there to take, is no change,
// and the export comes back as it was.
func withBatchRight(inf []byte, sid string, grant bool) ([]byte, bool, error) {
	text, err := infText(inf)
	if err != nil {
		return nil, false, err
	}
	end := "\n"
	if strings.Contains(text, "\r\n") {
		end = "\r\n"
	}
	lines := strings.Split(text, end)
	entry := "*" + sid
	section, header, at := "", -1, -1
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]") {
			section = strings.ToLower(trimmed)
			if section == "[privilege rights]" {
				header = i
			}
			continue
		}
		name, _, found := strings.Cut(trimmed, "=")
		if found && section == "[privilege rights]" && strings.EqualFold(strings.TrimSpace(name), batchRight) {
			at = i
		}
	}
	if at < 0 {
		if !grant {
			return inf, false, nil
		}
		line := batchRight + " = " + entry
		if header < 0 {
			lines = append(slices.Clip(lines), "[Privilege Rights]", line)
		} else {
			lines = append(lines[:header+1:header+1], append([]string{line}, lines[header+1:]...)...)
		}
		return utf16File([]byte(strings.Join(lines, end))), true, nil
	}
	_, values, _ := strings.Cut(lines[at], "=")
	kept, had := []string{}, false
	for value := range strings.SplitSeq(values, ",") {
		value = strings.TrimSpace(value)
		switch {
		case value == "":
		case strings.EqualFold(value, entry):
			had = true
			if grant {
				kept = append(kept, value)
			}
		default:
			kept = append(kept, value)
		}
	}
	if had == grant {
		return inf, false, nil
	}
	if grant {
		kept = append(kept, entry)
	}
	lines[at] = batchRight + " = " + strings.Join(kept, ",")
	return utf16File([]byte(strings.Join(lines, end))), true, nil
}

// infText is a secedit file's text: UTF-16 after its byte order mark, as secedit writes it, or UTF-8.
func infText(inf []byte) (string, error) {
	if body, ok := bytes.CutPrefix(inf, []byte{0xff, 0xfe}); ok {
		if len(body)%2 != 0 {
			return "", errors.New("secedit's export ends inside a character")
		}
		units := make([]uint16, len(body)/2)
		for i := range units {
			units[i] = binary.LittleEndian.Uint16(body[2*i:])
		}
		return string(utf16.Decode(units)), nil
	}
	if body, ok := bytes.CutPrefix(inf, []byte{0xef, 0xbb, 0xbf}); ok {
		return string(body), nil
	}
	return string(inf), nil
}
