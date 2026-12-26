package gateway

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestPrepareFileStopUsesCurrentBoundRunnerCapabilities(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/capabilities":
			if r.Header.Get("Authorization") == "Bearer owner" {
				_, _ = io.WriteString(w, `{"driver":"docker","capabilities":{"guardedFileStop":true}}`)
				return
			}
			_, _ = io.WriteString(w, `{"driver":"docker"}`)
		case "/api/v1/sandboxes/missing/prepare-stop":
			http.NotFound(w, r)
		default:
			t.Errorf("unexpected request %s", r.URL.Path)
			http.Error(w, "unexpected request", http.StatusBadRequest)
		}
	}))
	defer server.Close()
	g := fixtureRunnerClient(server.URL, "default")
	g.runners["owner"] = NewRunnerClient("owner", "owner", server.URL, http.DefaultTransport, &fixtureServices{})
	defer func() { _ = g.Close() }()
	m := &Manager{gw: g}
	if _, err := m.PrepareFileStop(t.Context(), localID("exists")); !errors.Is(err, ErrFileStopUnsupported) {
		t.Fatalf("missing capability must prevent preparation: %v", err)
	}
	if _, err := m.PrepareFileStop(t.Context(), qualifiedGatewayID("owner", "missing")); !GatewayRecordMissing(err) {
		t.Fatalf("missing sandbox mistaken for unsupported capability: %v", err)
	}
}
