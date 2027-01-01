package link

import (
	"crypto/rand"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestStreamCorrelation(t *testing.T) {
	const id = "78ef3774-2b12-4670-b405-4491ceab32d3"
	var calls atomic.Int32
	peer := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Header.Get(RequestIDHeader) != id {
			t.Errorf("missing request ID on %s", r.URL.Path)
		}
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	ctx := WithRequestID(t.Context(), id)
	tr := peer.Client().Transport.(*http.Transport)
	req := OpenRequest{Target: Target{Service: Activity}, Operation: rand.Text(), Connection: rand.Text()}
	_, _ = DialService(ctx, tr, peer.URL+StreamSuffix, "key", "binding", req.Target)
	_, _ = DialForward(ctx, tr, peer.URL+ForwardSuffix, "key", "binding", req, "pool", "holder")
	peer.Close()
	if calls.Load() != 2 {
		t.Fatalf("expected both direct and forwarded calls, got %d", calls.Load())
	}
}
