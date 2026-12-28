package projectchat

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/link"
)

func TestPrivatePlatformSlot(t *testing.T) {
	const marker = "synthetic-bearer"
	receive := func(path string, epoch int, token string) *http.Request {
		req := httptest.NewRequest(http.MethodGet, path+"?chat=one&operation="+link.TurnOperation("turn-"+strconv.Itoa(epoch))+"&epoch="+strconv.Itoa(epoch), nil)
		req.Header.Set(generationHeader, "worker")
		if token != "" {
			req.Header.Set(platformAuthorization, "Bearer "+token)
			req.Header.Set(platformEndpoint, "http://127.0.0.1/mcp/sessions/one")
		}
		req = ReceivePlatform(req)
		if req == nil || req.Header.Get(platformAuthorization) != "" || req.Header.Get(platformEndpoint) != "" {
			t.Fatal("private headers escaped the Runner")
		}
		return req
	}
	var a, b platformSlot
	original := receive(link.TurnStartPath, 1, marker)
	if !a.bind(original) || a.current.authorization != "Bearer "+marker || b.current.authorization != "" {
		t.Fatal("wrong worker slot")
	}
	if !a.bind(receive(link.TurnObservePath, 2, "")) || a.current.authorization != "Bearer "+marker {
		t.Fatal("observation replaced the original grant")
	}
	if a.bind(receive(link.TurnStartPath, 1, "other")) {
		t.Fatal("conflicting start")
	}
	data, err := json.Marshal(a.current)
	if err != nil || string(data) != "{}" || strings.Contains(fmt.Sprintf("%v %#v", a.current, a.current), marker) {
		t.Fatal("exposed Runner authorization")
	}
	if !a.bind(receive(link.TurnStartPath, 3, "")) || a.current.authorization != "" || a.bind(original) {
		t.Fatal("stale operation restored access")
	}
	a.clear()
	if a.current != (turnAccess{}) {
		t.Fatal("worker exit retained access")
	}
}

func TestPrivatePlatformHeadersNeverReachWorker(t *testing.T) {
	seen := make(chan bool, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen <- r.Header.Get(platformAuthorization) == "" && r.Header.Get(platformEndpoint) == "" && r.Header.Get("X-Grasp-Worker") == "local"
		w.WriteHeader(204)
	}))
	defer srv.Close()
	worker := &worker{token: "local", transport: &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "tcp", srv.Listener.Addr().String())
		},
	}}
	defer worker.transport.CloseIdleConnections()
	req := httptest.NewRequest("GET", "/api/turn/start", nil)
	req.Header.Set(platformAuthorization, "Bearer fixture")
	req.Header.Set(platformEndpoint, "http://127.0.0.1/mcp/sessions/one")
	rec := httptest.NewRecorder()
	worker.serve(rec, req)
	if rec.Code != 204 || !<-seen {
		t.Fatal("platform material reached Worker")
	}
}
