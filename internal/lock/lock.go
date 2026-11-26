// Package lock lets one Skalet own a data folder at a time, as Zirbel's service-lock.ts and lock.go do: an exclusive
// hard link to service.json, with a dead owner's claim recovered one process at a time.
package lock

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"time"

	"skalet.app/skalet/internal/files"
)

// Owner is what service.json says about the Skalet that owns the folder.
type Owner struct {
	PID    int    `json:"pid"`
	Port   int    `json:"port"` // the launcher's, once it listens
	Boot   string `json:"boot"`
	Skalet string `json:"skalet"`
}

var uuidPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// invalid stands for a claim cut short by a crash or power loss: stale, so it can't lock the folder until someone
// deletes it by hand.
var invalid = &Owner{Boot: "invalid"}

var errNoClaim = errors.New("no claim")

// recoveryTimeout expires a recovery file left by a process killed while it recovered.
const recoveryTimeout = 30 * time.Second

// NewBoot is a random UUID naming one run of Skalet.
func NewBoot() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

// Read is the claim in file: its owner, or an error when there is none.
func Read(file string) (*Owner, error) {
	current, err := read(file)
	if err == nil && current == invalid {
		return nil, errNoClaim
	}
	return current, err
}

func read(file string) (*Owner, error) {
	data, err := os.ReadFile(file) // #nosec G304 -- <data>/service.json, a fixed name in the data folder
	if errors.Is(err, os.ErrNotExist) {
		return nil, errNoClaim
	} else if err != nil {
		return nil, err
	}
	var current Owner
	if err := json.Unmarshal(data, &current); err != nil || current.PID <= 0 || !uuidPattern.MatchString(current.Boot) {
		return invalid, nil //nolint:nilerr // an unreadable claim is stale, not a failure
	}
	return &current, nil
}

// Claim is the result of Take: this process owns the folder, or Current does.
type Claim struct {
	Owned   bool
	Current *Owner
	file    string
	self    Owner
}

// Release gives the folder up, if this process still owns it.
func (c *Claim) Release() {
	if current, err := read(c.file); err == nil && current.Boot == c.self.Boot {
		_ = os.Remove(c.file)
	}
}

// Record rewrites the claim, as when the launcher's port is known.
func (c *Claim) Record(self Owner) error {
	if self.Boot != c.self.Boot {
		return errors.New("a claim records only its own boot")
	}
	c.self = self
	return files.WriteJSON(c.file, self)
}

// Take claims file for self. A live owner keeps it; a dead one's claim, or an unreadable one, is removed and taken.
func Take(file string, self Owner) (*Claim, error) {
	root := filepath.Dir(file)
	if err := os.MkdirAll(root, 0o700); err != nil {
		return nil, err
	}
	temp := filepath.Join(root, "service-"+self.Boot+".tmp")
	if err := writeSynced(temp, self); err != nil {
		return nil, err
	}
	defer func() { _ = os.Remove(temp) }()
	for {
		if err := os.Link(temp, file); err == nil {
			return &Claim{Owned: true, file: file, self: self}, nil
		} else if !errors.Is(err, os.ErrExist) {
			return nil, err
		}
		current, err := read(file)
		if errors.Is(err, errNoClaim) {
			continue // the owner released it: link again
		} else if err != nil {
			return nil, err
		}
		// A claim with our own PID but another boot is stale: containers run as PID 1, and a reboot can reuse a PID.
		if current != invalid && current.PID != os.Getpid() {
			alive, err := processAlive(current.PID)
			if err != nil {
				return nil, err
			}
			if alive {
				return &Claim{Owned: false, Current: current, file: file, self: self}, nil
			}
		}
		if err := recoverClaim(root, file, temp, current); err != nil {
			return nil, err
		}
	}
}

// recoverClaim removes a dead owner's claim. Two starts can see the same dead PID, so removal goes one at a time, by a
// recovery file, and checks the boot again so the slower start can't remove the new owner's claim.
func recoverClaim(root, file, temp string, current *Owner) error {
	recovery := filepath.Join(root, "recover-"+current.Boot+".json")
	if err := os.Link(temp, recovery); errors.Is(err, os.ErrExist) {
		// The recovery file links the recovering process's claim, so its age is that process's.
		if info, statErr := os.Stat(recovery); statErr == nil && time.Since(info.ModTime()) > recoveryTimeout {
			_ = os.Remove(recovery)
			return nil
		}
		return errors.New("another process is recovering the data folder; retry once it has")
	} else if err != nil {
		return err
	}
	if latest, err := read(file); err == nil && latest.Boot == current.Boot {
		_ = os.Remove(file)
	}
	_ = os.Remove(recovery)
	return nil
}

func writeSynced(path string, self Owner) error {
	data, err := json.Marshal(self)
	if err != nil {
		return err
	}
	handle, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) // #nosec G304 -- a fixed name and our boot
	if err != nil {
		return err
	}
	_, err = handle.Write(data)
	if err == nil {
		err = handle.Sync() // the claim must survive a crash right after it is linked
	}
	if closeErr := handle.Close(); err == nil {
		err = closeErr
	}
	return err
}
