package spaces

import (
	"bytes"
	"errors"
	"testing"
)

// FuzzReadFrame holds the binary lane's reader to its frame for whatever a member sends: it never panics, refuses what
// isn't a frame or is over the limit, and the messages it reads, written again, read as the same messages.
func FuzzReadFrame(f *testing.F) {
	one := appendMessage([]byte{0}, 16, peerAll, []byte("hello"), false)
	f.Add(one, 64)
	f.Add(appendMessage(appendMessage([]byte{0}, 3, peerLeader, nil, true), 0, 7, bytes.Repeat([]byte{9}, 200), false), 256)
	f.Add(appendMessage([]byte{0}, 1, peerRules, bytes.Repeat([]byte{1}, 130), true), 100)
	f.Add([]byte{0, 1, 2, 0x80, 0x80, 0x80, 0x80, 0x80, 0x80, 1}, 1<<20)
	f.Add([]byte{1, 0, 0, 0}, 16)
	f.Add([]byte{0, 0, 0}, -1)
	f.Fuzz(func(t *testing.T, frame []byte, limit int) {
		messages, err := readFrame(frame, limit)
		if err != nil {
			if !errors.Is(err, errFrame) && !errors.Is(err, ErrTooBig) {
				t.Fatalf("an error of its own: %v", err)
			}
			return
		}
		again := []byte{0}
		for _, m := range messages {
			if len(m.payload) > limit {
				t.Fatalf("a message of %d bytes, over the limit of %d", len(m.payload), limit)
			}
			again = appendMessage(again, m.channel, m.peer, m.payload, m.unreliable)
		}
		back, err := readFrame(again, limit)
		if err != nil || len(back) != len(messages) {
			t.Fatalf("%x, written again as %x, reads as %d messages (%v)", frame, again, len(back), err)
		}
		for i, m := range back {
			was := messages[i]
			if m.channel != was.channel || m.peer != was.peer || m.unreliable != was.unreliable || !bytes.Equal(m.payload, was.payload) {
				t.Fatalf("message %d of %x reads back as another", i, frame)
			}
		}
	})
}
