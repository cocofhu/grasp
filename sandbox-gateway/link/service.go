package link

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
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

var ErrService = errors.New("runtime service unavailable")

func (r *Registry) Request(ctx context.Context, instance string, t Target) (net.Conn, error) {
	if !t.Valid() {
		return nil, ErrService
	}
	c, err := r.Open(ctx, instance)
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
	packet := []byte{byte(t.Service), 0, 0}
	binary.BigEndian.PutUint16(packet[1:], t.Port)
	if _, err = c.Write(packet); err != nil {
		return nil, err
	}
	if _, err = io.ReadFull(c, packet[:1]); err != nil {
		return nil, err
	}
	if packet[0] != 1 {
		return nil, ErrService
	}
	if !stop() {
		return nil, ctx.Err()
	}
	_ = c.SetDeadline(time.Time{})
	ok = true
	return c, nil
}

// ServeService hands a single named stream to the local service. Its caller
// owns the stream and closes it when this function returns.
func ServeService(c net.Conn, open func(Target) (func(net.Conn), func(), error)) error {
	_ = c.SetDeadline(time.Now().Add(30 * time.Second))
	var packet [3]byte
	if _, err := io.ReadFull(c, packet[:]); err != nil {
		return err
	}
	t := Target{Service: Service(packet[0]), Port: binary.BigEndian.Uint16(packet[1:])}
	if !t.Valid() {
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
