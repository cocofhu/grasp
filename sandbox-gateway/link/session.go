package link

import (
	"context"

	"github.com/libp2p/go-yamux/v5"
)

// A session can carry many commands long after the service handshake.
// Check the original registration at the holder on each write to the Runner.
// Reads and half-closes remain available for work already admitted.
type sessionStream struct {
	*yamux.Stream
	registry            *Registry
	binding, generation string
}

func (s *sessionStream) Write(p []byte) (int, error) {
	// The opening request may have ended. The lease check has its own timeout.
	if s.registry.Generation(context.Background(), s.binding) != s.generation {
		// Dispatch has already happened. Never redirect or replay this stream.
		return 0, ErrOffline
	}
	return s.Stream.Write(p)
}
