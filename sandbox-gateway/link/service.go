package link

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"regexp"
	"time"
)

// Service is a closed set of operations. Only Application accepts an argument,
// a registered local application port. Paths and remote hosts never cross the link.
type Service uint8

const (
	Session Service = iota + 1
	IDE
	SSH
	Browser
	Desktop
	Activity
	Application
)

// Activity replies are one byte. Preserve the original idle and busy values
// so a legacy runtime still blocks release when its activity is ambiguous.
const (
	ActivityIdle byte = iota
	ActivityModel
	ActivityBackground
	ActivityUnknown
)

type Target struct {
	Service Service
	Port    uint16
}

func (t Target) Valid() bool {
	if t.Service == Application {
		switch t.Port {
		case 0, 22, 5900, 6080, 8744, 8765, 9222, 9223, 17980:
			return false
		}
		return t.Port < 6090 || t.Port > 6099
	}
	return t.Service >= Session && t.Service <= Activity && t.Port == 0
}

var (
	ErrService        = errors.New("runtime service unavailable")
	ErrRelocate       = errors.New("runner route changed before dispatch")
	ErrOutcomeUnknown = errors.New("runner service outcome unknown")
	validID           = regexp.MustCompile("^[A-Z2-7]{26,64}$").MatchString
)

// OpenRequest carries the same operation from Server to Runner. Connection
// identifies one WSS, even when the launch binding survives a reconnect.
type OpenRequest struct {
	Target
	Operation, Connection string
}

func (t OpenRequest) valid() bool {
	return t.Valid() && validID(t.Operation) && validID(t.Connection)
}

func (t OpenRequest) packet() []byte {
	p := []byte{byte(t.Service), 0, 0, byte(len(t.Operation)), byte(len(t.Connection))}
	binary.BigEndian.PutUint16(p[1:], t.Port)
	p = append(p, t.Operation...)
	return append(p, t.Connection...)
}

func (r *Registry) Request(ctx context.Context, binding string, t OpenRequest) (net.Conn, error) {
	if !t.valid() {
		return nil, ErrService
	}
	c, err := r.open(ctx, binding, t.Connection)
	if err != nil {
		return nil, err
	}
	ok := false
	defer func() {
		if !ok {
			_ = c.Close()
		}
	}()
	limit := time.Now().Add(30 * time.Second)
	if d, yes := ctx.Deadline(); yes && d.Before(limit) {
		limit = d
	}
	_ = c.SetDeadline(limit)
	stop := context.AfterFunc(ctx, func() { _ = c.Close() })
	defer stop()
	// From the first attempted write, a lost acknowledgement cannot prove
	// that the Runner did not start the service.
	if _, err = c.Write(t.packet()); err != nil {
		return nil, ErrOutcomeUnknown
	}
	var ack [1]byte
	if _, err = io.ReadFull(c, ack[:]); err != nil {
		return nil, ErrOutcomeUnknown
	}
	if ack[0] == 0 {
		return nil, ErrService
	}
	if ack[0] != 1 || !stop() {
		return nil, ErrOutcomeUnknown
	}
	_ = c.SetDeadline(time.Time{})
	ok = true
	if t.Service == Session {
		return &sessionStream{Stream: c, registry: r, binding: binding, generation: t.Connection}, nil
	}
	return c, nil
}

// ServeService hands a single named stream to the local service. Its caller
// owns the stream and closes it when this function returns.
func ServeService(c net.Conn, open func(OpenRequest) (func(net.Conn), func(), error)) error {
	_ = c.SetDeadline(time.Now().Add(30 * time.Second))
	var packet [5]byte
	if _, err := io.ReadFull(c, packet[:]); err != nil {
		return err
	}
	n := int(packet[3])
	ids := make([]byte, n+int(packet[4]))
	if _, err := io.ReadFull(c, ids); err != nil {
		return err
	}
	t := OpenRequest{
		Target:    Target{Service: Service(packet[0]), Port: binary.BigEndian.Uint16(packet[1:])},
		Operation: string(ids[:n]), Connection: string(ids[n:]),
	}
	if !t.valid() {
		return ErrService
	}
	handler, cleanup, err := open(t)
	if err != nil {
		_, _ = c.Write([]byte{0})
		return err
	}
	if cleanup != nil {
		defer cleanup()
	}
	if _, err = c.Write([]byte{1}); err != nil {
		return err
	}
	_ = c.SetDeadline(time.Time{})
	handler(c)
	return nil
}

// Relay preserves half-close in both directions. The caller owns both sockets.
func Relay(ctx context.Context, a, b net.Conn) {
	done := make(chan error, 2)
	copyOne := func(dst, src net.Conn) {
		_, err := io.Copy(dst, src)
		if err == nil {
			if w, ok := dst.(interface{ CloseWrite() error }); ok {
				err = w.CloseWrite()
			} else {
				err = net.ErrClosed
			}
		}
		done <- err
	}
	go copyOne(a, b)
	go copyOne(b, a)
	interrupt := func() { _ = a.Close(); _ = b.Close() }
	stop := context.AfterFunc(ctx, interrupt)
	defer stop()
	if err := <-done; err != nil {
		interrupt()
	}
	<-done
}
