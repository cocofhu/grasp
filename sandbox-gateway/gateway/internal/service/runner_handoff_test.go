package service

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"sandbox-gateway/internal/cluster"
	"sandbox-gateway/internal/driver"

	"github.com/cocofhu/grasp/link"
)

// Each peer owns a single WSS. Disable automatic redial so a disconnected
// predecessor cannot initiate another, genuinely new registration in the test.
func connectRunner(t *testing.T, register http.HandlerFunc, a link.Agent, mark byte) (func(), <-chan struct{}) {
	t.Helper()
	returned := make(chan struct{})
	registration := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer close(returned)
		register(w, r)
	}))
	t.Cleanup(registration.Close)
	a.RootCA = base64.StdEncoding.EncodeToString(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: registration.Certificate().Raw}))
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = a.Run(ctx, "wss"+registration.URL[5:]+link.RegistrationPath, func(_ context.Context, l net.Listener) {
			for {
				c, err := l.Accept()
				if err != nil {
					return
				}
				_ = link.ServeService(c, func(target link.OpenRequest) (func(net.Conn), func(), error) {
					if target.Service != link.Activity {
						return nil, nil, link.ErrService
					}
					return func(c net.Conn) { _, _ = c.Write([]byte{mark}) }, nil, nil
				})
				_ = c.Close()
			}
		}, func(error) { cancel() })
	}()
	stop := func() {
		cancel()
		for _, ch := range []chan struct{}{done, returned} {
			select {
			case <-ch:
			case <-time.After(4 * time.Second):
				t.Error("Runner did not drain")
			}
		}
	}
	t.Cleanup(stop)
	return stop, returned
}

func activityProbe(t *testing.T, svc *SandboxService, a link.Agent) func() byte {
	t.Helper()
	control := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		svc.ServeStream(w, r, a.Instance)
	}))
	t.Cleanup(control.Close)
	tr := &http.Transport{DialContext: (&net.Dialer{}).DialContext}
	return func() byte {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
		defer cancel()
		c, err := link.DialService(ctx, tr, control.URL+"/api/v1/sandboxes/"+a.Instance+link.StreamSuffix, svc.cfg.Pool.Secret, a.Binding(), link.Target{Service: link.Activity})
		if errors.Is(err, link.ErrOffline) {
			return 0
		}
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = c.Close() }()
		_ = c.SetReadDeadline(time.Now().Add(2 * time.Second))
		var marker [1]byte
		if _, err := io.ReadFull(c, marker[:]); err != nil {
			t.Fatal(err)
		}
		return marker[0]
	}
}

func awaitActivity(t *testing.T, probe func() byte, want byte) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		if got := probe(); got == want {
			return
		} else if time.Now().After(deadline) {
			t.Fatalf("activity %q, want %q", got, want)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestRunnerHandoff(t *testing.T) {
	a, d := sharedService(t)
	b := New(d, replicaStore(t), a.cfg)
	sb, err := a.Create(t.Context(), CreateRequest{})
	if err != nil {
		t.Fatal(err)
	}
	waitSvcRunning(t, a, sb.ID)
	agent := runnerIdentity(d.LastCreate().Env)
	probeA, probeB := activityProbe(t, a, agent), activityProbe(t, b, agent)
	stopA, exitedA := connectRunner(t, a.RegisterRunner, agent, 'A')
	awaitActivity(t, probeA, 'A')
	connectRunner(t, b.RegisterRunner, agent, 'B')
	awaitActivity(t, probeB, 'B')
	if got := probeA(); got != 0 || a.RunnerOnline(t.Context(), agent.Instance, agent.Binding()) {
		t.Errorf("after B took over, A still admitted %q", got)
	}
	select {
	case <-exitedA:
		t.Fatal("handoff not exercised with both connections live")
	default:
	}
	stopA()
	if got := probeB(); got != 'B' {
		t.Fatalf("after A exited, B returned %q", got)
	}
	t.Log("handoff complete, B still serves Activity after A exits")
}

// Docker uses the ordinary PostgreSQL store and the same Redis ownership checks.
func singleRunner(t *testing.T) (*SandboxService, link.Agent) {
	t.Helper()
	s, d, st := testService(t)
	routes, err := cluster.OpenRoutes(t.Context(), rand.Text(), os.Getenv("TEST_REDIS_URL"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(routes.Close)
	st.Routes = routes
	sb, err := s.Create(t.Context(), CreateRequest{})
	if err != nil {
		t.Fatal(err)
	}
	waitSvcRunning(t, s, sb.ID)
	return s, runnerIdentity(d.LastCreate().Env)
}

func TestRunnerSingleGatewayReconnect(t *testing.T) {
	s, agent := singleRunner(t)
	probe := activityProbe(t, s, agent)
	old, _ := connectRunner(t, s.RegisterRunner, agent, '1')
	awaitActivity(t, probe, '1')
	first := s.runners.Generation(t.Context(), agent.Binding())
	if first == "" {
		t.Fatal("first connection missing")
	}
	connectRunner(t, s.RegisterRunner, agent, '2')
	// A probe sent on the first WSS while it is closing can legitimately
	// lose its ACK. Confirm the replacement before testing its activity.
	waitNewConnection(t, s, agent.Binding(), first)
	awaitActivity(t, probe, '2')
	old()
	if got := probe(); got != '2' {
		t.Fatalf("late close changed activity to %q", got)
	}
	if err := s.Drain(t.Context()); err != nil {
		t.Fatal(err)
	}
	if s.RunnerOnline(t.Context(), agent.Instance, agent.Binding()) || probe() != 0 {
		t.Fatal("drained Gateway admitted work")
	}
	t.Log("same launch, new connection serves Activity after old exit; offline after drain")
}

func awaitRunnerExit(t *testing.T, ch <-chan struct{}) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(4 * time.Second):
		t.Fatal("registration handler did not return")
	}
}

func TestRunnerRedisLoss(t *testing.T) {
	s, agent := singleRunner(t)
	probe := activityProbe(t, s, agent)
	stop, _ := connectRunner(t, s.RegisterRunner, agent, 'A')
	awaitActivity(t, probe, 'A')
	s.store.Routes.Close()
	if s.Ready(t.Context()) == nil || s.RunnerOnline(t.Context(), agent.Instance, agent.Binding()) || probe() != 0 {
		t.Fatal("admitted work after losing Redis")
	}
	stop()
	_, rejected := connectRunner(t, s.RegisterRunner, agent, 'B')
	awaitRunnerExit(t, rejected)
	if s.RunnerOnline(t.Context(), agent.Instance, agent.Binding()) || probe() != 0 {
		t.Fatal("published replacement without Redis")
	}
}

func TestRunnerDraining(t *testing.T) {
	s, agent := singleRunner(t)
	if err := s.Drain(t.Context()); err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodGet, link.RegistrationPath, nil)
	r.Header.Set("Authorization", "Bearer "+agent.Key)
	r.Header.Set(link.PoolHeader, agent.Pool)
	r.Header.Set(link.InstanceHeader, agent.Instance)
	r.Header.Set(link.GenerationHeader, agent.Generation)
	s.RegisterRunner(w, r)
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("draining registration status %d", w.Code)
	}
}

func TestRunnerLaunchRecheckedAfterUpgrade(t *testing.T) {
	s, agent := singleRunner(t)
	ctx := t.Context()
	id := agent.Instance
	upgraded, resume := make(chan struct{}), make(chan struct{})
	// Hold a real upgraded transport between admission and installation.
	_, returned := connectRunner(t, func(w http.ResponseWriter, r *http.Request) {
		if !s.currentRunner(r.Context(), id, agent.Binding()) {
			t.Error("initial launch was not valid")
			return
		}
		conn := link.Accept(w, r)
		if conn == nil {
			t.Error("upgrade failed")
			return
		}
		defer conn.Close()
		close(upgraded)
		select {
		case <-ctx.Done():
			return
		case <-resume:
		}
		if s.installRunner(r.Context(), id, agent.Binding(), conn) != nil {
			t.Error("installed a stale launch")
		}
	}, agent, 'A')
	select {
	case <-upgraded:
	case <-time.After(4 * time.Second):
		t.Fatal("upgrade did not complete")
	}
	if err := s.Stop(ctx, id, 1); err != nil {
		t.Fatal(err)
	}
	if err := s.StartPrepared(ctx, id, driver.StartOptions{}); err != nil {
		t.Fatal(err)
	}
	waitSvcRunning(t, s, id)
	row, err := s.store.Get(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	env, err := row.Env()
	if err != nil {
		t.Fatal(err)
	}
	current := runnerIdentity(env)
	probe := activityProbe(t, s, current)
	connectRunner(t, s.RegisterRunner, current, 'B')
	awaitActivity(t, probe, 'B')
	close(resume)
	awaitRunnerExit(t, returned)
	if probe() != 'B' {
		t.Fatal("stale launch displaced a fresh connection")
	}
}

func TestRunnerRegistrationRacesRegistryClose(t *testing.T) {
	s, agent := singleRunner(t)
	// A handler passed the draining check but Close won the installation race.
	s.runners.Close()
	_, rejected := connectRunner(t, s.RegisterRunner, agent, 'A')
	awaitRunnerExit(t, rejected)
	if s.RunnerOnline(t.Context(), agent.Instance, agent.Binding()) || activityProbe(t, s, agent)() != 0 {
		t.Fatal("published connection on closed registry")
	}
}
