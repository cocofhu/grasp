package preview

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestProbePreviewHTTPJudgesFirstHopOnly(t *testing.T) {
	login := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("identity provider"))
	}))
	t.Cleanup(login.Close)
	injector := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, login.URL+"/authorize", http.StatusFound)
	}))
	t.Cleanup(injector.Close)

	app := application{host: "127.0.0.1:5173", dial: func(ctx context.Context) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "tcp", injector.Listener.Addr().String())
	}}
	if !probePreviewHTTP(context.Background(), app) {
		t.Fatal("app redirecting / to an external login must stay healthy")
	}
}
