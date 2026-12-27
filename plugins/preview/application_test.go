package preview

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	previewtypes "github.com/cocofhu/grasp/plugins/mcp/api/preview"
)

func TestPreviewRechecksRegistrationAtDial(t *testing.T) {
	svc, rt := newRegistration(t)
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		hits.Add(1)
	}))
	t.Cleanup(srv.Close)
	rt.up = srv.Listener.Addr().String()
	save := func() previewtypes.PreviewPort {
		t.Helper()
		if err := svc.ReplacePreview(t.Context(), previewtypes.PreviewPort{
			SessionID: "chat", SandboxName: rt.name, Port: 5173, Healthy: true,
		}); err != nil {
			t.Fatal(err)
		}
		return activePreviewOrFail(t, svc, "chat")
	}
	rec := save()
	assertDenied := func(rec previewtypes.PreviewPort) {
		t.Helper()
		before := hits.Load()
		if app, ok := svc.ProbeRegisteredPort(t.Context(), rec); ok || app != nil || hits.Load() != before {
			t.Fatalf("unexpected stream for %+v", rec)
		}
	}
	for _, change := range []func(*previewtypes.PreviewPort){
		func(r *previewtypes.PreviewPort) { r.SessionID = "sibling" },
		func(r *previewtypes.PreviewPort) { r.SandboxName = "other" },
		func(r *previewtypes.PreviewPort) { r.Port = 5174 },
		func(r *previewtypes.PreviewPort) { r.Kind = previewtypes.PreviewPortKindURL; r.URL = srv.URL },
	} {
		other := rec
		change(&other)
		assertDenied(other)
	}
	for i := range 2 {
		app, ok := svc.ProbeRegisteredPort(t.Context(), rec)
		if !ok || app == nil || hits.Load() != int32(i+1) {
			t.Fatal("expected a single probe", hits.Load())
		}
		old := rec
		if i == 0 {
			rec = save()
		} else {
			rt.name = "replacement"
		}
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, app.Target().String(), nil)
		if err != nil {
			t.Fatal(err)
		}
		if resp, err := app.RoundTrip(req); err == nil {
			_ = resp.Body.Close()
			t.Fatal("retired preview opened after probe")
		}
		assertDenied(old)
	}
	if hits.Load() != 2 {
		t.Fatalf("stale requests reached the app: %d", hits.Load())
	}
}

func TestPreviewApplicationDialCancellation(t *testing.T) {
	started, stopped := make(chan struct{}), make(chan struct{})
	app := application{host: "127.0.0.1:5173", dial: func(ctx context.Context) (net.Conn, error) {
		close(started)
		<-ctx.Done()
		close(stopped)
		return nil, ctx.Err()
	}}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, app.Target().String(), nil)
	if err != nil {
		t.Fatal(err)
	}
	wrong := req.Clone(ctx)
	wrong.URL.Host = "127.0.0.1:5174"
	if resp, err := app.RoundTrip(wrong); err == nil {
		_ = resp.Body.Close()
		t.Fatal("different port accepted")
	}
	done := make(chan error, 1)
	go func() {
		resp, err := app.RoundTrip(req)
		if resp != nil {
			_ = resp.Body.Close()
		}
		done <- err
	}()
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("missing dial")
	}
	cancel()
	select {
	case <-stopped:
	case <-time.After(3 * time.Second):
		t.Fatal("request cancellation left a pending dial")
	}
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("request error: %v", err)
	}
}
