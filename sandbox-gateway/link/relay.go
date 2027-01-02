package link

import (
	"context"
	"io"
	"net"
)

// Relay drains both directions on clean EOF. The caller owns both endpoints.
// A copy failure or cancellation interrupts this pair and waits for both copies.
func Relay(ctx context.Context, a, b net.Conn) {
	_ = relay(ctx, a, b)
}

func relay(ctx context.Context, a, b net.Conn) error {
	if ctx.Err() != nil {
		abortRelay(a, b)
		return ctx.Err()
	}
	done := make(chan error, 2)
	go func() { done <- copyHalf(a, b) }()
	go func() { done <- copyHalf(b, a) }()

	var err error
	pending := 2
	for pending > 0 {
		select {
		case err = <-done:
			pending--
			if err == nil {
				continue
			}
		case <-ctx.Done():
			err = ctx.Err()
		}

		abortRelay(a, b)
		for range pending {
			<-done
		}
		return err
	}
	return nil
}

func copyHalf(dst, src net.Conn) error {
	if _, err := io.Copy(dst, src); err != nil {
		return err
	}
	if w, ok := dst.(interface{ CloseWrite() error }); ok {
		return w.CloseWrite()
	}
	return net.ErrClosed
}

func abortRelay(a, b net.Conn) {
	// A yamux Close sends FIN and retires local state. Reset first to wake
	// a peer blocked on window credit, even if it has already seen FIN.
	for _, c := range []net.Conn{a, b} {
		if stream, ok := c.(interface{ Reset() error }); ok {
			_ = stream.Reset()
		}
	}
	_ = a.Close()
	_ = b.Close()
}
