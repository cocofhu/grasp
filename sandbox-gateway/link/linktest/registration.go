// Package linktest hosts isolated Runner transports for non-Gateway fixtures.
package linktest

import (
	"context"
	"crypto/rand"
	"net"
	"net/http"

	"github.com/cocofhu/grasp/link"
)

// Register serves one test peer. The fixture is the sole owner of its slot.
func Register(reg *link.Registry, w http.ResponseWriter, req *http.Request, key string) {
	conn := link.Accept(w, req)
	if conn == nil {
		return
	}
	defer conn.Close()
	if !reg.Install(key, conn, rand.Text(), func(ctx context.Context) bool { return ctx.Err() == nil }) {
		return
	}
	defer reg.Remove(key, conn)
	select {
	case <-conn.Done():
	case <-req.Context().Done():
	}
}

func Request(ctx context.Context, r *link.Registry, key string, t link.Target) (net.Conn, error) {
	return r.Request(ctx, key, link.OpenRequest{Target: t, Operation: rand.Text(), Connection: r.Generation(ctx, key)})
}
