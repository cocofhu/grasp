package link

import (
	"context"
	"crypto/rand"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

// A redirect or a generic proxy error carries no evidence of non-dispatch.
func TestForwardRequiresExplicitRelocation(t *testing.T) {
	for _, status := range []int{307, 409, 503, 502} {
		var calls atomic.Int32
		peer := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			w.Header().Set("Location", "/unexpected")
			w.WriteHeader(status)
		}))
		req := OpenRequest{Target: Target{Service: Activity}, Operation: rand.Text(), Connection: rand.Text()}
		_, err := DialForward(t.Context(), peer.Client().Transport.(*http.Transport), peer.URL+ForwardSuffix, "key", "binding", req, "pool", "holder")
		peer.Close()
		if !errors.Is(err, ErrOutcomeUnknown) || calls.Load() != 1 {
			t.Fatalf("status=%d attempts=%d err=%v", status, calls.Load(), err)
		}
	}
}

func TestRecheckLeaseAfterOpen(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	r := new(Registry)
	defer r.Close()
	var armed atomic.Bool
	var checks atomic.Int32
	s := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		servePeer(r, w, req, "guest", func(context.Context) bool {
			return !armed.Load() || checks.Add(1) == 1
		})
	}))
	defer s.Close()
	a := Agent{Generation: "launch", Pool: "pool", Instance: "one", Key: rand.Text() + rand.Text(), RootCA: testCA(s)}
	go func() { _ = a.Run(ctx, "wss"+s.URL[5:]+RegistrationPath, echo, nil) }()
	until(t, func() bool { return r.Connected("guest") })
	req := OpenRequest{Target: Target{Service: Activity}, Operation: rand.Text(), Connection: r.Generation(ctx, "guest")}
	stale := req
	stale.Connection = rand.Text()
	if _, err := r.Request(ctx, "guest", stale); !errors.Is(err, ErrRelocate) {
		t.Fatal("wrong local generation", err)
	}
	armed.Store(true)
	if _, err := r.Request(ctx, "guest", req); !errors.Is(err, ErrRelocate) || checks.Load() != 2 {
		t.Fatal("ownership lost while opening the stream", err, checks.Load())
	}
}
