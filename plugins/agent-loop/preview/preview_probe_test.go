package preview

import (
	"context"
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

	if !probePreviewHTTP(context.Background(), injector.URL) {
		t.Fatal("app redirecting / to an external login must stay healthy")
	}
}
