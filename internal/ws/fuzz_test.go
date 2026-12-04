package ws

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"net"
	"testing"
	"time"
	"unicode/utf8"
)

// stream is a connection whose peer has sent what it holds; what this side writes goes to written.
type stream struct {
	in      *bytes.Reader
	written bytes.Buffer
}

func (s *stream) Read(p []byte) (int, error)       { return s.in.Read(p) }
func (s *stream) Write(p []byte) (int, error)      { return s.written.Write(p) }
func (s *stream) Close() error                     { return nil }
func (s *stream) LocalAddr() net.Addr              { return &net.TCPAddr{} }
func (s *stream) RemoteAddr() net.Addr             { return &net.TCPAddr{} }
func (s *stream) SetDeadline(time.Time) error      { return nil }
func (s *stream) SetReadDeadline(time.Time) error  { return nil }
func (s *stream) SetWriteDeadline(time.Time) error { return nil }

// reading is a connection that reads data as its peer's frames.
func reading(data []byte, limit int64, client bool) *Conn {
	s := &stream{in: bytes.NewReader(data)}
	return newConn(s, bufio.NewReader(s), limit, "", client)
}

// frame is one frame as a client sends it (masked) or a server does (not).
func frame(fin bool, opcode byte, payload []byte, masked bool) []byte {
	head := []byte{opcode, 0}
	if fin {
		head[0] |= 0x80
	}
	switch n := len(payload); {
	case n < 126:
		head[1] = byte(n)
	case n <= 0xFFFF:
		head[1] = 126
		head = binary.BigEndian.AppendUint16(head, uint16(n))
	default:
		head[1] = 127
		head = binary.BigEndian.AppendUint64(head, uint64(n))
	}
	if !masked {
		return append(head, payload...)
	}
	head[1] |= 0x80
	key := []byte{1, 2, 3, 4}
	head = append(head, key...)
	for i, b := range payload {
		head = append(head, b^key[i%4])
	}
	return head
}

// FuzzRead holds the frame reader to RFC 6455 for whatever a peer sends: it never panics, returns only whole text or
// binary messages within the read limit, text only as UTF-8, and ends with an error once the stream does.
func FuzzRead(f *testing.F) {
	for _, client := range []bool{false, true} {
		masked := !client
		f.Add(frame(true, opText, []byte("hello"), masked), client)
		f.Add(append(frame(false, opText, []byte("hel"), masked), frame(true, opContinuation, []byte("lo"), masked)...), client)
		f.Add(append(frame(true, opPing, []byte("ping"), masked), frame(true, opBinary, []byte{0, 1, 2}, masked)...), client)
		f.Add(frame(true, opClose, binary.BigEndian.AppendUint16(nil, CloseNormal), masked), client)
		f.Add(frame(true, opBinary, bytes.Repeat([]byte{7}, 300), masked), client)
		f.Add(frame(true, opText, []byte{0xff, 0xfe}, masked), client)
		f.Add(frame(true, opText, []byte("unmasked or masked the wrong way"), !masked), client)
		f.Add([]byte{0x81, 0xff, 0, 0, 0, 0, 0xff, 0xff, 0xff, 0xff}, client)
	}
	const limit = 256
	f.Fuzz(func(t *testing.T, data []byte, client bool) {
		conn := reading(data, limit, client)
		for range len(data) + 1 { // each message takes at least one byte of the stream
			kind, message, err := conn.Read(context.Background())
			if err != nil {
				return
			}
			if kind != opText && kind != Binary {
				t.Fatalf("a message of kind %d", kind)
			}
			if len(message) > limit {
				t.Fatalf("a message of %d bytes, over the limit of %d", len(message), limit)
			}
			if kind == opText && !utf8.Valid(message) {
				t.Fatalf("a text message that isn't UTF-8: %q", message)
			}
		}
		t.Fatal("the stream ended, and Read did not say so")
	})
}

// FuzzBothWays holds the writer and the reader to each other: what one side writes, the other reads as it was sent.
func FuzzBothWays(f *testing.F) {
	f.Add([]byte("hello"), false, false)
	f.Add([]byte{}, true, true)
	f.Add(bytes.Repeat([]byte("x"), 70_000), true, false)
	f.Fuzz(func(t *testing.T, payload []byte, binaryMessage, fromClient bool) {
		if !binaryMessage && !utf8.Valid(payload) {
			return // a text message is UTF-8 by its contract
		}
		out := &stream{in: bytes.NewReader(nil)}
		sender := newConn(out, bufio.NewReader(out), 1<<20, "", fromClient)
		write := sender.Write
		if binaryMessage {
			write = sender.WriteBinary
		}
		if err := write(payload, time.Now().Add(time.Second)); err != nil {
			t.Fatal(err)
		}
		kind, message, err := reading(out.written.Bytes(), 1<<20, !fromClient).Read(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		want := byte(opText)
		if binaryMessage {
			want = Binary
		}
		if kind != want {
			t.Fatalf("read a message of kind %d, sent one of kind %d", kind, want)
		}
		if !bytes.Equal(message, payload) {
			t.Fatalf("read %d bytes, sent %d", len(message), len(payload))
		}
	})
}
