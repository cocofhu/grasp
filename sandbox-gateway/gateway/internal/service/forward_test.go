package service

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/cocofhu/grasp/link"
)

func holderListener(t *testing.T, svc *SandboxService, agent link.Agent) (*httptest.Server, <-chan *http.Request) {
	t.Helper()
	requests := make(chan *http.Request, 4)
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/sandboxes/"+agent.Instance+link.ForwardSuffix || r.Header.Get("Authorization") != "Bearer "+svc.cfg.Pool.Secret {
			t.Error("unexpected peer endpoint or authorization")
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		requests <- r.Clone(context.Background())
		svc.ServeForward(w, r, agent.Instance)
	}))
	t.Cleanup(srv.Close)
	return srv, requests
}

// A is still physically connected after B takes ownership. It must reject
// a delayed forward for the old generation and send fresh work only to B.
func TestRunnerLiveHandoffForward(t *testing.T) {
	a, drv := sharedService(t)
	b := New(drv, replicaStore(t), a.cfg)
	sb, err := a.Create(t.Context(), CreateRequest{})
	if err != nil {
		t.Fatal(err)
	}
	waitSvcRunning(t, a, sb.ID)
	agent := runnerIdentity(drv.LastCreate().Env)
	first, atA := holderListener(t, a, agent)
	second, atB := holderListener(t, b, agent)
	for svc, name := range map[*SandboxService]string{a: "a", b: "b"} {
		if err := svc.store.RunnerRoutes().ConfigureReplicas(name, "a="+first.URL+",b="+second.URL); err != nil {
			t.Fatal(err)
		}
	}
	a.cfg.PeerTransport = second.Client().Transport.(*http.Transport)
	b.cfg.PeerTransport = first.Client().Transport.(*http.Transport)
	probeA, probeB := activityProbe(t, a, agent), activityProbe(t, b, agent)
	_, exitedA := connectRunner(t, a.RegisterRunner, agent, 'A')
	awaitActivity(t, probeA, 'A')
	if !b.RunnerOnline(t.Context(), agent.Instance, agent.Binding()) || probeB() != 'A' || len(atA) != 1 {
		t.Fatal("B did not reach A")
	}
	old := <-atA
	stopB, _ := connectRunner(t, b.RegisterRunner, agent, 'B')
	// Do not send a fresh probe via B until the new registration has
	// actually published its WSS. Prior to that point A is a valid owner.
	waitNewConnection(t, b, agent.Binding(), "")
	if probeB() != 'B' {
		t.Fatal("B failed to use its own transport")
	}
	select {
	case <-exitedA:
		t.Fatal("previous connection exited before the handoff")
	default:
	}
	checkDelayedForward(t, a, agent, old)
	if probeA() != 'B' || len(atA) != 0 || len(atB) != 1 {
		t.Fatal("A reused its old socket or followed a delayed forward")
	}
	current := <-atB
	if old.Header.Get(link.BindingHeader) != current.Header.Get(link.BindingHeader) || old.Header.Get(link.ConnectionHeader) == current.Header.Get(link.ConnectionHeader) {
		t.Fatal("handoff changed the launch or retained the old connection")
	}
	stopB()
	if probeA() != 0 || a.RunnerOnline(t.Context(), agent.Instance, agent.Binding()) {
		t.Fatal("lost route fell back to the old transport")
	}
}

func checkDelayedForward(t *testing.T, s *SandboxService, agent link.Agent, old *http.Request) {
	t.Helper()
	w := httptest.NewRecorder()
	s.ServeForward(w, old, agent.Instance)
	if w.Code != 409 || w.Header().Get("Grasp-Result") != "relocate" {
		t.Fatal("old connection accepted", w.Code)
	}
	w = httptest.NewRecorder()
	s.ServeStream(w, old, agent.Instance)
	if w.Code != 400 {
		t.Fatal("forward accepted at ingress", w.Code)
	}
	wrong := old.Clone(t.Context())
	wrong.Header.Set(link.PoolHeader, "different")
	w = httptest.NewRecorder()
	s.ServeForward(w, wrong, agent.Instance)
	if w.Code != 409 {
		t.Fatal("wrong pool admitted", w.Code)
	}
	wrong.Header.Del(link.OwnerHeader)
	w = httptest.NewRecorder()
	s.ServeForward(w, wrong, agent.Instance)
	if w.Code != 400 {
		t.Fatal("incomplete forward admitted", w.Code)
	}
}

func waitNewConnection(t *testing.T, s *SandboxService, binding, previous string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		current := s.runners.Generation(t.Context(), binding)
		if current != "" && current != previous {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("replacement connection was not published with a new generation")
		}
		time.Sleep(5 * time.Millisecond)
	}
}
