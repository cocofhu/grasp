package link

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"math"
	"net"
	"testing"
)

const (
	sessionUpgrade = "GET /ws HTTP/1.1\r\nHost: worker\r\nConnection: Upgrade\r\nUpgrade: websocket\r\n\r\n"
	sessionGet     = "GET /api/events HTTP/1.1\r\nHost: worker\r\n\r\n"
	sessionCommand = "POST /api/model HTTP/1.1\r\nHost: worker\r\nContent-Length: 2\r\n\r\n{}"
)

// Client frames use a fixed synthetic mask. The holder must preserve it.
func clientFrame(op byte, n int) []byte {
	p := []byte{op}
	switch {
	case n < 126:
		p = append(p, 0x80|byte(n))
	case n < 65536:
		p = binary.BigEndian.AppendUint16(append(p, 0xfe), uint16(n))
	default:
		p = binary.BigEndian.AppendUint64(append(p, 0xff), uint64(n))
	}
	p = append(p, 1, 2, 3, 4)
	return append(p, bytes.Repeat([]byte{'x'}, n)...)
}

type sessionSink struct {
	net.Conn
	buf                bytes.Buffer
	resets, halfCloses int
}

func (c *sessionSink) Write(p []byte) (int, error) { return c.buf.Write(p) }
func (c *sessionSink) Read([]byte) (int, error)    { return 0, io.EOF }
func (c *sessionSink) Close() error                { return nil }

func (c *sessionSink) CloseWrite() error {
	c.halfCloses++
	return nil
}

func (c *sessionSink) Reset() error {
	c.resets++
	return nil
}

func TestSessionAdmissionCounts(t *testing.T) {
	const chunked = "PUT /api/chat-bindings/one HTTP/1.1\r\nHost: worker\r\nTransfer-Encoding: chunked\r\n\r\n3\r\none\r\n2\r\n{}\r\n0\r\n\r\n"
	for _, tc := range []struct {
		name   string
		wire   []byte
		checks int
	}{
		{"read only", []byte(sessionGet + sessionGet), 0},
		{"keep alive", []byte(sessionCommand + sessionGet + sessionCommand), 2},
		{"chunked body", []byte(chunked + sessionCommand), 2},
		{"control frames", bytes.Join([][]byte{[]byte(sessionUpgrade), clientFrame(0x89, 2), clientFrame(0x8a, 0), clientFrame(0x88, 0)}, nil), 1},
		{"fragmented", bytes.Join([][]byte{[]byte(sessionUpgrade), clientFrame(1, 130), clientFrame(0x89, 0), clientFrame(0x80, 2)}, nil), 2},
		{"coalesced", bytes.Join([][]byte{[]byte(sessionUpgrade), clientFrame(0x81, 0), clientFrame(0x82, 2)}, nil), 3},
		{"large message", append([]byte(sessionUpgrade), clientFrame(0x81, 1<<17)...), 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, size := range []int{1, 13, len(tc.wire)} {
				var checks int
				dst := new(sessionSink)
				stream := &sessionStream{sessionConn: dst, current: func() bool { checks++; return true }}
				for p := tc.wire; len(p) != 0; {
					want := min(len(p), size)
					n, err := stream.Write(p[:want])
					if err != nil || n != want {
						t.Fatalf("chunk size %d: wrote %d: %v", size, n, err)
					}
					p = p[n:]
				}
				if !bytes.Equal(dst.buf.Bytes(), tc.wire) || checks != tc.checks {
					t.Fatalf("chunk size %d: forwarded %d/%d, checks %d, want %d", size, dst.buf.Len(), len(tc.wire), checks, tc.checks)
				}
			}
		})
	}
}

func TestSessionLargeRemainingAcrossSmallSlices(t *testing.T) {
	// A maximum-length client frame also has four mask bytes to consume.
	want := uint64(math.MaxInt64) + 4
	s := sessionInput{phase: webSocketFrames, remaining: want, finalData: true}
	for _, p := range [][]byte{{1, 2}, {3, 4, 5}} {
		n, admit, err := s.next(p)
		want -= uint64(len(p))
		if err != nil || n != len(p) || admit || s.remaining != want || !s.finalData {
			t.Fatalf("consumed %d/%d, remaining %d (want %d), admit=%v, finalData=%v: %v", n, len(p), s.remaining, want, admit, s.finalData, err)
		}
	}
}

func TestSessionHandoffDuringMessage(t *testing.T) {
	dst := new(sessionSink)
	current := true
	s := &sessionStream{sessionConn: dst, current: func() bool { return current }}
	frame := clientFrame(0x81, 1024)
	if _, err := s.Write(append([]byte(sessionUpgrade), frame[:len(frame)-1]...)); err != nil {
		t.Fatal(err)
	}
	current = false
	if n, err := s.Write(frame[len(frame)-1:]); n != 0 || !errors.Is(err, ErrOffline) {
		t.Fatal("completed stale command", n, err)
	}
	if dst.buf.Len() != len(sessionUpgrade)+len(frame)-1 {
		t.Fatal("stale bytes forwarded")
	}
}

func TestSessionChecksEachCoalescedCommand(t *testing.T) {
	dst := new(sessionSink)
	checks := 0
	s := &sessionStream{sessionConn: dst, current: func() bool { checks++; return checks < 3 }}
	first := sessionUpgrade + sessionMessage(`{"op":"chat"}`)
	wire := first + sessionMessage(`{"op":"steer"}`)
	if n, err := io.WriteString(s, wire); n != len(first) || !errors.Is(err, ErrOffline) {
		t.Fatalf("first command wrote %d bytes, want %d: %v", n, len(first), err)
	}
	if _, err := s.Write(clientFrame(0x81, 8)); !errors.Is(err, ErrOffline) || checks != 3 || dst.buf.String() != first {
		t.Fatal("retired stream resumed or replayed a command")
	}
}

func TestSessionRejectsInvalidFraming(t *testing.T) {
	for _, wire := range []string{
		"invalid HTTP\r\n\r\n",
		"GET /ws HTTP/1.1\r\nHost: worker\r\n\r\n",
		"POST /api/model HTTP/1.1\r\nTransfer-Encoding: chunked\r\n\r\nx\r\n",
		sessionUpgrade + "\x81\x01x",
	} {
		s := &sessionStream{sessionConn: new(sessionSink), current: func() bool { return true }}
		if _, err := io.WriteString(s, wire); !errors.Is(err, ErrService) {
			t.Fatalf("invalid framing: %v", err)
		}
	}
}

func BenchmarkSessionAdmission(b *testing.B) {
	for _, tc := range []struct {
		name string
		data []byte
	}{
		{"ping", clientFrame(0x89, 8)},
		{"message", clientFrame(0x81, 256)},
		{"large", clientFrame(0x82, 1<<20)},
	} {
		b.Run(tc.name, func(b *testing.B) {
			b.Run("direct", func(b *testing.B) { benchmarkSessionWrites(b, tc.data, false) })
			b.Run("guarded", func(b *testing.B) { benchmarkSessionWrites(b, tc.data, true) })
		})
	}
}

func benchmarkSessionWrites(b *testing.B, data []byte, guarded bool) {
	dst := new(sessionSink)
	dst.buf.Grow(32 << 10)
	checks := 0
	var writer io.Writer = dst
	if guarded {
		writer = &sessionStream{sessionConn: dst, current: func() bool { checks++; return true }}
		if _, err := io.WriteString(writer, sessionUpgrade); err != nil {
			b.Fatal(err)
		}
		checks = 0
	}
	b.SetBytes(int64(len(data)))
	b.ReportAllocs()
	for b.Loop() {
		for p := data; len(p) != 0; {
			dst.buf.Reset()
			n, err := writer.Write(p[:min(len(p), 32<<10)])
			if err != nil {
				b.Fatal(err)
			}
			p = p[n:]
		}
	}
	b.ReportMetric(float64(checks)/float64(b.N), "checks/op")
}
