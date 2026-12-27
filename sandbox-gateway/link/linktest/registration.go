// Package linktest hosts isolated Runner transports for non-Gateway fixtures.
package linktest

import (
	"context"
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
	if !reg.Install(key, conn, func(ctx context.Context) bool { return ctx.Err() == nil }) {
		return
	}
	defer reg.Remove(key, conn)
	select {
	case <-conn.Done():
	case <-req.Context().Done():
	}
}
