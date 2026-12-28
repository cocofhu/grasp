package link

import (
	"context"
	"io"
	"net"
	"sync"
)

type sessionConn interface {
	net.Conn
	CloseWrite() error
	// A reset must reach the stream even when Write is waiting for window space.
	Reset() error
}

// Only the holder checks session input. Responses and half-closes do not
// require ownership, and an admitted operation can outlive its observer.
type sessionStream struct {
	sessionConn
	current func() bool

	mu    sync.Mutex
	input sessionInput
	err   error
}

func (r *Registry) guardSession(c sessionConn, binding, generation string) net.Conn {
	return &sessionStream{sessionConn: c, current: func() bool {
		// The opening request may have ended. The lease has its own timeout.
		return r.Generation(context.Background(), binding) == generation
	}}
}

func (s *sessionStream) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	written := 0
	for len(p) > 0 && s.err == nil {
		n, check, err := s.input.next(p)
		if err != nil {
			s.err = err
			break
		}
		if check && !s.current() {
			// Never redirect or replay an already dispatched stream.
			s.err = ErrOffline
			break
		}
		sent, err := s.sessionConn.Write(p[:n])
		written += sent
		p = p[sent:]
		s.err = err
		if sent != n && err == nil {
			s.err = io.ErrShortWrite
		}
	}
	return written, s.err
}
